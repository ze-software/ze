# Spec: BGP one-off defects — 2: BGP plugins

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Each remaining open item repairs incorrect shipped BGP plugin behavior (`cmd/peer`, `filter_community`, `rib`, `adj_rib_in`, `rr`, `rpki`, `nlri/{ls,mvpn,rtc,vpls,mup,flowspec}`) owned under `ai/doors/bgp-plugins.md` |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-06 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent umbrella: `plan/release/fixes/spec-bgp-one-off-defects.md`. This child originally took 24 open BGP plugin journal rows under `ai/doors/bgp-plugins.md` (`internal/component/bgp/plugins/*`). Auditing HEAD on 2026-12-06 verified 12 of those rows as already fixed on `main` (retired into `## Rows found already fixed` with commit evidence and `fixed:` markers in `plan/journal/`), leaving 12 open journal rows (plus AC-11 `declareShapes`, which carries no journal row).

## Task

Repair the 12 remaining open one-off defects across BGP plugins (`cmd/peer`, `filter_community`, `rib`, `adj_rib_in`, `rr`, `rpki`, `nlri/{ls,mvpn,rtc,vpls,mup,flowspec}`), after retiring the 12 already-fixed plugin rows in `## Rows found already fixed` below and the earlier retired plugin rows (`AC-6`, `AC-59`, `AC-60`, `rpki` cache-restart race) in the parent umbrella. Every remaining defect follows TDD: reproduce red at HEAD, repair on the process-safe plugin rails, verify green, and close its journal row with `fixed: `.

Standing architectural rules applied to every item here:
- **Process-boundary parity (`docs/architecture/plugin/plugin-system.md`, `docs/architecture/api/process-protocol.md`)**: every plugin fix works both internal and forked. Transient issues raised by forkable plugins go through `sdk.Plugin.RaiseIssue` via `issuequeue` (never direct `internal/core/report` calls and never synchronous on hot or lock-holding loops), register every code with `diagnostic.Register` and `diagnostic.RegisterEventCode`, and avoid unguarded `dangerousCalls`.
- **EventBus `Sends` parity**: any EventBus event a plugin emits is declared in both `registry.Registration.Sends` and Stage 1 `sdk.Registration.Sends`.
- **Startup resilience and essential services (`docs/architecture/core-design.md`, 2026-11-26 / 2026-11-29 / 2026-11-30 / 2026-12-01; `docs/architecture/api/process-protocol.md`, 2026-11-28)**: no plugin repair added here calls `os.Exit` or treats a per-peer BGP configuration failure as a fatal engine boot error. Additional services (including RPKI) and optional-dependency-loaded plugins do not stop `ze` from starting in service; essential services (including `bgp-rib` and every BGP filter such as `filter_community`) return normal Stage 2 configuration errors that hold boot under the daemon's `HoldsBoot` and management-plane policy rather than silently accepting invalid config; and accepted commits retry any BGP neighbour whose effective definition requires re-establishment.
- **Functional test placement**: new plugin `.ci` tests live under `test/plugin/*.ci`; existing reload test `test/reload/bgp-rib-maximum-paths-reload.ci` stays under `test/reload/`.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform contracts, process boundary, public `pkg/` API, compile-out boundaries
  → Constraint: every plugin fix survives running forked over TLS RPC with zero shared-memory shortcuts.
- [ ] `ai/doors/bgp-plugins.md` - registration parity, process boundary, doctor check routing, filter insertions, and barriers
  → Constraint: `registry.Registration` and Stage 1 `sdk.Registration` declarations always agree; no plugin imports another plugin's implementation.
- [ ] `docs/architecture/plugin/plugin-system.md` - process boundary, communication patterns, and event/command contracts
  → Constraint: forkable plugins report transient issues through `sdk.Plugin.RaiseIssue` via `issuequeue` rather than calling `internal/core/report` directly.
- [ ] `docs/architecture/plugin/rib-storage-design.md` - RIB pool, VPN/labeled/SRv6 storage, recovery, and best-path formatting
  → Constraint: `ExtractSRv6SIDFull`, `recoveryRoutes`, and `formatNLRIAsPrefix` preserve family-specific RFC layouts and pool ownership.
- [ ] `docs/architecture/api/text-format.md` - `Current Format` MVPN string formatting (updated for RFC 6514 §4.4 Leaf A-D type 4 departure)
  → Constraint: update line 184 in the same work as AC-10 so the doc reflects that type 4 carries no RD.
- [ ] `docs/architecture/wire/bgpls-attribute-naming.md` - `Node Attribute TLVs (RFC 7752 Section 3.3.1)` TLV 1024 node-flags keys (updated for RFC 9552 Table 7 departure)
  → Constraint: update TLV 1024 notes from `{O,T,E,B,R,V,RSV}` to `{O,A,E,B,R,V,RSV}` in the same work as AC-8.

### RFC Summaries (Scope: plugin)
- [ ] `standards/rfc/short/rfc9003.md` - Section 2 & 3 (Shutdown Communication length and UTF-8 rules)
- [ ] `standards/rfc/short/rfc7999.md` - Section 3.1 (BLACKHOLE community agreement)
- [ ] `standards/rfc/short/rfc6514.md` - Section 4.4 (MVPN Leaf A-D type 4 layout without RD)
- [ ] `standards/rfc/short/rfc9252.md` - Sections 5 & 7 (SRv6 L3 Service TLV vs L2 Service TLV)
- [ ] `standards/rfc/short/rfc9552.md` - Section 5.3.1.1 Table 7 (BGP-LS Node Flag Bits bit 6 `A`)
- [ ] `standards/rfc/short/rfc7911.md` - Section 3 (ADD-PATH Path Identifier framing in multi-NLRI sections)

**Key insights:**
- Twelve of the original 24 plugin journal rows (`bulk-rename-corruption` 2026-09-04 & 2026-09-06, BMP dedup, `adj_rib_in` `applyDecision`, `rib` `insertPoolNLRIs`/`removePoolNLRIs` SAFI 4 & unsplit-family warning, `filter_prefix` `ge`/`le` & `configorder` multi-entry tests, `RFC9830-4.2.1-2/-6`, `RFC9252-7-1/-2`, received `LARGE_COMMUNITY` in `rib show`, `announceAndTrack` lifetime, and `bgp-rs` retired-session settlement `2b3833fa5f`) are already fixed at HEAD and retired into `## Rows found already fixed`.
- For `DecodeNLRIHex` (AC-8), `mvpn/mvpn.go`, `srpolicy/decode.go`, `labeled/encode.go`, and `evpn/plugin.go` already walk whole NLRI sections; the remaining callers that drop `rest` or decode only one NLRI are `rtc/rtc.go`, `vpls/vpls.go`, `mup/mup.go`, and `flowspec/plugin.go` (`plugin_decode.go`).

## Current Behavior (MANDATORY)

**Source files read (verified at HEAD on 2026-12-06):**
- [ ] `internal/component/bgp/plugins/cmd/peer/peer.go`, `admin.go`, `notify.go` - `handleTeardown` truncates a > 128-octet Shutdown Communication via `message.BuildShutdownData`, while `handlePeerNotify` refuses it via `message.BuildTeardownData`.
- [ ] `internal/component/bgp/plugins/filter_community/blackhole.go` - `blackholeReadvertiseRefused` inspects received `payload` bytes only rather than the egress-modified attributes Ze will transmit.
- [ ] `internal/component/bgp/plugins/filter_community/handler.go` - `genericCommunityHandler` validates `p.Value()` and `AttrModRemove` buffers via `wholeValues`, but passes `AttrModAdd` `ops[i].Buf` directly to `emitCommunityOp` with no `wholeValues` check.
- [ ] `internal/component/bgp/plugins/rr/rr.go` - `isConnectionError` matches only `"broken pipe"`, `"connection reset"`, and `"use of closed network connection"`, so `"no established peers to forward to"` falls through to `logger().Error` in `reportUpdateFailure`.
- [ ] `internal/component/bgp/plugins/rib/pool/srv6sid.go` - `ExtractSRv6SIDFull` takes no family and reads both `tlvTypeSRv6L3Service` and `tlvTypeSRv6L2Service` without distinguishing VPN (L3) from EVPN (L2).
- [ ] `internal/component/bgp/plugins/rib/rib_recovery.go` - `recoveryRoutes` looks up `r.ribOut[request.DestinationOwner][request.Family]` and silently emits empty `Sent` with no withdrawal or diagnostic when the destination was not attached to `bgp-rib`.
- [ ] `internal/component/bgp/plugins/rib/rib_nlri.go` - `formatNLRIAsPrefix` delegates unconditionally to `wireToPrefix`, which parses only IPv4/IPv6 unicast CIDR bytes and misrenders VPN NLRIs (label + RD + prefix) as bogus IPv4 prefixes such as `/112`.
- [ ] `internal/component/bgp/plugins/adj_rib_in/rib_shape_test.go` - `declareShapes` duplicates the conversion loop already provided by `command.PluginShapesFromDecls`.
- [ ] `internal/component/bgp/plugins/nlri/ls/attr_node.go` - `lsNodeFlagBits.ToJSON` emits `"T"` instead of RFC 9552 Table 7 `"A"` for bit 6 (and `docs/architecture/wire/bgpls-attribute-naming.md` line 26 still documents `{O,T,E,B,R,V,RSV}`).
- [ ] `internal/component/bgp/plugins/nlri/mvpn/types.go` - `parseBody` reads an 8-octet RD for every `!routeType.bodyParsed()` route type including Leaf A-D type 4, mislabeling 8 octets of Route Key as an RD (and `docs/architecture/api/text-format.md` line 184 documents that old behavior).
- [ ] `internal/component/bgp/plugins/nlri/rtc/rtc.go`, `vpls/vpls.go`, `mup/mup.go`, `flowspec/plugin.go`, `flowspec/plugin_decode.go` - `DecodeNLRIHex` in `rtc`, `vpls`, and `mup` discards the `rest` slice (`_, err := parse...`), and `flowspec` decodes only one FlowSpec NLRI from `data`.
- [ ] `test/reload/bgp-rib-maximum-paths-reload.ci`, `test/plugin/rpki-aspa-*.ci` - reload listener `connection_refused` (AC-3) and 7 `rpki-aspa-*` EOR timeouts at 25 s (AC-12) remain open in the journal and require root-cause trace and repair.

**Behavior to preserve:**
- All existing registered commands, YANG schemas, Stage 1 declarations, DirectBridge/external RPC parity, and all 12 retired plugin fixes in `## Rows found already fixed`.

**Behavior to change:**
- Only the 12 remaining open plugin ACs listed in `## Acceptance Criteria` below (and the two RFC-settled doc pages `docs/architecture/api/text-format.md` and `docs/architecture/wire/bgpls-attribute-naming.md`).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Shutdown Communication builder | `internal/component/bgp/message` `BuildTeardownData` / `BuildShutdownData`; `internal/component/bgp/plugins/cmd/peer/{peer,admin,notify}.go` `handleTeardown`, `handlePeerNotify` | `handleTeardown` truncates > 128-octet text via `BuildShutdownData`; `handlePeerNotify` refuses it via `BuildTeardownData` | Extends: AC-1 unifies `handleTeardown` and `handlePeerNotify` onto one shared RFC 9003 length/UTF-8 contract |
| Filter community BLACKHOLE egress gate & AttrModHandler | `internal/component/bgp/plugins/filter_community/blackhole.go` `blackholeReadvertiseRefused`; `handler.go` `genericCommunityHandler`, `wholeValues` | Enforces RFC 7999 BLACKHOLE agreement on received payload only; checks `wholeValues` on `p.Value()` and Remove `Buf` but not Add `Buf` | Extends: AC-2 evaluates egress-modified attributes Ze will send; AC-9 adds the matching `wholeValues` check on `AttrModAdd` buffers |
| RIB live reload & reselect walk | `internal/component/bgp/plugins/rib/` ConfigTx apply/reselect; `test/reload/bgp-rib-maximum-paths-reload.ci` | Re-applies `maximum-paths` on SIGHUP and reselects stored routes | Extends: AC-3 traces and fixes the standalone reload failure so `bgp-rib-maximum-paths-reload.ci` passes cleanly |
| Route Reflector failure reporting | `internal/component/bgp/plugins/rr/rr.go` `routeReflector.reportUpdateFailure`, `isConnectionError` | Classifies transport errors as `Warn` and logs all other `update-route` failures (including `no established peers to forward to`) at `ERROR` | Extends: AC-4 recognizes the normal empty-destination error and logs it below `ERROR` |
| SRv6 Prefix-SID TLV extractor | `internal/component/bgp/plugins/rib/pool/srv6sid.go` `ExtractSRv6SIDFull` | Extracts first SRv6 SID from either L3 (type 5) or L2 (type 6) Service TLV without checking the route's address family | Extends: AC-5 scopes Service TLV selection by route family (L3 for VPN, L2 for EVPN) per RFC 9252 Section 5 |
| Source-DOWN RIB recovery | `internal/component/bgp/plugins/rib/rib_recovery.go` `RIBManager.recoveryRoutes` | Queries `r.ribOut[DestinationOwner][Family]` to compute surviving replacements or withdrawals when a source peer drops | Extends: AC-6 handles destinations not attached to `bgp-rib` by sending WITHDRAW or logging under a declared doctor code via `sdk.Plugin.RaiseIssue` |
| RIB NLRI prefix renderer | `internal/component/bgp/plugins/rib/rib_nlri.go` `formatNLRIAsPrefix`, `wireToPrefix` | Renders IPv4/IPv6 unicast CIDR wire bytes for `show bgp rib best` and misparses non-CIDR families | Extends: AC-7 formats VPN and non-CIDR families from their RFC NLRI layout (RD + prefix) |
| Multi-NLRI hex decoder & BGP-LS node-flag JSON | `internal/component/bgp/plugins/nlri/{rtc/rtc.go,vpls/vpls.go,mup/mup.go,flowspec/plugin.go}` `DecodeNLRIHex`; `plugins/nlri/ls/attr_node.go` `lsNodeFlagBits.ToJSON` | `rtc`/`vpls`/`mup` discard trailing `rest` bytes and `flowspec` decodes one NLRI; `lsNodeFlagBits.ToJSON` emits legacy `"T"` for bit 6 | Extends: AC-8 walks/validates full NLRI sections without discarding trailing octets and renames bit 6 JSON key to RFC 9552 Table 7 `"A"` (updating `docs/architecture/wire/bgpls-attribute-naming.md`) |
| MVPN NLRI body parser & string formatter | `internal/component/bgp/plugins/nlri/mvpn/types.go` `MVPN.parseBody`, `MVPN.String` | Reads an 8-octet RD for all non-`bodyParsed()` route types including Leaf A-D type 4 | Extends: AC-10 parses an RD only for route types whose RFC 6514 layout carries one (omitting type 4) and updates `docs/architecture/api/text-format.md` |
| Shared command answer shape conversion | `internal/component/command/answer_shape.go` `command.PluginShapesFromDecls` | Single conversion from plugin command declarations to answer shapes | Extends: AC-11 replaces the duplicate loop in `adj_rib_in/rib_shape_test.go` `declareShapes` |
| RPKI ASPA verification & EOR delivery | `internal/component/bgp/plugins/rpki/{rpki.go,aspa_tracker.go}`; `test/plugin/rpki-aspa-*.ci` | Validates AS_PATH against ASPA records from mock RTR while peer awaits Ze's EOR | Extends: AC-12 diagnoses and fixes the EOR timeout across all 7 `rpki-aspa-*.ci` tests |
| Plugin report-bus issue queue | `pkg/plugin/sdk` `Plugin.RaiseIssue`; `internal/component/plugin/issuequeue`; `internal/core/diagnostic` `Register` & `RegisterEventCode` | Delivers transient plugin issues asynchronously across the process boundary | Extends: any new plugin `Warn` raising a transient issue (AC-4, AC-6) routes through `RaiseIssue` via `issuequeue` with a registered code |
| Retired plugin mechanisms already fixed at HEAD | `cmd/update/update_text_test.go` & `format/json_test.go` (`5b9157c29d`); `bmp/bmp_events.go` `repeatsPrevious` (`1b2532378d`); `adj_rib_in/rib_validation.go` (`8a20a5d4d8`, `458dad4254`); `rib/rib.go` `insertLabeledEntry` & `storage/familyrib.go` `LabeledWithdrawnPrefix` (`a27a951239`, `f05bb38cfa`, `3d4984a730`); `filter_prefix/config.go` `ParsePrefixBounds` & `configorder` (`d937919084`, `3c69ecaffa`); `nlri/srpolicy/rfc9830_test.go` (`b73176e7ea`); `rib/pool/rfc9252_service_tlv_first_instance_test.go` (`7d37dcd562`); `rib/rib_attr_format.go` `largeCommunityByteList` (`debda0c3dc`); `cmd/announce/announce.go` `announceAndTrack` (`1e23897200`); `rs/source_lifetime.go` `ErrTargetSessionRetired` (`2b3833fa5f`) | All 12 defects are already repaired and covered at HEAD | Does not apply: retired into `## Rows found already fixed` with commit SHAs and `fixed:` journal markers |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Every plugin, ours included, runs either internal (a goroutine in the daemon) or external (a forked subprocess that talks only over TLS and RPC). The SDK hides which. Code that only works internal is broken." | agrees | Every fix keeps full internal and external process-boundary parity with zero shared-memory shortcuts. |
| `docs/architecture/api/commands.md` | Overview | the // Design: page of internal/component/bgp/plugins/cmd/peer/peer.go and anchored plugin command files | "Ze uses verb-first command paths with JSON or text encoding." | agrees | Command repairs preserve verb-first paths, YANG parameter validation, and shared answer-shape conversion. |
| `docs/architecture/behavior/fsm.md` | TL;DR (Read This First) | anchored to internal/component/bgp/plugins/cmd/peer/peer.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP plugin defect pass; its documented invariants are preserved untouched. |
| `ai/doors/bgp-plugins.md` | Boundaries | the door covering internal/component/bgp/plugins/* | "**Reach the engine through the bus, DirectBridge or a text command, never a plain call into `reactor` or another component.**" | agrees | Every BGP plugin fix communicates exclusively over the bus, DirectBridge, or text commands and keeps Stage 1 declarations symmetric. |
| `docs/architecture/exabgp-bridge.md` | The bridge translates in two directions | anchored to internal/component/bgp/plugins/cmd/peer/notify.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP plugin defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/core-design.md` | Executive Summary | the // Design: page of internal/component/bgp/plugins/filter_community/blackhole.go and sibling plugin files | "`ze` and `le` are personalities of the single `cmd/ze` codebase." | agrees | All repairs stay inside the modular component/plugin architecture without breaking component isolation or startup resilience. |
| `docs/architecture/meta/filter-community.md` | Keys Set | anchored to internal/component/bgp/plugins/filter_community/blackhole.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP plugin defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/wire/attributes.md` | TL;DR (Read This First) | anchored to internal/component/bgp/plugins/filter_community/handler.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP plugin defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/api/architecture.md` | Implementation Status | anchored to internal/component/bgp/plugins/rr/rr.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP plugin defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/api/process-protocol.md` | Overview | anchored to internal/component/bgp/plugins/rr/rr.go | "Ze plugins communicate with the engine via newline-framed YANG RPCs" | agrees | All plugin fixes stay on the newline-framed YANG RPC and DirectBridge contracts and route transient issues via `sdk.Plugin.RaiseIssue`. |
| `docs/architecture/api/text-parser.md` | Current Parser | anchored to internal/component/bgp/plugins/rr/rr.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP plugin defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/plugin/rib-storage-design.md` | Overview | the // Design: page of internal/component/bgp/plugins/rib/rib_recovery.go and rib_nlri.go | "This is the **implementation reference** for Pool + Wire design in API programs:" | agrees | RIB recovery, VPN RD rendering, and SRv6 SID extraction preserve the existing pool and wire ownership design. |
| `docs/architecture/wire/nlri.md` | TL;DR (Read This First) | the // Design: page of internal/component/bgp/plugins/nlri/mvpn/types.go and anchored NLRI files | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP plugin defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/buffer-architecture.md` | Executive Summary | anchored to internal/component/bgp/plugins/rib/rib_recovery.go | "Ze uses a **buffer-first** architecture where BGP messages are represented as byte buffers with iterators and partial parsers." | agrees | Plugin repairs preserve buffer-first encoding and bounded pooled lifetimes. |
| `docs/architecture/mrt.md` | Packages | anchored to internal/component/bgp/plugins/rib/rib_recovery.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP plugin defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/fib/fib-depth-4-srv6.md` | Where the SID comes from | the // Design: page of internal/component/bgp/plugins/rib/pool/srv6sid.go | "The SID reaches the FIB through the BGP **Prefix-SID attribute**, not through a" | agrees | AC-5 restricts VPN SRv6 SID extraction to the L3 Service TLV per RFC 9252 Section 5 without altering FIB programming. |
| `docs/architecture/wire/nlri-flowspec.md` | Wire Format Overview | the // Design: page of internal/component/bgp/plugins/nlri/flowspec/plugin.go and plugin_decode.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP plugin defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/wire/nlri-bgpls.md` | MP_REACH next hop | the // Design: page of internal/component/bgp/plugins/nlri/ls/attr_node.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP plugin defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/wire/bgpls-attribute-naming.md` | Node Attribute TLVs (RFC 7752 Section 3.3.1) | anchored to internal/component/bgp/plugins/nlri/ls/attr_node.go; a page this spec modifies | "{O,T,E,B,R,V,RSV}" | departs | AC-8 renames BGP-LS TLV 1024 Node Flag Bits bit 6 JSON key from `"T"` to `"A"` per RFC 9552 Section 5.3.1.1 Table 7 (`ai/META-DECISIONS.md`: RFC compliance settles the departure) and updates `docs/architecture/wire/bgpls-attribute-naming.md` to `{O,A,E,B,R,V,RSV}` in the same work. |
| `docs/architecture/api/text-format.md` | Current Format | anchored to internal/component/bgp/plugins/nlri/mvpn/types.go; a page this spec modifies | "It adds `rd <rd>` whenever the route body was long enough to hold a Route Distinguisher and that Route Distinguisher parsed. Route types 1 to 4 keep their body as octets, and ze still reads the Route Distinguisher at the front of it." | departs | AC-10 stops reading or printing an RD for MVPN Leaf A-D route type 4 per RFC 6514 Section 4.4 (whose wire body opens with a variable Route Key, not an RD; `ai/META-DECISIONS.md`: RFC compliance settles the departure) and updates `docs/architecture/api/text-format.md` in the same work. |
| `ai/doors/le-tooling.md` | Boundaries | the door covering test/plugin/blackhole-policy-add-refused.ci and test/reload/bgp-rib-maximum-paths-reload.ci | "**A compiled Go fixture returns an error when an assertion fails** (`ai/patterns/functional-test.md`, `ai/rules/testing.md`)." | agrees | Every functional `.ci` test created or repaired asserts on live state and fails closed on unmet assertions. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it, selector words included" | agrees | Preserved unchanged: no command path or pipe grammar changes here. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "A pipe operation works on the answer of the command before it. It may narrow that answer, extend it, transform it, or deliver it somewhere, such as to a file, and it never changes what the command does." | agrees | Preserved unchanged: pipe side-effect isolation and generic pipe override semantics are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed." | agrees | Preserved unchanged: these BGP plugin repairs touch neither daemon restart/reboot nor full-store restore GR marker persistence. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "A peer with `rib from disable` answers a route refresh the way ExaBGP does: Ze re-sends the routes the scripts announced to it and its configured routes, and nothing else." | agrees | Preserved unchanged: route-refresh handling for `rib from disable` peers and route-server clients is untouched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Preserved unchanged: ExaBGP API 4 neighbor inspection formatting is untouched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper; the bridge config section and the internal bridge mode do not exist" | agrees | Preserved unchanged: ExaBGP scripts remain external bus endpoints. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated ExaBGP script skip the RIB, and the switch is on the bus, never on the BGP peer." | agrees | Preserved unchanged: bus-level `rib { to ...; from ...; }` controls and migrated ExaBGP script routing are untouched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE delivery at Stage 5 `ready` using Ze's positional wire grammar (`upd <flags> <local-as> <remote-as> <conn-id> <peer> <local> <router-id> <extra-addpath> <n>:<b64-body>`, zero key names, `-` for absent metadata tokens, `0:` for an empty body)" | agrees | Preserved unchanged: ExaBGP base64 UPDATE transport is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP. Two host-side uses stay accepted, so that mixed setups remain possible once VRFs are added: a `fib kernel` block beside a `fib vpp` block, which programs the Linux route table for the router's own traffic, and `sysctl`, which sets the Linux kernel's own tunables. A `fib kernel` block with no `fib vpp` block beside it is refused, for now." | agrees | Preserved unchanged: these BGP plugin repairs touch no data-plane backend selector. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | Preserved unchanged (as amended for `ze start` by the 2026-11-26 and 2026-11-29 decisions below): these BGP plugin repairs touch no data-plane mismatch check. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP. The `ze:backend` annotation of `flow-offload` is deleted with theirs; `flow-offload` stays refused on VPP because VPP has no flowtable and the `flowtable` list keeps its `ze:backend "kernel"` annotation." | agrees | Preserved unchanged: these BGP plugin repairs touch no VPP firewall verifier. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs, `kernel` or `vpp`: `interface backend`, `firewall backend` and `traffic control backend` take `kernel` where they took `netlink`, `nft` and `tc`, and each defaults to `kernel`; the `fib` blocks already name `kernel` and `vpp`. The plane a registration declares and the value a `ze:backend` annotation names are the same word. A second implementation on the same plane, such as eBPF, takes a value of its own when it exists. In Thomas's words (voice-transcribed): "should tc and netfilter be renamed to kernel? so we have vpp and kernel?", then "please do it"." | agrees | Preserved unchanged: these BGP plugin repairs touch no data-plane backend selector. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration (`session { next-hop }`). Ze automatically appends `next-hop auto` at the end of the export chain when no earlier export filter has already set a next-hop outcome (`self`, `unchanged`, or an explicit address), so ordinary eBGP rewrites to self while iBGP and route-server clients preserve the received next hop. In Thomas's words (voice-transcribed): "I would think that all the rewrite should be in the prefix export and not under configuration. I believe we should automatically add to the export prefix list the auto at the end of the list if not defined with something else. So if no one, for example, used a self or unchanged, we should automatically change it on eBGP. Because otherwise we have two ways to modify packets on the way out to the peer.", then "Unify into the export chain it is the way I want it."" | agrees | Preserved unchanged: export-chain next-hop rewriting remains untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent exposed in two authoring forms" | agrees | Preserved unchanged: export-chain next-hop authoring forms under `policy { statement }` and built-in `next-hop:*` refs remain untouched; AC-2 functional tests use current `policy { statement }` syntax. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain` (parallel to `loop-detection`), never external plugin RPCs or a `pkg/plugin/rpc.FilterInsertion` tail extension. Config loading appends `next-hop:auto` at the tail of every export chain unless an unconditional `next-hop:self`, `next-hop:unchanged`, or `next-hop:auto` is already present, leaving `Policy.Configured()` false for unconfigured chains; operators override via `next-hop:unchanged`, and `inactive:next-hop:auto` is refused. Selected by Thomas on 2026-11-23 ("Option A: Built-in BGP engine step appended at config compile time (like loop-detection; zero RPC; override via next-hop:unchanged, no inactive:next-hop:auto)")." | agrees | Preserved unchanged: built-in export next-hop steps remain untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding while the auto-appended trailing `next-hop:auto` acts only when next-hop is still unset. For a whole-UPDATE raw override (`wireOverride`), Ze compares each emitted next-hop field against the received UPDATE (matching `forward_med.go` provenance): trailing `auto` is skipped only when the raw override changed the next-hop bytes or an earlier chain member already selected `unchanged`/`self`/explicit. Selected by Thomas on 2026-11-23 ("Option A: Provenance check on raw overrides (like MED): skip trailing auto only when the raw override changed the next-hop bytes or an earlier member set unchanged/self")." | agrees | Preserved unchanged: next-hop folding and provenance checks remain untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Preserved unchanged: explicit next-hop import/export validation under `policy { statement }` remains untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes (static config routes, ExaBGP `announce`, API announcements). Explicit export-chain next-hop actions (`next-hop:self`, `modify { set { next-hop ... } }`) apply uniformly to both forwarded and locally originated routes. Selected by Thomas on 2026-11-23 ("Option A: Trailing next-hop:auto applies to forwarded routes only (preserves static/ExaBGP/API explicit next-hop); explicit next-hop:self / modify next-hop applies to both forwarded and originated routes")." | agrees | Preserved unchanged: locally originated routes preserve their explicit next hop. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head) and plugin-declared `FilterInsertions` — is published through one queryable implied-filter seam carrying direction, position, reference and `implied-by` reason so `\| implied` displays every extra chain member alongside the operator's written filter list. In Thomas's words (2026-11-23): "Can you make sure that \| implied show the extra chain members when it displays the filter ?"." | agrees | Preserved unchanged: implied filter publication remains intact. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start: a service whose configuration cannot be served is not started, ze runs with its other services, and the service is reported with its fix by an error line in the log under a doctor code and by `ze doctor` under the same code. Examples are a web certificate name that does not resolve, a looking-glass `server` entry with no certificate to present, and a looking-glass address list that does not parse. Where a service has several endpoints, only the endpoint that cannot be served stays down and the others serve. A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve. In Thomas's words (voice-transcribed): "we should never not start ze as if we can not bring networking we can not fix things like web cert and the like so the only good answer is to disable the service badly configured and not start it"; asked about a reload, "reload stay refused"; asked "Should only that endpoint stay down while the others serve", "yes". The reason is that a daemon that does not start brings up no networking, so the operator cannot reach the box to correct it." | agrees | Honored as qualified by the 2026-11-29 and 2026-11-30 rulings below: additional services (such as RPKI) never block `ze start`, and no BGP plugin repair adds `os.Exit`, while essential services return standard Stage 2 config errors governed by boot policy. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP "is refused at daemon start", is superseded for the start: ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix. A commit, a reload and `ze config validate` still refuse such a configuration, by the same verdict as before. Thomas was asked whether the rule that ze always starts replaces the refusal at start, "(a) yes, ze starts, that feature stays off and ze doctor reports the mismatch, while commit and reload still refuse it; (b) no", and answered "2a" (voice-transcribed). The reason is the one of the row above: a daemon that does not start brings up no networking, so the operator cannot reach the box to correct the mismatch." | agrees | Honored as qualified by the 2026-11-29 ruling: these BGP plugin repairs touch no data-plane mismatch check. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The two rows of 2026-11-26 above hold for the additional services only. The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot: when one fails at boot, ze does not start in service." | agrees | Honored: `bgp-rib` and BGP filter plugins (`filter_community`) remain essential services whose Stage 2 configuration errors are returned normally rather than silently ignored, while additional services like RPKI do not hold boot. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Preserved unchanged: BGP plugin repairs return normal errors over the plugin protocol and do not bypass daemon boot or management-plane handling. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | Preserved unchanged: no BGP plugin repair touches `Reactor.onFilterDefinitionChanged` or the reactor's published peer list. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers. Ze remains in service when the BGP engine itself is running." | agrees | Preserved unchanged: no plugin repair treats per-peer configuration failures as an essential BGP engine boot failure. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment, including a neighbour held at startup whose configuration was corrected." | agrees | Preserved unchanged: AC-3 (`test/reload/bgp-rib-maximum-paths-reload.ci`) repairs reload behavior without altering peer re-establishment retry semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "A firewall term's `source-address` and `destination-address` are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | Preserved unchanged: these BGP plugin repairs touch no firewall YANG schema or term fields. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model rather than bypassing system-RIB arbitration on `(mpls-fib, entry)`" | agrees | Preserved unchanged: these BGP plugin repairs touch no table-0 MPLS ingress push, `mpls-fib`, or LDP label-binding path. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "When `\| implied` modifies an existing config line (such as inserting automatic members into a `filters [ ... ];` list), it keeps the line intact and places an inline `# implied: ...` comment on the same line after the statement naming what was added and why, rather than placing a comment only above the line or splitting the list across multiple lines. In Thomas's words (2026-11-23): "No, it should be on the same line and say what was added"." | agrees | Preserved unchanged: `\| implied` rendering is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path. A participant registers the messages it sends and receives, events and commands alike, and with nothing written that registration is what runs" | agrees | Preserved unchanged: all plugin repairs stay on existing bus participant registrations and keep `Sends` symmetric between `registry.Registration` and Stage 1 `sdk.Registration`. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `send > to` list written on a participant replaces the destinations its messages have by registration; it never adds to them. Present and empty means nobody" | agrees | Preserved unchanged: bus destination filtering semantics are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `receive > from` list limits who may address a participant. Absent means everybody; present and empty means nobody" | agrees | Preserved unchanged: bus receive-source filtering semantics are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist on every participant: absent means everything declared, empty means nothing. The bus enforces them when it receives the message" | agrees | Preserved unchanged: bus message allow-list enforcement is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "What is written on the participant and what is written in the `bus` section compile into one filter per participant. A disagreement between the two places, or between an allow-list and a destination on one participant, is refused at commit naming both lines" | agrees | Preserved unchanged: bus filter compilation is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants: no exclusive-role rule, no commit refusal and no silent winner. A plugin that must not duplicate another limits itself" | agrees | Preserved unchanged: bus participant non-arbitration is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote, the defaults a written list replaced, and the line that produced each effective entry" | agrees | Preserved unchanged: bus default/effective display is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only, while continuing to require TLS on all non-loopback listeners." | agrees | Preserved unchanged: these BGP plugin repairs touch no gNMI listener or TLS configuration. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution is controlled on the bus only, never on a BGP peer." | agrees | Preserved unchanged: no BGP peer distribution knob is introduced; AC-6 (`recoveryRoutes`) handles withdrawal/diagnostics for routes already sent to destinations outside `bgp-rib` without adding any peer-level RIB switch. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries or `none` with a reason, and a plugin identity is authorized by a profile compiled from its filter" | agrees | Preserved unchanged: engine operation message declarations and authorization profiles are untouched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow; endpoints expect every subscribed network event losslessly" | agrees | Honored directly: plugin event consumers preserve lossless delivery without dropping routes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails, and ze starts without it under `doctor-plugin-stopped`" | agrees | Preserved unchanged: optional-dependency boot drop semantics and fail-closed written/reload behavior are untouched. |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "The RIB owes no order between different prefixes it sends together: selected output to one destination owes no order between UPDATEs for different prefixes" | agrees | Honored: RIB fixes (AC-3, AC-5, AC-6, AC-7) and their tests preserve per-prefix ordering without asserting wire order across different prefixes. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "With no daemon running, a command that parses a config starts each declared external program in query mode, never its run loop, and validates against its declaration" | agrees | Preserved unchanged: Stage 1 declare-mode purity and detached restore schema validation are untouched. |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block." | agrees | Preserved unchanged: `bgp-rib`'s declared `connected` dependency and implied load are untouched by AC-3, AC-5, AC-6, and AC-7. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- CLI/API commands (`request peer teardown`, `request peer notify`, `show bgp rib best`, NLRI decode commands).
- EventBus/DirectBridge UPDATE, filter-update, and state deliveries into `filter_community`, `bgp-rib`, `bgp-rr`, `bgp-rpki`, and `nlri/*` plugins.

### Transformation Path
1. Plugin receives command RPC, `filter-update` batch, or structured/JSON UPDATE or state event over DirectBridge or TLS RPC.
2. Plugin validates inputs (`BuildTeardownData`, `wholeValues`, `DecodeNLRIHex`, `MVPN.parseBody`), updates or queries plugin state (`RIBManager`, `routeReflector`, `rpkiPlugin`), and formats answers or emits commands.
3. Any transient operator diagnostic is queued asynchronously via `sdk.Plugin.RaiseIssue` (`issuequeue`) under a registered `diagnostic.EventCode`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Daemon ↔ BGP plugin (internal or forked) | DirectBridge / TLS RPC (`pkg/plugin/sdk`, `pkg/plugin/rpc`) | No |
| BGP peer ↔ `bgp-rpki` / `bgp-rib` / `filter_community` | Engine UPDATE/state events and egress filter verdicts | No |

### Changed-Wire Census

**Search evidence:** Searched `internal/component/bgp/plugins/{nlri/ls,nlri/mvpn,nlri/rtc,nlri/vpls,nlri/mup,nlri/flowspec,cmd/peer,filter_community,rib}` and `internal/component/bgp/message/` for `lsNodeFlagBits`, `parseBody`, `DecodeNLRIHex`, `BuildShutdownData`, `ShutdownMessage`, `blackholeReadvertiseRefused`, and `formatNLRIAsPrefix`; positive controls confirmed in `plugins/nlri/ls/attr_node.go`, `plugins/nlri/mvpn/types.go`, `plugins/nlri/{rtc/rtc.go,vpls/vpls.go,mup/mup.go,flowspec/plugin.go}`, `plugins/cmd/peer/peer.go`, `message/notification.go`, `plugins/filter_community/blackhole.go`, and `plugins/rib/rib_nlri.go`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| BGP-LS Node Flag Bits JSON (`lsNodeFlagBits.ToJSON`) | writer | `internal/component/bgp/plugins/nlri/ls/attr_node.go` `lsNodeFlagBits.ToJSON` | Serializes TLV 1024 node flags into plugin JSON events and decode output | Change: rename bit 6 JSON key from `"T"` to `"A"` per RFC 9552 Table 7 and update `docs/architecture/wire/bgpls-attribute-naming.md` |
| BGP-LS Node Flag Bits JSON (`lsNodeFlagBits.ToJSON`) | reader | External JSON API/event consumers and `internal/component/bgp/plugins/nlri/ls/*_test.go` | Reads `"node-flags"` map keys | Change: update repository tests and fixtures expecting `"T"` to `"A"` in the same change |
| MVPN Leaf A-D type 4 text/string representation (`MVPN.String`) | writer | `internal/component/bgp/plugins/nlri/mvpn/types.go` `MVPN.parseBody`, `MVPN.String` | Parses body and formats `rd <rd>` in command/text representation | Change: stop reading/emitting `rd <rd>` for type 4 per RFC 6514 §4.4 and update `docs/architecture/api/text-format.md` |
| MVPN Leaf A-D type 4 text/string representation (`MVPN.String`) | reader | `internal/component/bgp/plugins/nlri/mvpn/*_test.go` and text event consumers | Reads `MVPN.String()` output | Change: update tests asserting bogus `rd` on type 4 in the same change |
| RFC 9003 Shutdown Communication (`request peer teardown` / `notify`) | writer | `internal/component/bgp/plugins/cmd/peer/{peer,admin,notify}.go` `handleTeardown`, `handlePeerNotify` | Encodes Shutdown Communication into Cease subcode 2/4 NOTIFICATION data | Change: unify both commands onto one RFC 9003 length/UTF-8 contract |
| RFC 9003 Shutdown Communication (`request peer teardown` / `notify`) | reader | Remote BGP peers and `internal/component/bgp/message/notification.go` `(*Notification).ShutdownMessage` | Decodes Cease subcode 2/4 length-prefixed UTF-8 Shutdown Communication from NOTIFICATION Data | Preserve: wire framing stays unchanged; both commands send only valid <= 128-octet UTF-8 payloads under the shared contract |

### Integration Points
- `internal/component/command/answer_shape.go` `command.PluginShapesFromDecls` - reused by `adj_rib_in/rib_shape_test.go` (AC-11).
- `pkg/plugin/sdk` `Plugin.RaiseIssue` & `internal/core/diagnostic` - process-safe diagnostic reporting (AC-4, AC-6).

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | All plugin fixes stay inside `internal/component/bgp/plugins/*` |
| No unintended coupling (components stay isolated) | No | Zero cross-plugin package imports added (`./le arch tier check`) |
| No duplicated functionality (extends existing, does not recreate) | No | AC-11 deletes the duplicate loop in `adj_rib_in/rib_shape_test.go` |
| Zero-copy preserved where applicable (refs, not copies) | No | No new hot-path allocations in `rib`, `rr`, or `filter_community` |
| Registration over hardcoding, outbound | No | `registry.Registration` and Stage 1 `sdk.Registration` declarations stay symmetric |
| Registration over hardcoding, inbound | No | No core switch learns any plugin name |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Every listed open plugin defect still reproduces at HEAD | Audited against HEAD source on 2026-12-06 | Retire any row whose red-first test passes at HEAD into `## Rows found already fixed` | Red-first test per AC | unvalidated |
| A-2 | `test/reload/bgp-rib-maximum-paths-reload.ci` and `test/plugin/rpki-aspa-*.ci` failures stem from plugin/test-side defects under `bgp-plugins.md` | Journal rows 2026-10-17 and 2026-10-31 | If root-cause trace lands in BGP engine (`reactor`), hand off or amend `spec-bgp-one-off-defects-1-bgp-engine.md` | Standalone test run + debug log trace | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Changing `lsNodeFlagBits.ToJSON` `"T"` to `"A"` breaks existing JSON tests | `go test -tags ze_bgp ./internal/component/bgp/plugins/nlri/ls/...` fails | Update repository tests, fixtures, and `docs/architecture/wire/bgpls-attribute-naming.md` in the same change per `ai/META-DECISIONS.md` (with `ze-test-judge` for any RFC-tagged test) |
| R-2 | Raising report-bus diagnostics directly from a plugin breaks forked mode | `./le plugin boundary check` fails | Always use `sdk.Plugin.RaiseIssue` via `issuequeue`, never direct `internal/core/report` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Incorrect BLACKHOLE filtering, RIB display/recovery, SRv6 SID extraction, MVPN/BGP-LS/NLRI decoding, or RPKI ASPA EOR delivery |
| How is it reverted? | Single commit revert per plugin AC increment |
| Who else touches this path? | `spec-dropped-error-2-bgp-plugins.md`, `spec-srv6-bestpath-resolvability.md` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `request peer <sel> teardown` and `notify` with 129-octet text | → | `handleTeardown`, `handlePeerNotify` (`plugins/cmd/peer/`) | `TestTeardownAndNotifyShareShutdownContract` |
| Policy adding `65535:666` toward unagreed eBGP peer | → | `blackholeReadvertiseRefused` (`plugins/filter_community/blackhole.go`) | `test/plugin/blackhole-policy-add-refused.ci` |
| `show bgp rib best` with VPN route | → | `formatNLRIAsPrefix` (`plugins/rib/rib_nlri.go`) | `TestShowBGPRIBBestFormatsVPNRoute` |
| MVPN Leaf A-D type 4 decoded and formatted | → | `MVPN.parseBody`, `MVPN.String` (`plugins/nlri/mvpn/types.go`) | `TestMVPNLeafADType4HasNoRD` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Same 129-octet or invalid UTF-8 Shutdown Communication sent via `request peer teardown` and `request peer notify` (`plugins/cmd/peer/peer.go`, `admin.go`, `notify.go`, old AC-3) | Both commands apply the single RFC 9003 Shutdown Communication length/UTF-8 contract and return the same refusal | Valid <= 128-octet UTF-8 communications succeed on both commands |
| AC-2 | Export policy (`policy { statement ... }`) or filter adds `65535:666` (BLACKHOLE) toward an unagreed eBGP peer (`plugins/filter_community/blackhole.go` `blackholeReadvertiseRefused`, old AC-16) | RFC 7999 gate evaluates the egress attributes Ze will transmit and withholds the route; `test/plugin/blackhole-policy-add-refused.ci` observes no send | Agreed eBGP peers, iBGP peers, and route-server clients continue to receive BLACKHOLE routes per RFC 7999 §3.1 |
| AC-3 | Maximum-paths reload test (`test/reload/bgp-rib-maximum-paths-reload.ci`, `plugins/rib/`, old AC-22) | Passes standalone on a clean HEAD build with root cause repaired | Existing single-path and unchanged multi-path sessions remain unaffected |
| AC-4 | `bgp-rr` forwards when no peers are established (`plugins/rr/rr.go` `isConnectionError`, `reportUpdateFailure`, old AC-27 rr half) | Records the transient empty-destination condition at `Debug` (or `Warn` with a registered doctor code via `issuequeue`) and returns cleanly rather than escalating to `ERROR` | Real transport or internal errors continue to log at `Warn`/`ERROR` with declared codes |
| AC-5 | VPN (L3) route carrying Prefix-SID with both L2 and L3 Service TLVs (`plugins/rib/pool/srv6sid.go` `ExtractSRv6SIDFull`, old AC-31) | Extracts the SRv6 Service SID for a VPN route from the L3 Service TLV only per RFC 9252 Section 5; EVPN (L2) routes use L2 Service TLV | Valid L3 TLVs on VPN routes and L2 TLVs on EVPN routes keep extracting their SIDs |
| AC-6 | Source peer goes down with routes previously sent to destinations not attached to `bgp-rib` (`plugins/rib/rib_recovery.go` `recoveryRoutes`, old AC-32) | Sends WITHDRAW to affected destinations or logs the omission under a declared doctor code (via `sdk.Plugin.RaiseIssue` when transient); test verifies behavior | Attached `bgp-rib` destinations retain their existing recovery path |
| AC-7 | `show bgp rib best` for VPN routes (`plugins/rib/rib_nlri.go` `formatNLRIAsPrefix`, old AC-36 VPN half) | `show bgp rib best` outputs each VPN route as `<RD> <prefix>` (for example `65001:100 10.0.0.0/24` for IPv4 VPN and `65001:100 2001:db8::/48` for IPv6 VPN), decoding the leading label and 8-octet Route Distinguisher before the prefix bits | Standard IPv4/IPv6 unicast rendering and other attribute fields remain unchanged |
| AC-8 | Multi-NLRI hex sections in `DecodeNLRIHex` (`plugins/nlri/{rtc/rtc.go,vpls/vpls.go,mup/mup.go,flowspec/plugin.go}`) and BGP-LS Node Flag bit 6 (`plugins/nlri/ls/attr_node.go` `lsNodeFlagBits.ToJSON`, old AC-44 plugin items) | `DecodeNLRIHex` decodes every NLRI in the section or refuses trailing unparsed octets (never silently dropping `rest`); `lsNodeFlagBits.ToJSON` emits RFC 9552 Table 7 key `"A"` for bit 6 and `docs/architecture/wire/bgpls-attribute-naming.md` is updated to `{O,A,E,B,R,V,RSV}` | Valid single-NLRI hex inputs and all other BGP-LS node flag keys (`O`, `E`, `B`, `R`, `V`) remain unchanged |
| AC-9 | Malformed `AttrModAdd` buffer passed to `genericCommunityHandler` (`plugins/filter_community/handler.go`, old AC-53 community Add half) | `genericCommunityHandler` validates `AttrModAdd` `Buf` with `wholeValues(ops[i].Buf, valueSize)` matching the Remove and `p.Value()` guards, covered by a unit test per width (4, 8, 12 octets) | Valid 4-, 8-, and 12-octet community additions keep identical behavior |
| AC-10 | MVPN Leaf A-D route (type 4) decoded by `parseBody` (`plugins/nlri/mvpn/types.go`, old AC-58 mvpn) | Per RFC 6514 Section 4.4, `parseBody` reads an RD only for route types whose wire layout carries one, `String()` reports no RD for type 4, and `docs/architecture/api/text-format.md` (`Current Format`) is updated in the same work | Route types whose layout carries an RD (types 1, 2, 3, 5, 6, 7) keep parsing and displaying their RD |
| AC-11 | `declareShapes` in `internal/component/bgp/plugins/adj_rib_in/rib_shape_test.go` (old AC-63) | Calls `command.PluginShapesFromDecls` directly with no duplicated loop; existing adj-rib-in shape assertions stay green | All existing answer shapes and column assertions remain unchanged |
| AC-12 | All 7 `test/plugin/rpki-aspa-*.ci` tests (journal 2026-10-31) | Receive Ze's EOR promptly without timing out at 25 s, with root cause fixed | Existing RPKI ROA and ASPA validation verdicts remain unchanged |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Runs `show bgp rib best` with VPN routes | `cli` → `plugin/server` → `bgp-rib` `rib_nlri.go` | `TestShowBGPRIBBestFormatsVPNRoute` |
| 2 | Adds BLACKHOLE via export `policy { statement }` toward an unagreed eBGP peer | `policychain` → `filter_community` `blackholeReadvertiseRefused` | `test/plugin/blackhole-policy-add-refused.ci` |
| 3 | Runs `request peer <sel> teardown` vs `notify` with an over-length Shutdown Communication | `cli` → `cmd/peer` `handleTeardown` / `handlePeerNotify` | `TestTeardownAndNotifyShareShutdownContract` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| Red-first unit tests for AC-1..AC-12 | `internal/component/bgp/plugins/{cmd/peer,filter_community,rr,rib,adj_rib_in,rpki,nlri/{ls,mvpn,rtc,vpls,mup,flowspec}}/*_test.go` | Each plugin AC fails before repair and passes under `-race` after | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| RFC 9003 Shutdown Communication length | 0–128 octets | 128 | N/A | 129 |
| Community `AttrModAdd` buffer length (`valueSize` 4 / 8 / 12) | `n * valueSize` | `valueSize` | `valueSize - 1` | `valueSize + 1` |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `blackhole-policy-add-refused.ci` | `test/plugin/blackhole-policy-add-refused.ci` | Policy-added BLACKHOLE withheld from unagreed eBGP peer | |
| `bgp-rib-maximum-paths-reload.ci` | `test/reload/bgp-rib-maximum-paths-reload.ci` | Maximum-paths reload passes standalone | |
| `rpki-aspa-*.ci` | `test/plugin/rpki-aspa-*.ci` | All 7 RPKI ASPA tests receive Ze's EOR without timeout | |

### Interop Tests (Scope: plugin)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| Existing BLACKHOLE / SRv6 interop scenarios | `test/interop/scenarios/` | FRR / GoBGP | No regression on wire-visible plugin behaviors; BLACKHOLE policy withholding and SRv6 L3/L2 Service TLV selection hold end-to-end | |

## Files to Modify
- `internal/component/bgp/plugins/cmd/peer/peer.go` - unify Shutdown Communication contract with `notify` (AC-1)
- `internal/component/bgp/plugins/cmd/peer/admin.go` - shared Shutdown Communication validation helper (AC-1)
- `internal/component/bgp/plugins/cmd/peer/notify.go` - shared Shutdown Communication validation helper (AC-1)
- `internal/component/bgp/plugins/filter_community/blackhole.go` - evaluate egress-modified attributes (AC-2)
- `internal/component/bgp/plugins/filter_community/handler.go` - check `genericCommunityHandler` Add `Buf` via `wholeValues` (AC-9)
- `internal/component/bgp/plugins/rr/rr.go` - log `no established peers to forward to` below `ERROR` (AC-4)
- `internal/component/bgp/plugins/rib/rib_recovery.go` - `recoveryRoutes` handling for non-`bgp-rib` destinations (AC-6)
- `internal/component/bgp/plugins/rib/rib_nlri.go` - `formatNLRIAsPrefix` VPN RD plus prefix rendering (AC-7)
- `internal/component/bgp/plugins/rib/pool/srv6sid.go` - `ExtractSRv6SIDFull` family-aware L3 vs L2 Service TLV (AC-5)
- `internal/component/bgp/plugins/adj_rib_in/rib_shape_test.go` - delegate `declareShapes` to `command.PluginShapesFromDecls` (AC-11)
- `internal/component/bgp/plugins/nlri/ls/attr_node.go` - emit RFC 9552 Table 7 key `"A"` for bit 6 (AC-8)
- `internal/component/bgp/plugins/nlri/mvpn/types.go` - skip RD parse in `parseBody` for Leaf A-D type 4 (AC-10)
- `internal/component/bgp/plugins/nlri/rtc/rtc.go` - decode full NLRI section or refuse trailing `rest` bytes in `DecodeNLRIHex` (AC-8)
- `internal/component/bgp/plugins/nlri/vpls/vpls.go` - decode full NLRI section or refuse trailing `rest` bytes in `DecodeNLRIHex` (AC-8)
- `internal/component/bgp/plugins/nlri/mup/mup.go` - decode full NLRI section or refuse trailing `rest` bytes in `DecodeNLRIHex` (AC-8)
- `internal/component/bgp/plugins/nlri/flowspec/plugin.go` - decode full NLRI section or refuse trailing bytes in `DecodeNLRIHex` (AC-8)
- `internal/component/bgp/plugins/nlri/flowspec/plugin_decode.go` - support multi-NLRI section decode / trailing-byte check (AC-8)
- `internal/component/bgp/plugins/rpki/rpki.go` - repair EOR delivery root cause for `rpki-aspa-*.ci` if RPKI-side (AC-12)
- `test/reload/bgp-rib-maximum-paths-reload.ci` - verify standalone pass after reload fix (AC-3)
- `docs/architecture/api/text-format.md` - update `Current Format` MVPN paragraph to state Leaf A-D type 4 carries no RD per RFC 6514 §4.4 (AC-10)
- `docs/architecture/wire/bgpls-attribute-naming.md` - update TLV 1024 notes from `{O,T,E,B,R,V,RSV}` to `{O,A,E,B,R,V,RSV}` per RFC 9552 Table 7 (AC-8)

## Files to Create
- `test/plugin/blackhole-policy-add-refused.ci` - end-to-end policy-added BLACKHOLE refusal test (AC-2)

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No new config leaves or RPCs |
| YANG validation constraints | No | Existing schemas unchanged |
| YANG custom validators | No | Existing validators unchanged |
| CLI commands/flags | No | Existing commands repaired in place |
| CLI grammar (keyword before value) | No | No new verbs or keywords |
| Editor autocomplete | No | No schema additions |
| Functional test for new RPC/API | Yes | `test/plugin/blackhole-policy-add-refused.ci` |
| Pipe completeness | No | Existing pipe paths unchanged |
| Env var registration | No | No new env vars |
| Doctor check for runtime dependencies | No | No new runtime dependencies |
| Doctor code per problem class | Yes | Any newly added `Warn` (`rib_recovery.go`, `rr.go`) carries a declared doctor code and uses `sdk.Plugin.RaiseIssue` via `issuequeue` when raising transient issues |
| Prometheus counters/metrics | No | Existing counters remain sufficient |
| BGP family surface (new SAFI / capability / attribute) | No | No new family or attribute added |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|----------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Bug fixes only |
| 2 | Config syntax changed? | No | Existing schemas preserved |
| 3 | CLI command added/changed? | No | Existing commands repaired |
| 4 | API/RPC added/changed? | No | Existing RPCs repaired |
| 5 | Plugin added/changed? | No | Existing BGP plugins repaired |
| 6 | Has a user guide page? | No | Existing guides remain accurate |
| 7 | Wire format changed? | Yes | `docs/architecture/api/text-format.md` (MVPN type 4 no RD per RFC 6514 §4.4), `docs/architecture/wire/bgpls-attribute-naming.md` (TLV 1024 bit 6 `"A"` per RFC 9552 Table 7) |
| 8 | Plugin SDK/protocol changed? | No | All remaining ACs use the existing SDK and process protocol |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc9003.md`, `standards/rfc/short/rfc7999.md`, `standards/rfc/short/rfc6514.md`, `standards/rfc/short/rfc9252.md`, `standards/rfc/short/rfc9552.md`, `standards/rfc/short/rfc7911.md` |
| 10 | Test infrastructure changed? | No | Existing functional runner used |
| 11 | Affects daemon comparison? | No | No comparison change |
| 12 | Internal architecture changed? | No | Repairs inside existing plugin architecture |
| 13 | Route metadata keys added/changed? | No | No metadata key changes |
| 14 | Prometheus counters added/changed? | No | No new counters |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No registration changes |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Verified via `./le spec design documents`; `docs/architecture/api/text-format.md` and `docs/architecture/wire/bgpls-attribute-naming.md` updated in the same work |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/architecture/api/text-format.md` and `docs/architecture/wire/bgpls-attribute-naming.md` updated in the same work |

## Design presentation

### What changes

This child spec retires 12 BGP plugin journal rows already verified fixed at HEAD (`## Rows found already fixed`) and repairs the 12 remaining open BGP plugin defects under `ai/doors/bgp-plugins.md`: unifying `request peer teardown` and `notify` onto one RFC 9003 Shutdown Communication contract (AC-1), checking egress-modified attributes in the RFC 7999 BLACKHOLE gate (AC-2), repairing `test/reload/bgp-rib-maximum-paths-reload.ci` (AC-3), lowering normal `no established peers` logs in `bgp-rr` (AC-4), scoping `ExtractSRv6SIDFull` by L3 vs L2 family (AC-5), repairing `recoveryRoutes` for non-`bgp-rib` destinations (AC-6), rendering VPN RD + prefix in `show bgp rib best` (AC-7), handling trailing `rest` bytes in `DecodeNLRIHex` (`rtc`/`vpls`/`mup`/`flowspec`) and renaming BGP-LS Node Flag bit 6 to `"A"` (AC-8), guarding `genericCommunityHandler` Add `Buf` with `wholeValues` (AC-9), omitting RD parsing for MVPN Leaf A-D type 4 (AC-10), replacing the duplicate `declareShapes` loop in `adj_rib_in` with `command.PluginShapesFromDecls` (AC-11), and fixing the EOR timeout in `test/plugin/rpki-aspa-*.ci` (AC-12). All repairs follow the standing startup and policy rulings: essential BGP plugins (`bgp-rib` and BGP filters) return standard Stage 2 configuration errors governed by the daemon's boot and management-plane policy while additional services (including RPKI) and per-peer configuration errors leave `ze` in service; policy functional tests use `policy { statement }`; and RIB tests preserve per-prefix ordering without asserting wire order across different prefixes.

### Before and after

1. **`request peer teardown` vs `notify` (AC-1):** Before, a 129-octet Shutdown Communication was silently truncated by `teardown` and refused by `notify`. After, both apply the same RFC 9003 contract and answer identically.
2. **BLACKHOLE policy add toward unagreed eBGP peer (AC-2):** Before, `blackholeReadvertiseRefused` checked only received COMMUNITIES, so an export `policy { statement }` adding `65535:666` sent BLACKHOLE to an unagreed bilateral eBGP peer. After, the gate inspects the egress-modified attributes and withholds the route.
3. **VPN route display in `show bgp rib best` (AC-7):** Before, `formatNLRIAsPrefix` misread the leading label/RD octets and rendered an IPv4 VPN route as an invalid `/112` IPv4 prefix. After, it renders `<RD> <prefix>`.
4. **MVPN Leaf A-D type 4 & BGP-LS Node Flag bit 6 (AC-8, AC-10):** Before, MVPN type 4 misparsed 8 octets of its Route Key as `rd <rd>` and BGP-LS TLV 1024 emitted `"T"` for bit 6. After, MVPN type 4 emits `leaf-ad` with no bogus RD (RFC 6514 §4.4), BGP-LS emits `"A"` for bit 6 (RFC 9552 Table 7), and both design pages are updated in the same work.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Call `internal/core/report` directly from `bgp-rib` or `bgp-rr` | Breaks process-boundary parity when the plugin runs forked (`ai/doors/system.md`, `ai/doors/bgp-plugins.md`) |
| Keep the local shape loop in `adj_rib_in/rib_shape_test.go` | Duplicates `command.PluginShapesFromDecls` that all other plugins already share |
| Leave `docs/architecture/api/text-format.md` and `docs/architecture/wire/bgpls-attribute-naming.md` unchanged | Contradicts RFC 6514 §4.4 and RFC 9552 Table 7 and violates `ai/rules/documentation.md` (docs update in the same work) |

### Documents departed from

Both departures are settled by published IETF RFCs (`ai/META-DECISIONS.md`: "A departure, or any design choice, whose answer follows from what Thomas has already ruled (an agreed compatibility, an RFC, a decision row, how the design fits together) is not put to him: the main session decides it, records the decision and its reason in the spec, and the documentation is corrected in the same work"):

1. **`docs/architecture/api/text-format.md` (`Current Format`, AC-10):**
   - **Documented today:** `"It adds \`rd <rd>\` whenever the route body was long enough to hold a Route Distinguisher and that Route Distinguisher parsed. Route types 1 to 4 keep their body as octets, and ze still reads the Route Distinguisher at the front of it."`
   - **Before:** An MVPN Leaf A-D route (type 4) rendered `leaf-ad rd <bogus-rd>` by interpreting the first 8 octets of its variable Route Key as an RD.
   - **After:** Per RFC 6514 Section 4.4 (Leaf A-D NLRI = `Route Key (variable)` + `Originating Router's IP Address`, with no RD), `MVPN.parseBody` skips RD extraction for type 4, `MVPN.String()` renders `leaf-ad` without `rd`, and `docs/architecture/api/text-format.md` is updated in the same work to state that route types 1 to 3 read an RD while type 4 does not.

2. **`docs/architecture/wire/bgpls-attribute-naming.md` (`Node Attribute TLVs (RFC 7752 Section 3.3.1)`, AC-8):**
   - **Documented today:** TLV 1024 `Node Flag Bits` (`node-flags`) notes `"{O,T,E,B,R,V,RSV}"`.
   - **Before:** `lsNodeFlagBits.ToJSON` emitted `"T"` for bit 6 (RFC 7752 label).
   - **After:** Per RFC 9552 Section 5.3.1.1 Table 7 (which obsoletes RFC 7752 and names bit 6 `'A'` Attached Bit), `lsNodeFlagBits.ToJSON` emits `"A"` for bit 6, repository tests are updated, and `docs/architecture/wire/bgpls-attribute-naming.md` is updated in the same work to `{O,A,E,B,R,V,RSV}`.

### Choices for Thomas

none

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** — write red-first unit and wiring tests (`TestTeardownAndNotifyShareShutdownContract`, `TestShowBGPRIBBestFormatsVPNRoute`, `TestMVPNLeafADType4HasNoRD`, `test/plugin/blackhole-policy-add-refused.ci`).
2. **Phase: Commands & Filters (AC-1, AC-2, AC-9)** — `teardown`/`notify` RFC 9003 contract, BLACKHOLE egress-modified attributes, and `genericCommunityHandler` Add `Buf` `wholeValues` guard.
3. **Phase: RIB, Adj-RIB-In, RR, RPKI (AC-3, AC-4, AC-5, AC-6, AC-7, AC-11, AC-12)** — `bgp-rib-maximum-paths-reload.ci`, `rr` empty-destination log level, `ExtractSRv6SIDFull` L3/L2 scoping, `recoveryRoutes` non-`bgp-rib` destination handling, `formatNLRIAsPrefix` VPN RD rendering, `declareShapes` delegation, and `rpki-aspa-*.ci` EOR fix.
4. **Phase: NLRI plugins & docs (AC-8, AC-10)** — `DecodeNLRIHex` section walk/trailing-byte refusal (`rtc`, `vpls`, `mup`, `flowspec`), BGP-LS Node Flag `"A"` + `docs/architecture/wire/bgpls-attribute-naming.md`, and MVPN Leaf A-D type 4 RD omission + `docs/architecture/api/text-format.md`.

## Work Not Done

- BGP engine defects (`ai/doors/bgp-engine.md`) are owned by `plan/release/fixes/spec-bgp-one-off-defects-1-bgp-engine.md`.
- Functional `.ci` reds, Docker interop scenarios, and `standards/rfc/short/` enrollment (`ai/doors/le-tooling.md`) are owned by `plan/release/fixes/spec-bgp-one-off-defects-3-tests-and-interop.md`.
- Earlier already-fixed defects (33 journal rows, including AC-6, AC-59, AC-60, and all MRT rows) are retired in `plan/release/fixes/spec-bgp-one-off-defects.md`.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `conflicting-feature-contracts` | 2026-10-21 | `request peer <sel> teardown` |
| `guard-added-to-one-half-of-a-pair` | 2026-10-21 | `blackholeReadvertiseRefused` |
| `listener-refuses-the-peer-its-config-names` | 2026-10-17 | `test/reload/bgp-rib-maximum-paths-reload.ci` |
| `normal-state-logged-at-error` | 2026-10-22 | `updateRouteWithMeta` (`rr/rr.go`) |
| `silent-fall-through` | 2026-10-14 | `pool.ExtractSRv6SIDFull` |
| `silent-fall-through` | 2026-10-10 | `recoveryRoutes` |
| `gate-excludes-part-of-its-population` | 2026-08-10 | `genericCommunityHandler` Add `Buf` unchecked |
| `silent-fall-through` | 2026-10-14 | `show bgp rib best` VPN (`formatNLRIAsPrefix`) |
| `published-value-drifts-from-the-behavior-it-describes` | 2026-09-21 | `lsNodeFlagBits.ToJSON` bit 6 `T` not `A` |
| `validated-value-discarded-by-its-caller` | 2026-09-20 | `DecodeNLRIHex` discards `rest` (`rtc`, `vpls`, `mup`, `flowspec`) |
| `zero-value-as-valid-answer` | 2026-09-01 | mvpn `parseBody` reads a Leaf A-D Route Key as an RD (zero-RD face fixed by `rdPresent`) |
| `expected-message-never-sent` | 2026-10-31 | `test/plugin/rpki-aspa-*` time out waiting for Ze's EOR |

## Rows found already fixed

| Class file | Date | Surface | Evidence |
|------------|------|---------|----------|
| `bulk-rename-corruption` | 2026-09-06 | flowspec `destination` keyword | `5b9157c29d` updated `update_text_test.go`, `json_test.go`, `plugin_decode.go`, `speaker_test.go`, and guides to `destination-ipv4`/`destination-ipv6`/`source-ipv4`/`source-ipv6`; `parseComponentText` already refuses bare keywords |
| `bulk-rename-corruption` | 2026-09-04 | `plugins/cmd/update` | `5b9157c29d` updated all 23 FlowSpec test functions in `internal/component/bgp/plugins/cmd/update/update_text_test.go` and `TestJSONEncoderFlowSpec` in `internal/component/bgp/format/json_test.go` |
| `memo-suppresses-a-change-it-cannot-see` | 2026-08-30 | bmp `handleSenderUpdate` dedup | `1b2532378d` replaced per-peer hash set with per-stream previous-body comparison (`repeatsPrevious` in `internal/component/bgp/plugins/bmp/bmp_events.go`), emitting contradicting A → B → A sequences |
| `normal-state-logged-at-error` | 2026-10-23 | adj-rib-in `applyDecision` WARN for a verdict on a withdrawn pending route | `8a20a5d4d8` demoted expired early validation decision log in `sweepExpiredEarlyDecisions` to `Info`; `458dad4254` drops unversioned decisions (`MsgID == 0`) without buffering (`internal/component/bgp/plugins/adj_rib_in/rib_validation.go` returns `decisionOutcome`, emits no `WARN`) |
| `silent-fall-through` | 2026-10-04 | `insertPoolNLRIs`/`removePoolNLRIs` SAFI 4 | `a27a951239` added `insertLabeledEntry` branch in `insertPoolNLRIs` (`rib.go`); `f05bb38cfa` added `LabeledWithdrawnPrefix` in `FamilyRIB.Withdraw` (`storage/familyrib.go`) called by `removePoolNLRIs`; `3d4984a730` added once-per-peer-family `reportUnstorableFamily` warning under `codeDoctorBGPFamilyUnstorable` (`rib_unstorable.go`) |
| `gate-excludes-part-of-its-population` | 2026-08-18 | prefix-list `ge`/`le` missing combination | `d937919084` delegated `parseOneEntry` (`internal/component/bgp/plugins/filter_prefix/config.go`) to `policy.ParsePrefixBounds`, with full IPv4/IPv6 `ge`/`le` boundary coverage in `TestParseOneEntry` (`config_test.go`) |
| `green-that-could-not-have-been-red` | 2026-08-23 | `parsePrefixListEntries` multi-entry test feeds a shape no producer emits | `3c69ecaffa` & `d937919084` wired `configorder.Entries` and `configorder.OrderKey("entry")` across `filter_prefix`, `filter_aspath`, and `filter_community_match` with real map+order multi-entry tests (`TestParsePrefixListsTwoEntriesInNonLexicalOrder`, `TestParsePrefixLists_MultiEntryMapFormRejected`, and siblings) |
| `reference-checked-claim-unchecked` | 2026-10-13 | RFC9830-4.2.1-2/-6 `rfc9830_test.go` | `b73176e7ea` removed receive tags from encoder/transmit guards in `internal/component/bgp/plugins/nlri/srpolicy/rfc9830_test.go` and moved them onto reactor receive tests |
| `reference-checked-claim-unchecked` | 2026-10-13 | RFC9252-7-1/-2 `TestRFC9252FirstServiceTLVWins` | `7d37dcd562` added `TestRFC9252SecondL3ServiceTLVIgnoredWhenFirstHasNoSID` and `TestRFC9252SecondL2ServiceTLVIgnoredWhenFirstHasNoSID` (`internal/component/bgp/plugins/rib/pool/rfc9252_service_tlv_first_instance_test.go`) and narrowed `TestRFC9252FirstServiceTLVWins` |
| `unwired-feature` | 2026-08-12 | received LARGE_COMMUNITY in `rib show` | `debda0c3dc` wired received `b.LargeCommunities` via `largeCommunityByteList` under `"large-community"` in `enrichRouteMapFromEntry` (`internal/component/bgp/plugins/rib/rib_attr_format.go`) |
| `validated-value-discarded-by-its-caller` | 2026-09-03 | `announceAndTrack` lifetime | `1e23897200` changed `announceAndTrack` (`internal/component/bgp/plugins/cmd/announce/announce.go`) to `if opts.tagKey == "" && opts.duration <= 0`, arming the expiry timer for untagged `for <duration>` announcements |
| `definite-non-delivery-kept-as-unknown-outcome` | 2026-11-20 | bgp-rs keeps an `errAdjOutSession` refusal in `rs.unknownOutputs` for good | `2b3833fa5f` typed the refusal as `rpc.ErrTargetSessionRetired` via update-route `failure-cause` and dropped ended-target unknown outputs (80/80 Linux `.ci` runs pass; already `fixed:` in journal) |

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
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-12 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests (`./le test unit pkg path internal/component/bgp/plugins/<plugin>/` for each plugin an AC changes) and the functional suites `./le test functional plugin` and `./le test functional reload`, plus whatever `./le repo changed scope print both` reaches. GitHub CI verifies the pushed commit, and full whole-tree verification is Thomas's release check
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
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

## Review Gate

Pending implementation and independent review.
