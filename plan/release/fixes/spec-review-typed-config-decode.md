# Spec: Typed config decode and BGP diff consumption (DESIGN-REVIEW finding 3)

| Field | Value |
|-------|-------|
| Status | design |
| Scope | config |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | BGP reload verification and apply must judge the same parsed candidate, and BGP peer config must be decoded by its YANG types: today a file-configured daemon's `VerifyConfig` re-reads and re-parses the file with different inputs from the tree the coordinator hands apply, and the peer parser reads a malformed boolean as a valid `false` and a malformed number as absent. |
| RFC gaps | - |
| Depends | `spec-unify-config-diff` (closed, learned 1079). Piece A of the 2026-11-14 split of `plan/release/fixes/spec-yang-single-source-of-truth.md`. Its `uint64` value type landed in 037d7adeec (2026-11-28), and this spec carries the rest of piece A: the typed decode of BGP peer config, and `VerifyConfig` reading the handed tree on a file-configured reactor. Siblings: `plan/release/fixes/spec-validation-walks-every-schema-section.md` (piece B), `plan/release/fixes/spec-yang-defaults-applied-once.md` (piece C). Related: `plan/release/validation/spec-bgp-reload-rich-peer-no-bounce.md` owns the functional no-bounce coverage of a rich peer, which this spec does not add |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `ai/rules/planning.md`, `ai/rules/config.md`, `ai/doors/system.md`, `ai/doors/config-yang.md`, `ai/doors/bgp-engine.md`, `ai/doors/le-tooling.md`, and the source files in `## Current Behavior`.

## Task

Close the remaining config-pipeline defects of DESIGN-REVIEW finding 3 ("The stringly-typed middle") that piece A of `spec-yang-single-source-of-truth.md` holds.

1. **The `uint64` value type: done, by 037d7adeec.** `yangTypeToValueType` (`internal/component/config/yang_schema.go`) maps a YANG `uint64` to `TypeUint64`, `ValidateValue` (`schema.go`) parses it at 64 bits, `parseNumericRangeValue` (`leaf_value.go`) compares its ranges at 64 bits, and the web editor renders it as a text input. `TestSchemaValidateValue` and `TestUint64LeafRangeAcceptsMaxUint64` (`internal/component/config/schema_test.go`) prove it. This spec owes no further work on it; its owned journal row is flipped to fixed (see `## Owned journal rows`).
2. **String round-trip and hand parsing on the BGP subtree.** The BGP peer parsers (`PeersAndSkippedFromTree`, `parsePeerFromTree`, `parsePeerSettings`, `parseCaptureSettings`, `parseTTLSettings`, `parseBFDSettings` in `internal/component/bgp/reactor/config.go`, `applyAIGPSettings` in `config_aigp.go`, `parsePrefixLimitFromFamily` in `config_prefix.go`) read YANG-typed leaves out of `map[string]any` through local helpers. The caller, not the schema, picks each leaf's width, and the helpers answer a malformed value as a plausible one: `mapBool` reads every string but `"true"` and `"1"` as a valid `false`, so the refusal `applyAIGPSettings` writes for an invalid `enabled` can never fire, and `mapUint32` reads a malformed or out-of-width number as absent, so the leaf keeps its default with no message.
3. **The disk re-read on BGP `VerifyConfig`.** `ApplyConfigDiff` (`internal/component/bgp/reactor/reactor_api.go`) reads only the whole-config tree the reload coordinator hands it, through `loadPeersFromConfig` (`reload_tree.go`). `VerifyConfig` does so only on a fileless reactor. On a file-configured reactor it calls `loadPeersFullOrTree`, which calls `createReloadFunc` (`internal/component/bgp/config/loader_create.go`): that re-reads the file and parses it again with `config.LoadConfig` and the startup plugin list, while the tree the coordinator verifies and applies came from `parseReloadConfigText` (`cmd/ze/hub/main_reload.go`) with the candidate plugin selection, the started plugins and the accepted running config. Verify and apply therefore judge two parses of the candidate.

Goal:
1. Add a read-side, schema-driven typed leaf reader in a new package `internal/component/config/leafread`, keyed by the `*config.Schema` node of the container it reads, and move every BGP peer scalar leaf read onto it. String-backed `Tree` storage and the `ToMap`, `ToPluginMap` and `ToRunningMap` lowerings stay byte-identical.
2. Make `VerifyConfig` load peers through `loadPeersFromConfig` on every reactor, exactly as `ApplyConfigDiff` does, so verify and apply judge one parse and verify never reads the file.

**Explicitly out of scope (owned elsewhere, referenced not duplicated):**
- Command and response envelope, client `json.Valid` guessing: `spec-unify-response-envelope.md`.
- BGP hot-path filter text serialization ordering: `spec-unify-filters.md`.
- Redistribution text `update ...` command injection (`redistribute/consumer.go`): tracked separately.
- Generic reload map-diff deduplication: `spec-unify-config-diff` (closed, learned 1079).
- Moving non-BGP consumers onto the typed reader: post-release follow-on once this spec establishes it on BGP.
- Standalone `Reload()` (`reactor_api.go`), which takes no tree and exists to re-read the file on a standalone SIGHUP, and the section-only callers (`PeerDiffCount`, `ReconcilePeersWithJournal`, `configop.ReconcilePeers`), which receive only the `bgp` section without the top-level `policy` and `bfd` roots.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform contracts, `ConfigProvider` authority, process boundary
  → Decision: config is YANG-modeled and a change flows as a verify, apply, rollback transaction; `pkg/` and plugin JSON wire contracts do not change by accident.
  → Constraint: plugin config delivery (`{"bgp":{...}}` JSON) and `Tree.ToPluginMap` stay string-valued and byte-identical.
- [ ] `ai/doors/config-yang.md` - config component boundaries, string-valued plugin delivery, coercion check
  → Decision: every delivered value arrives as a JSON string, and a coercion handles `case string:` (`./le config coercion check`).
  → Constraint: the config component holds zero BGP imports; the typed reader is generic and schema-driven, with no BGP-specific type.
- [ ] `ai/doors/bgp-engine.md` - BGP reactor boundaries
  → Decision: the reactor never imports a plugin package; config loading stays behind `TreeReloadFunc` and `config.YANGSchema()`.
  → Constraint: `peerSettingsEqual` equivalence holds, so tree-loaded peers cause zero false session restarts.
- [ ] `ai/doors/le-tooling.md` - functional `.ci` tests
  → Constraint: the new functional test lives under `test/plugin/` and runs through `./le test plugin`.
- [ ] `docs/architecture/config/syntax.md` - "What a reader receives"
  → Decision: a plain leaf is a string at both ends, whatever its YANG type says.
  → Constraint: typed decode is read-side only and changes no lowering's map shape; the section gains a paragraph naming the typed reader.
- [ ] `docs/architecture/config/yang-config-design.md` - "Every delivered value is a JSON string", validation layers
  → Constraint: the typed reader decodes by the same `ValidateValue` lexical rules the parse already applied, so a value the parse accepts decodes and a value it refuses is refused.
- [ ] `docs/architecture/config/apply-ordering.md` - "The decisions", "Verify applies no dynamic group"
  → Decision: today "Only a file-configured reactor also holds the ReloadFunc, which re-reads the file; verify keeps the file."
  → Constraint: moving `VerifyConfig` onto `TreeReloadFunc` departs from that sentence, and the page is updated in the same change.
- [ ] `docs/architecture/core-design.md` - section 18a, "BGP Peer Reload: Swap or Restart"
  → Decision: `peerSettingsEqual` compares every field of `PeerSettings`.
  → Constraint: tree-parsed and file-parsed settings compare equal, field by field.
- [ ] `ai/rules/config.md` - YANG typing, string coercion, `configvalue` helpers
  → Constraint: every coercion handles `case string:` and never asserts `v.(bool)` or `v.(float64)` directly.

**Key insights:**
- The reason `VerifyConfig` kept the file route was that the file-backed verifier retained the optional schemas selected at boot (`TestReloadVerifierRetainsSelectedPluginSchema`). Commit da0a15d16b (2026-12-01, "config: link compiled built-in YANG at daemon startup") retired the `--plugin` text handover and that test with it, so the reason no longer holds. The doc comment of `loadPeersFromConfig` still cites the deleted test.
- Every production reactor holds the `TreeReloadFunc`: `CreateReactorFromTree` (`loader_create.go`) installs it whatever the config came from, and `CreateReactor` (`loader.go`) adds the `ReloadFunc` only for a config file.

## Current Behavior (MANDATORY)

**Source files read:** (verified against HEAD 680d967ad0 on 2026-12-07)
- [ ] `internal/component/config/schema.go` - `ValueType` holds `TypeUint16`, `TypeUint32`, `TypeUint64` (added by 037d7adeec), `TypeASN` and the other leaf types; `ValidateValue` parses each at its declared width.
- [ ] `internal/component/config/tree.go` - `Tree` stores scalar leaves as strings; `Get` answers the string; `ToMap`, `ToPluginMap` and `ToRunningMap` lower leaves as strings. No schema-driven typed accessor exists on `Tree` or over a delivered `map[string]any`.
- [ ] `internal/component/config/plugin_map.go` - `TreeFromPluginMap` rebuilds a `*Tree` from the `ToPluginMap` or `ToRunningMap` shape, string leaves included.
- [ ] `internal/core/configvalue/configvalue.go` - string-tolerant coercions `Bool`, `Int`, `LeafList`, `ListEntries`, `Section`; `Bool` and `Int` answer a value and whether one was read, and accept the delivered string.
- [ ] `internal/component/bgp/reactor/config.go` - `PeersAndSkippedFromTree`, `parsePeerFromTree`, `parsePeerSettings`, `parseCaptureSettings`, `parseTTLSettings`, `parseBFDSettings` and `GlobalsFromTree` read scalar leaves through `mapString`, `mapUint32`, `mapUint16`, `mapUint8` and `mapBool`. `mapBool` answers `s == "true" \|\| s == "1"` with `true` for "a value was read", whatever the string. `mapUint32`, `mapUint16` and `mapUint8` answer "absent" when the string does not parse at their width. A port is read with `mapUint32` and range-checked by hand against 1-65535.
- [ ] `internal/component/bgp/reactor/config_aigp.go` - `applyAIGPSettings` reads `enabled` and `originate` with `mapBool` and refuses when it answers invalid, which it never does; it reads `link-metric` with `strconv.ParseUint(fmt.Sprint(raw), 10, 64)`.
- [ ] `internal/component/bgp/reactor/config_prefix.go` - `parsePrefixLimitFromFamily` reads `maximum` and `warning` with `mapUint32` and `idle-timeout` with `mapUint16`, and reads `teardown` as true for any string but `"false"`.
- [ ] `internal/component/bgp/reactor/reactor_api.go` - `VerifyConfig` calls `loadPeersFromConfig` only when the reactor is fileless (`treeReloadFunc` set, and `reloadFunc` nil or `ConfigPath` empty); otherwise it calls `loadPeersFullOrTree`, which answers a held operation candidate or calls `loadPeersFromFileOrBlock`, which calls `reloadFunc(configPath)` when both are set. `ApplyConfigDiff` always calls `loadPeersFromConfig`. `Reload` is the standalone file path and takes no tree.
- [ ] `internal/component/bgp/reactor/reload_tree.go` - `loadPeersFromConfig` calls the installed `TreeReloadFunc` and refuses with `errNoTreeReload` when none is installed. Its doc comment says `VerifyConfig` keeps the file route because of `TestReloadVerifierRetainsSelectedPluginSchema`, a test da0a15d16b deleted.
- [ ] `internal/component/bgp/config/loader_create.go` - `CreateReactorFromTree` installs `createTreeReloadFunc` on every reactor. `createTreeReloadFunc` runs `config.TreeFromPluginMap` then `reloadPeersFromTree`; `createReloadFunc` reads the file (`storage.ReadReloadConfig`), parses it with `config.LoadConfig(text, path, cliPlugins)`, then runs `reloadPeersFromTree`.
- [ ] `internal/component/bgp/config/loader.go` - `CreateReactor` installs `createReloadFunc` for a config file, and its comment says Reload and VerifyConfig read the file.
- [ ] `internal/component/plugin/server/reload.go` - `reloadConfig` hands the same `newTree` to `s.reactor.VerifyConfig` and later to `ApplyConfigDiff`.
- [ ] `cmd/ze/hub/main_reload.go` - `diskConfigLoaders` reads the candidate once and parses it with `parseReloadConfigText(text, path, plugins, started, accepted, bootCA)`, then hands `Tree.ToRunningMap()` to the coordinator.

**Behavior to preserve:**
- Config file syntax and semantics; existing `.conf` and set-format files parse identically.
- Plugin config delivery: `ToMap`, `ToPluginMap`, `ToRunningMap`, `rpc.ConfigSection` JSON (`{"bgp":{...}}` with string leaf values and `@list` sidecars), and the verify, apply, rollback protocol stay byte-identical.
- Parsed `PeerSettings` for every valid config: zero new diffs in `peerSettingsEqual`, no dropped field (capabilities, static routes, families, dynamic groups, policy chains, BFD, AIGP, prefix limits).
- `ze config diff` output and `rpc.ConfigDiffSection` JSON.
- Standalone `Reload()` keeps loading from `reloadFunc(configPath)`.
- `VerifyConfig` keeps refusing a whole-config tree whose `bgp` node is not a container (`configBGPBlock`), and keeps running `resolveDisseminationSettings`, `validateConfigOpenSizes` and `verifyImportRelaxations` over the loaded peers.
- The `uint64` validation 037d7adeec landed.

**Behavior to change:**
- `VerifyConfig` loads through `loadPeersFromConfig` on every reactor, never calls `reloadFunc`, and refuses with `errNoTreeReload` on a reactor with no tree pipeline, as `ApplyConfigDiff` does.
- The BGP peer parsers read scalar leaves through the schema-driven typed reader. A present value that does not decode at its declared YANG type is refused with the peer, the leaf path and the value, never read as absent or false.
- `mapUint32`, `mapUint16`, `mapUint8` and `mapBool` are deleted from the reactor package, and the AIGP `link-metric` ad-hoc `strconv.ParseUint` goes with them.
- The stale comments on `loadPeersFromConfig`, `VerifyConfig`, `createReloadFunc` and `CreateReactor` are rewritten to the new behavior.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Tree reload pipeline (`TreeReloadFunc`) | `internal/component/bgp/reactor/reload_tree.go` `loadPeersFromConfig`; `internal/component/bgp/config/loader_create.go` `createTreeReloadFunc`, `reloadPeersFromTree` | Serves `ApplyConfigDiff`, restore admission, created peers and a fileless `VerifyConfig`: rebuilds a `*config.Tree` from the handed `ToRunningMap()` and runs `ResolveBGPTree`, `GlobalsFromTree`, `refuseIncompletePeers` and `buildPeerPopulations` with no disk read | Extends: `VerifyConfig` uses it on every reactor (AC-1, AC-2) |
| File reload seam (`loadPeersFullOrTree`) | `internal/component/bgp/reactor/reactor_api.go` `loadPeersFullOrTree`, `loadPeersFromFileOrBlock` | Answers a held operation candidate, else calls `reloadFunc(configPath)` when set, else parses the `bgp` block; called by a file-configured `VerifyConfig`, `peerDiffCount`, `ReconcilePeersWithJournal` and `configop.ReconcilePeers` | Replaces on `VerifyConfig` only; the section-only callers keep it because they hold no whole-config tree |
| `uint64` value type | `internal/component/config/yang_schema.go` `yangTypeToValueType`; `schema.go` `ValidateValue`; `leaf_value.go` `parseNumericRangeValue`; landed by 037d7adeec | Maps YANG `uint64` to `TypeUint64` and validates it and its ranges at 64 bits | Does not apply: already done; the typed reader decodes `TypeUint64` through it |
| Leaf value validation | `internal/component/config/schema.go` `ValueType`, `ValidateValue`; `leaf_value.go` `ValidateLeafValue` | Judges each leaf's lexical form and range at parse and `set` | Extends: the typed reader decodes through the same per-type rules, so it accepts what the parse accepts |
| Delivered config coercion helpers | `internal/core/configvalue/configvalue.go` `Bool`, `Int`, `LeafList`, `ListEntries`, `Section` | String-tolerant coercion of delivered `map[string]any` values, answering whether a value was read | Extends: the typed reader keeps their string tolerance and their "value read" answer, and adds the schema's declared type and an error for a present value that does not decode |
| Tree lowerings | `internal/component/config/tree.go` `ToMap`, `ToPluginMap`, `ToRunningMap`; `plugin_map.go` `TreeFromPluginMap` | Lower `Tree` to string-valued maps and back | Does not apply: AC-6 keeps all three byte-identical |
| Schema lookup | `internal/component/config/schema.go` `Schema.Get`, `Schema.Lookup`, `Schema.LookupTokenPath` | Answer the schema node at a path | Extends: the typed reader starts from the node these answer and descends by child name |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "A config change is a transaction of stream events (verify, apply, rollback) that each plugin answers for its own roots" | agrees | Verify and apply of the BGP roots both read the transaction's handed tree; the transaction protocol is unchanged |
| `ai/doors/bgp-engine.md` | Boundaries | the door covering `internal/component/bgp/reactor` and `internal/component/bgp/config` | "Never name a plugin package from the reactor." | agrees | The reactor reaches the tree pipeline through the `TreeReloadFunc` that `bgp/config` installs and the generic reader in `internal/component/config/leafread`; it names no plugin package |
| `ai/doors/config-yang.md` | Traps | the door covering `internal/component/config/leafread` | "**Values arrive as strings.** A direct `v.(bool)` or `v.(float64)` assertion silently takes the default." | agrees | The typed reader decodes the delivered string by the leaf's declared type and refuses a value it cannot decode; it asserts no native type as the only shape |
| `ai/doors/le-tooling.md` | Where it sits | the door covering `test/plugin` | "Functional `.ci` files live under `test/<suite>/` and run through `./le test <suite>` on the functional runner" | agrees | `test/plugin/reload-verify-reads-handed-tree.ci` follows the standard `.ci` format under `test/plugin/` |
| `docs/architecture/config/apply-ordering.md` | The decisions | modified page; anchored to `internal/component/bgp/reactor/reload_tree.go` and `internal/component/bgp/config/loader_create.go` | "Only a file-configured reactor also holds the ReloadFunc, which re-reads the file; verify keeps the file." | departs | `VerifyConfig` reads the handed tree on every reactor; the `ReloadFunc` stays only for standalone `Reload()` and the section-only callers. The paragraph "Verify applies no dynamic group" is rewritten in the same change (see `### Documents departed from`) |
| `docs/architecture/core-design.md` | 18a. BGP Peer Reload: Swap or Restart | the `// Design:` page of `internal/component/bgp/reactor/reactor_api.go` | "`peerSettingsEqual` (`reactor_api.go`) compares every field of `PeerSettings`, so a field nobody classified still counts as a change." | agrees | AC-3 requires tree-loaded and file-loaded `PeerSettings` to compare equal under `peerSettingsEqual`, and AC-4 requires the typed reader to produce identical `PeerSettings` for every valid config |
| `docs/architecture/config/syntax.md` | What a reader receives | modified page | "A plain leaf is a STRING at both ends, whatever its YANG type says." | agrees | Storage and every lowering stay string-valued; the typed reader is a read-side view over those strings, and the section gains a paragraph that names it |
| `docs/architecture/config/yang-config-design.md` | Every delivered value is a JSON string | the validation rules the reader decodes by | "The plugin config framework hands every YANG leaf value to a plugin's `ParseConfig` as a JSON string" | agrees | Plugin delivery is unchanged (AC-6); the typed reader runs in-process over the same strings |
| `docs/architecture/config/transaction-protocol.md` | 4. Stream Events | anchored to `internal/component/bgp/reactor/reload_tree.go` | "Plugins that reuse a tree-based parser reconstruct their delivered section with `config.TreeFromPluginMap`." | agrees | `VerifyConfig` joins `ApplyConfigDiff` on `createTreeReloadFunc`, which rebuilds the tree with `config.TreeFromPluginMap`; no stream event changes |
| `docs/architecture/api/process-protocol.md` | Config Reload Protocol | anchored to `internal/component/bgp/reactor/reactor_api.go` | "Config reload uses a two-phase verify/apply pattern:" | agrees | The two phases, their order and their payloads are unchanged; only the BGP reactor's verify reads the handed tree instead of the file |
| `docs/architecture/route-selection.md` | AIGP session policy | the `// Design:` page of `internal/component/bgp/reactor/config_aigp.go` | "Only an explicitly written `aigp` configuration activates the declared bus requirement (`bgp-rib` receiving `bgp:update` and `bgp:state`);" | agrees | `applyAIGPSettings` keeps its activation rule; it reads `enabled`, `originate` and `link-metric` through the typed reader, and a malformed `enabled` is now refused as its code already intends |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop" | agrees | The `session { flowspec-redirect-next-hop }` leaf is read through the typed reader as the same boolean with the same `false` default; the emission gate is unchanged |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "A condition-flip rebuild of a direct" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves the sent receipt and revision of a `refeed-local` rebuild as this row rules |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves route refusal accounting as this row rules |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves the commit refusal of kernel-only features under VPP interfaces as this row rules |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves the data-plane mismatch verdict as this row rules |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves the VPP firewall verifier as this row rules |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves data-plane selector naming as this row rules |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively" | agrees | Adds no session-level next-hop knob; the typed reader reads no egress next-hop leaf, and export-chain compilation runs in `reloadPeersFromTree` as before |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves the next-hop authoring forms as this row rules |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are" | agrees | `VerifyConfig` reaches `buildPeerPopulations` through `reloadPeersFromTree`, so the `next-hop:auto` tail and the `inactive:next-hop:auto` refusal are compiled at verify exactly as at apply |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves next-hop folding in export chains as this row rules |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | The refusal of egress-only next-hop modes on import chains stays at config load, which verify now reaches through the same tree pipeline as apply |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves the scope of the trailing `next-hop:auto` as this row rules |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves the publication of automatic filter-chain members as this row rules |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of" | agrees | A reload or commit whose BGP config cannot be loaded stays refused as a whole; at start the parse has already validated every leaf, so the typed reader adds no start refusal |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The rule of 2026-11-23 above, that" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves the VPP mismatch at start as this row rules |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The two rows of 2026-11-26 above" | agrees | The typed reader adds no start-time exclusion and changes no boot verdict; BGP keeps holding the boot |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "When a plugin whose `mandatory` value" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves the management plane kept when a mandatory plugin fails as this row rules |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`)" | agrees | `VerifyConfig` takes `r.mu` only to read the installed loader, as `loadPeersFromConfig` already does for `ApplyConfigDiff`; the filter-definition subscriber path is untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an" | agrees | The typed reader changes how a leaf is read, not how an incomplete peer is reported: `refuseIncompletePeers` stays in `reloadPeersFromTree`, and the affected peers are reported as before |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every" | agrees | Tree-loaded `PeerSettings` equal the file-loaded ones (AC-3), so the neighbours a commit retries are the same |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "A firewall term's `source-address` and `destination-address`" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves firewall address leaf-lists as this row rules |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves MPLS ingress pushes as this row rules |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "The RIB owes no order between" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves cross-prefix RIB output order as this row rules |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "The BGP RIB resolves next hops" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves connected-route loading by the RIB as this row rules |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "rather than placing a comment only above the line or splitting the list across multiple lines" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves `\| implied` rendering as this row rules |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a" | agrees | The `bus` subtree keeps its own parser (AC-4), so participant paths and registered defaults are unchanged |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `send > to` list written" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves `send > to` routing, whose `bus` parser stays (AC-4), as this row rules |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `receive > from` list limits" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves `receive > from` routing, whose `bus` parser stays (AC-4), as this row rules |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves the bus allow-lists, whose `bus` parser stays (AC-4), as this row rules |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "What is written on the participant" | agrees | `VerifyConfig` still runs `resolveDisseminationSettings` over the tree-loaded peers and groups, so the one compiled filter per participant and its commit refusals are unchanged |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves bus arbitration as this row rules |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves the bus defaults display as this row rules |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves gNMI listener TLS as this row rules |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal" | agrees | Adds no RIB or distribution setting to the `bgp` block or a peer; the `bus` subtree keeps its own parser |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves engine operations and plugin authorization profiles as this row rules |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves event delivery queues as this row rules |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only" | agrees | `VerifyConfig` runs on reload, which stays fail-closed; boot handling of a plugin only an optional dependency loads is unchanged |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "Narrow exception to the 2026-11-23 bus-filter" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves the AS_SET origination grant as this row rules |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves how a command path and its pipes split as this row rules |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "A pipe operation works on the" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves pipe operation semantics as this row rules |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "When BGP graceful restart is enabled" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves graceful-restart marker storage as this row rules |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "renders its scalar key-value block above and each nested list full-width below under its key heading" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves text and table rendering as this row rules |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "BGP peer `capabilities` and `statistics` views" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves the BGP peer capabilities and statistics views as this row rules |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "Interface admin state (`up`/`down`), MTU, MAC" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves interface admin changes as this row rules |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge" | agrees | The reader reads delivered maps, never the printed form; no printer changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into" | agrees | The reader reads delivered maps, never the printed form; grouped lists print as before |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves validation hint placement in context views as this row rules |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares" | agrees | The reader reads list entries under the key the operator wrote, as delivered; it generates no storage key |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "we should use/store the hash of" | agrees | No YANG source changes, so the cache hash check is not involved |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in" | agrees | No YANG source or generated file changes; the reader reads the schema the cache already provides |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config editor" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves CLI key conventions as this row rules |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "A peer with `rib from disable`" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves route refresh with `rib from disable` as this row rules |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves ExaBGP API 4 neighbor inspection as this row rules |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves the ExaBGP bridge as a bus endpoint as this row rules |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated ExaBGP" | agrees | Adds no RIB setting to a BGP peer; the `bus` subtree, which holds the switch, keeps its own parser |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`)" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves the ExaBGP wrapper UPDATE delivery format as this row rules |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "With no daemon running, a command" | agrees | `VerifyConfig` reads the tree the coordinator parsed against the schema the declared external plugins joined |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | "Ze excludes BGP route-flap dampening (RFC" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves the exclusion of route-flap dampening as this row rules |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | "Interface and neighbor change re-advertisement runs" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves re-advertisement coalescing as this row rules |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "The unit of an interface or" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves the unit of a re-advertisement as this row rules |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "A peer's link scope is published" | agrees | `VerifyConfig` applies nothing, so it publishes no link scope; the reload apply publishes it as before |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-11-22 | "Graceful Restart and Long-Lived Graceful Restart" | agrees | No graceful-restart leaf moves or changes type; the reader decodes each leaf where the YANG declares it |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves interop kernel capability checks as this row rules |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves the historical 4.2 api-flow comparison as this row rules |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves the scoped VPN helper repair as this row rules |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active saved" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves configuration restore from saved filter records as this row rules |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "During a live configuration restore, stage" | agrees | Restore admission already loads its candidate through `loadPeersFromConfig`, which this spec does not change |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Keep the BGP graceful-restart marker beside" | agrees | Not touched: this spec changes how BGP peer config leaves are decoded and which tree `VerifyConfig` reads, and leaves the graceful-restart marker as this row rules |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- A reload (SIGHUP, `ze config reload`, a CLI or web commit) reaches `diskConfigLoaders` (`cmd/ze/hub/main_reload.go`), which parses the candidate once and hands `Tree.ToRunningMap()` to `Server.ReloadConfigWithSelection`.
- Daemon start and `ze config validate` reach the BGP peer parsers through `CreateReactorFromTree` and `reloadPeersFromTree`.

### Transformation Path
1. The coordinator (`reloadConfig`, `internal/component/plugin/server/reload.go`) calls `VerifyConfig(newTree)` on the BGP reactor.
2. `VerifyConfig` checks the `bgp` node is a container, then calls `loadPeersFromConfig(newTree)`: `createTreeReloadFunc` rebuilds the tree with `TreeFromPluginMap` and runs `reloadPeersFromTree`. It never calls `reloadFunc`.
3. `reloadPeersFromTree` runs `ResolveBGPTree`, `GlobalsFromTree`, `refuseIncompletePeers` and `buildPeerPopulations`, which reach `PeersAndSkippedFromTree`.
4. The peer parsers open a typed reader at the schema node of the `bgp` container (`config.YANGSchema()`) over the delivered map, descend to each peer entry and its containers, and read each scalar leaf at its declared type. A present leaf that does not decode is a refusal naming the peer, the leaf path and the value.
5. `VerifyConfig` runs `resolveDisseminationSettings`, `validateConfigOpenSizes` and `verifyImportRelaxations` over the loaded peers. Apply later loads the same tree through the same path.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Reload coordinator to BGP reactor (`VerifyConfig`, `ApplyConfigDiff`) | Both read the whole-config `ToRunningMap()` through `loadPeersFromConfig`; zero disk reads | [ ] |
| Delivered `map[string]any` to BGP peer parser | The typed reader in `internal/component/config/leafread` resolves each leaf's `*LeafNode` and decodes its string | [ ] |
| Engine to plugins (`rpc.ConfigSection`, `DiffSection`) | `ToPluginMap` JSON and `transaction.DiffSection` unchanged | [ ] |

### Changed-Wire Census

**Search evidence:** Inspected `internal/component/config/tree.go` (`ToMap`, `ToPluginMap`, `ToRunningMap`), `internal/component/config/plugin_map.go` (`TreeFromPluginMap`), `internal/component/bgp/reactor/reactor_api.go` (`VerifyConfig`, `ApplyConfigDiff`), `internal/component/bgp/reactor/config.go` (`PeersAndSkippedFromTree`), `internal/component/plugin/server/reload.go` (`reloadConfig`) and `docs/architecture/api/process-protocol.md` ("Config Reload Protocol").

No wire format changes in this spec. Every cross-process contract (BGP messages, plugin config delivery through `Tree.ToPluginMap` with string leaves and `@list` sidecars, `transaction.DiffSection` and `rpc.ConfigDiffSection`, `ze config diff` output) stays byte-identical (AC-6). The typed reader is in-process and read-side over the unchanged maps, and `VerifyConfig`'s loader is an in-process call inside `internal/component/bgp/reactor`.

### Integration Points
- `config.YANGSchema()` and `Schema.Lookup` - the schema node the typed reader starts from.
- `ValidateValue` (`schema.go`) - the per-type lexical rules the reader decodes by.
- `loadPeersFromConfig` (`reload_tree.go`) - the one loader `VerifyConfig` and `ApplyConfigDiff` share.
- `PeersAndSkippedFromTree`, `parsePeerSettings`, `applyAIGPSettings`, `parsePrefixLimitFromFamily` - the BGP consumers of the reader.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | Verify that `VerifyConfig` and `ApplyConfigDiff` both read the handed tree through `loadPeersFromConfig`, with zero `reloadFunc` calls on reload |
| No unintended coupling (components stay isolated) | No | Verify that `internal/component/config/leafread` imports only `internal/component/config` and core packages, with zero BGP imports (`./le arch tier check`) |
| No duplicated functionality (extends existing, does not recreate) | No | Verify that `VerifyConfig` reuses `loadPeersFromConfig`, and the reader decodes through `ValidateValue` rather than a second parser |
| Zero-copy preserved where applicable (refs, not copies) | No | Verify that the reader reads the delivered maps in place, with no subtree clone |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | Verify that the reader dispatches only on the schema's `ValueType`, with no per-leaf or BGP case |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | No | The reader introduces no name a list must learn: each leaf's type comes from the YANG schema, which is the registry |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The `ToRunningMap()` tree the coordinator hands `VerifyConfig` carries every root (`bgp`, `policy`, `bfd`, `bus`) and the inactive intent `reloadPeersFromTree` needs, so it yields the `PeerSettings` the file route yields | `diskConfigLoaders` (`cmd/ze/hub/main_reload.go`) lowers the whole tree; `createTreeReloadFunc` already serves `ApplyConfigDiff` on the same tree | Verify would accept or refuse differently from apply | `TestTreeReloadMatchesFileReloadPeerSettings` over a rich fixture | unvalidated |
| A-2 | Every production reactor holds the `TreeReloadFunc` | `CreateReactorFromTree` (`loader_create.go`) calls `SetTreeReloadFunc` for every reactor; `CreateReactor` (`loader.go`) builds through it | A production `VerifyConfig` would refuse every reload | Grep of `SetTreeReloadFunc` callers at implementation, and the functional test on a file-configured daemon | unvalidated |
| A-3 | No delivered BGP config carries a boolean spelled other than `true` or `false`, so refusing `"1"` breaks no producer | RFC 7950 Section 9.5.1 boolean lexical form; the parse validates `TypeBool` through `ValidateValue` | A producer writing `"1"` would have its peers refused | Grep of producers and fixtures writing BGP boolean leaves; `./le test unit pkg path ./internal/component/bgp/reactor/` | unvalidated |
| A-4 | The unit tests that hand `VerifyConfig` an empty map on a file-configured reactor (`reactor_dynamic_swap_test.go`, `asn_notation_reload_test.go`, and any other a grep of `VerifyConfig(` finds) relied only on the file re-read, and keep their coverage when they hand it the candidate tree | `reloadConfig` (`internal/component/plugin/server/reload.go`) is the only production caller and passes `newTree` | A production caller would hand an empty tree | Grep of every `VerifyConfig(` caller, and `ze-test-judge` review of each changed test | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Moving `VerifyConfig` off `reloadFunc` breaks tests that passed an empty map and relied on the file, or bare reactors that had no tree pipeline | Failures in `reload_test.go` `TestReactorVerifyConfig*`, `reactor_dynamic_swap_test.go`, `asn_notation_reload_test.go`, `rfc8212_import_relax_test.go`, `dissemination_verify_test.go` | Hand each test the candidate tree and install the tree pipeline its reactor lacks, without lowering an assertion; `ze-test-judge` judges each change |
| R-2 | The typed reader refuses a synthetic map a reactor unit test builds by hand (a native Go bool or int, or a partial tree) | `internal/component/bgp/reactor/*_test.go` failures | The reader accepts the delivered string and the native Go value of the declared type, as `configvalue.Bool` and `configvalue.Int` do; a fixture holding a value its leaf's type refuses is corrected |
| R-3 | A peer parser reads a leaf from a container whose schema node the reader cannot find (a grouping reached through `ResolveBGPTree`, an augment) | Reader refusals naming an unknown leaf on a valid config | The reader descends the schema node by child name exactly as the parser descends the map; a missing node is an error in tests, never a silent default |
| R-4 | Scope spreads into non-BGP consumers or the section-only reload callers | Diff touches unrelated plugin packages | Limit the reader migration to the BGP peer parsers and the loader change to `VerifyConfig` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Reload verification could refuse a valid BGP config, or the typed reader could produce `PeerSettings` that differ from today's and restart sessions on a no-op reload |
| How is it reverted? | One commit revert; no persisted format, state key or wire protocol changes |
| Who else touches this path? | `internal/component/config` (every config consumer, the editor, gNMI, the web UI) and `internal/component/bgp/reactor`; siblings `spec-validation-walks-every-schema-section.md` and `spec-yang-defaults-applied-once.md` change validation and defaults in the same component |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A file-configured daemon reloads a candidate that changes one peer's remote AS | → | `VerifyConfig` and `ApplyConfigDiff` both load through `loadPeersFromConfig` | `test/plugin/reload-verify-reads-handed-tree.ci` |
| Daemon start with a peer whose `aigp link-metric` is `5000000000` | → | `applyAIGPSettings` reads `link-metric` through the typed reader's `uint64` decode | `test/plugin/reload-verify-reads-handed-tree.ci` (the start config carries the leaf, and `show bgp peer` reports it) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A reload on a file-configured reactor (`reloadFunc` with a config path, and `treeReloadFunc`) whose candidate changes one peer's remote AS | `VerifyConfig` loads peers, globals and dynamic groups from the handed tree through `loadPeersFromConfig`; the `reloadFunc` is called zero times during verify and apply; the change verifies, applies, and the peer comes back with the new remote AS | Standalone `Reload()` keeps `reloadFunc` because a standalone SIGHUP has no tree; `PeerDiffCount`, `ReconcilePeersWithJournal` and `configop.ReconcilePeers` keep `loadPeersFullOrTree` because they hold only the `bgp` section, without the `policy` and `bfd` roots |
| AC-2 | `VerifyConfig` on a reactor with no `TreeReloadFunc` | It refuses with the `errNoTreeReload` refusal `ApplyConfigDiff` gives, so verify and apply cannot read different sources | None: every production reactor holds the tree pipeline (A-2) |
| AC-3 | One BGP configuration (globals, groups, YANG defaults, static routes, policy chains, BFD, AIGP, prefix limits, dynamic groups) loaded through `createTreeReloadFunc` and through `createReloadFunc` | `PeerSettings`, `Globals` and the dynamic group configs compare equal under `peerSettingsEqual`, and a no-op reload swaps or restarts no peer | None: every `PeerSettings` field takes part in `peerSettingsEqual` (core-design 18a), so a divergence is a false restart |
| AC-4 | Every valid BGP peer config in the repository's BGP test configs, parsed by `PeersAndSkippedFromTree` | The typed reader yields `PeerSettings` identical to today's, and `mapUint32`, `mapUint16`, `mapUint8`, `mapBool` and the AIGP `strconv.ParseUint` no longer exist in `internal/component/bgp/reactor` | `mapMap` and the parsers of the multi-shape `family`, `capability`, `community` and `bus` subtrees stay, because they navigate structure rather than decode a scalar leaf |
| AC-5 | A delivered peer map whose scalar leaf does not decode at its declared type: `aigp enabled "yes"`, `connection local port "abc"`, `timer receive-hold-time "99999999999"`, `prefix maximum "-1"` | The parser refuses the peer with an error naming the peer, the leaf path and the value; the leaf is never read as absent or false | An absent leaf keeps its default, as today: absence is a valid answer, and a value that fails to decode is not absence |
| AC-6 | Plugin config delivery (`Tree.ToPluginMap`, `rpc.ConfigSection` JSON) and `ze config diff` on an unchanged fixture config | Output is byte-identical to the output before the change, and `./le config coercion check` passes | None: both are external contracts (`ai/doors/system.md`, `ai/doors/config-yang.md`) |
| AC-7 | `aigp link-metric` set to `5000000000` and to `18446744073709551615`, through daemon start and through a reload | `PeerSettings.AIGPLinkMetric` holds the exact value, read by the typed reader's `TypeUint64` decode; `0` is still refused as today | None: the leaf is `uint64 { range "1..max"; }`, and every value in that range survives |
| AC-8 | The typed reader asked for a leaf the schema node does not declare, or asked for a Go width that cannot hold the declared type (a 16-bit read of a `uint32` leaf) | It answers an error naming the path and the declared type, never a zero value | None: both are programming errors that a test must catch, not data |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Changes a peer's remote AS in the config file and reloads | `diskConfigLoaders` -> `ToRunningMap()` -> `VerifyConfig(tree)` -> `ApplyConfigDiff(tree)` -> `loadPeersFromConfig` -> typed parse -> reconcile, with no second read of the file | `test/plugin/reload-verify-reads-handed-tree.ci` |
| 2 | Sets `aigp link-metric 5000000000` on a peer | config parse -> `TypeUint64` validation -> `Tree` -> typed reader -> `PeerSettings.AIGPLinkMetric` | `test/plugin/reload-verify-reads-handed-tree.ci` |
| 3 | Runs `ze config diff`, and plugins receive their sections after an edit | `Tree.ToPluginMap()`, `DiffConfigs` -> string-valued JSON and `rpc.ConfigDiffSection`, unchanged | the existing config-diff and plugin `.ci` tests |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestVerifyConfigReadsHandedTreeOnFileConfiguredReactor` | `internal/component/bgp/reactor/reactor_api_test.go` | With both `reloadFunc` (counting) and `treeReloadFunc` installed, `VerifyConfig` and `ApplyConfigDiff` call the tree pipeline and the `reloadFunc` count stays 0 (AC-1); red at HEAD, where `VerifyConfig` calls `reloadFunc` | |
| `TestVerifyConfigRefusesWithoutTreePipeline` | `internal/component/bgp/reactor/reactor_api_test.go` | A reactor with no `TreeReloadFunc` refuses `VerifyConfig` with `errNoTreeReload` (AC-2) | |
| `TestTreeReloadMatchesFileReloadPeerSettings` | `internal/component/bgp/config/loader_test.go` | `createTreeReloadFunc` and `createReloadFunc` give `peerSettingsEqual` peers, equal globals and equal dynamic groups over one rich fixture (AC-3) | |
| `TestLeafReaderDecodesDeclaredTypes` | `internal/component/config/leafread/leafread_test.go` | The reader decodes `TypeUint64`, `TypeUint32`, `TypeUint16`, `TypeASN`, `TypeBool`, `TypeString` and enum leaves from the delivered string and from the native Go value, and answers absence for an absent leaf | |
| `TestLeafReaderRefusesMalformedValue` | `internal/component/config/leafread/leafread_test.go` | A present value its declared type refuses (`"yes"` and `"1"` for a boolean, `"abc"` and `"18446744073709551616"` for a `uint64`) is an error naming the path, never absence | |
| `TestLeafReaderRefusesUnknownLeafAndWidthMismatch` | `internal/component/config/leafread/leafread_test.go` | An undeclared leaf name and a Go width narrower than the declared type are errors (AC-8) | |
| `TestPeersFromTreeRefusesMalformedScalar` | `internal/component/bgp/reactor/config_test.go` | Each AC-5 input refuses its peer with the peer, leaf path and value; red at HEAD, where `aigp enabled "yes"` reads as `false` and the bad port reads as absent | |
| `TestPeersFromTreeTypedDecodeUnchanged` | `internal/component/bgp/reactor/config_test.go` | The BGP test configs yield the same `PeerSettings` as before the change (AC-4) | |
| `TestAIGPLinkMetricDecodesFull64Bit` | `internal/component/bgp/reactor/config_aigp_test.go` | `5000000000` and `18446744073709551615` decode exactly, `0` is refused (AC-7) | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `aigp link-metric` (`uint64`, `range "1..max"`) | `1..18446744073709551615` | `18446744073709551615` (also `5000000000`) | `0` (refused: non-zero) | `18446744073709551616` (refused: does not decode as `uint64`) |
| `connection local port`, `connection remote port` (`uint16`) | `1..65535` | `65535` | `0` (refused by the existing range check) | `65536` (refused) |
| `timer receive-hold-time` (`uint32` with its YANG range) | the declared range | the declared maximum | below the declared minimum (refused) | `4294967296` (refused: does not decode as `uint32`) |
| `bfd min-ttl` (`uint8`) | `0..255` | `255` | - | `256` (refused) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `reload-verify-reads-handed-tree` | `test/plugin/reload-verify-reads-handed-tree.ci` | A daemon started from a config file with a peer carrying `aigp link-metric 5000000000` reports that metric; the file is edited to change the peer's remote AS and reloaded; the reload verifies and applies, and the peer is re-created with the new remote AS | |

### Interop Tests (Scope: config)
Not applicable: an internal config-decoding and reload-loading change with no wire-visible effect. The existing BGP interop scenarios stay as a regression gate.

## Subsystems changed

- `internal/component/config/leafread/` - new package, the read-side schema-driven typed leaf reader: built from a schema node and the delivered map of that node, descending by child name, with one accessor per Go width (`uint64`, `uint32`, `uint16`, `uint8`, boolean, string) that decodes by the leaf's declared `ValueType` through the rules of `config.ValidateValue` and answers a value, absence, or an error naming the path. It imports `internal/component/config`; the config package itself does not change, and keeping the reader out of it keeps that package's API as it is.
- `internal/component/bgp/reactor/` - `VerifyConfig` loads through `loadPeersFromConfig` on every reactor; the peer parsers (`config.go`, `config_aigp.go`, `config_prefix.go`) read scalar leaves through the typed reader; `mapUint32`, `mapUint16`, `mapUint8` and `mapBool` are deleted; the comments on `VerifyConfig` and `loadPeersFromConfig` are rewritten.
- `internal/component/bgp/config/` - the comments on `createReloadFunc` and `CreateReactor` stop saying verify reads the file; `TestTreeReloadMatchesFileReloadPeerSettings` and the test updates of A-4.
- `test/plugin/` - `reload-verify-reads-handed-tree.ci`.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No YANG leaf or RPC is added |
| YANG validation constraints | No | Validation is unchanged; the reader decodes by the rules validation already applies |
| YANG custom validators | No | No `ze:validate` added |
| CLI commands/flags | No | No CLI command or flag added or changed |
| CLI grammar (keyword before value) | N-A | No CLI command added or changed |
| Editor autocomplete | No | No schema change |
| Functional test for new RPC/API | Yes | `test/plugin/reload-verify-reads-handed-tree.ci` proves the reload path end to end |
| Pipe completeness | N-A | No CLI output added or changed |
| Env var registration | No | No env var added or changed |
| Doctor check for runtime dependencies | N-A | No new file path, socket, service, kernel module, port, binary or certificate |
| Doctor code per problem class | No | A malformed delivered value is a reload or start refusal through the existing peer refusal path (`peerRefusalf`) |
| Prometheus counters/metrics | No | The existing `configReloads` and `configReloadErrors` cover reload outcomes |
| BGP family surface (new SAFI / capability / attribute) | N-A | No SAFI, capability or attribute added or changed |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Defect fix and internal decode change; no feature level changes |
| 2 | Config syntax changed? | No | Config file and `set` syntax are unchanged |
| 3 | CLI command added/changed? | No | No CLI command added or changed |
| 4 | API/RPC added/changed? | No | No API or RPC added or changed |
| 5 | Plugin added/changed? | No | No plugin added or changed |
| 6 | Has a user guide page? | No | `docs/guide/config-reload.md` describes reload as verify then apply, which stays true |
| 7 | Wire format changed? | No | See Changed-Wire Census |
| 8 | Plugin SDK/protocol changed? | No | `docs/architecture/api/process-protocol.md` unchanged |
| 9 | RFC behavior implemented, changed, or newly proven? | No | No RFC requirement row changes |
| 10 | Test infrastructure changed? | No | Uses the existing `.ci` runner |
| 11 | Affects daemon comparison? | No | Internal config pipeline repair |
| 12 | Internal architecture changed? | Yes | `docs/architecture/config/apply-ordering.md`, "The decisions", paragraph "Verify applies no dynamic group": verify reads the handed tree on every reactor, and the `ReloadFunc` serves only standalone `Reload()` and the section-only callers. `docs/architecture/config/syntax.md`, "What a reader receives": a paragraph naming the typed reader for in-process consumers. `ai/digests/config-pipeline.md`, step 6 (Reload): verify reads the handed tree |
| 13 | Route metadata keys added/changed? | No | No route metadata key changes |
| 14 | Prometheus counters added/changed? | No | No counter added or changed |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | Nothing registered changes |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `apply-ordering.md` anchors `loader_create.go` and `reload_tree.go`; `core-design.md` section 18a anchors `reactor_api.go` and stays true. `./le spec citation anchors` lists the rest at implementation |
| 17 | Existing docs show config/CLI/API examples for this area? | No | Config examples stay valid as written |

## Design presentation

### What changes

On a reload, the BGP reactor's verify step reads the candidate the reload coordinator already parsed, as its apply step does, instead of reading the config file again and parsing it a second time with different inputs. Verify and apply then judge one parse. Inside the BGP peer parser, every scalar leaf is read through one schema-driven typed reader, a new package beside the config component: the YANG schema decides each leaf's type, and a present value that does not decode at that type is refused with the peer, the leaf and the value. Today the parser reads such a boolean as `false` and such a number as absent, with no message. Plugin config delivery and `ze config diff` stay byte-identical. The `uint64` value type this spec once carried landed in 037d7adeec.

### Before and after

1. **A reload on a daemon started from a config file:**
   - Before: the coordinator parses the candidate with the candidate plugin selection, the started plugins and the accepted running config. BGP verify then reads the file again and parses it with `config.LoadConfig` and the startup plugin list. Apply uses the coordinator's parse.
   - After: verify and apply both use the coordinator's parse. The file is read once per reload.
2. **A malformed scalar in a delivered peer map** (a map that did not pass the YANG parse, such as one a test or a future producer builds):
   - Before: `aigp { enabled yes; }` reads as AIGP disabled, and `connection { local { port abc; } }` reads as no local port; the peer is accepted.
   - After: the peer is refused: `bgp peer upstream: aigp enabled: "yes" is not a boolean (true or false)`, and the same shape for the port.
3. **A config that passed the YANG parse:** no visible change. The same `PeerSettings` result, and the same sessions.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep the helpers and make them strict (`mapBool` refusing `"yes"`, `mapUint32` returning an error) | Fixes the silent answers, but the caller still picks each leaf's width by hand (a `uint16` port read as `uint32` and range-checked by hand), so the schema is not the authority; the schema-driven reader fixes both with no more code at each call site |
| Put the reader in `internal/component/config` itself | Works, but adds a consumer-side API to a package nearly everything imports; a package of its own that imports `config` keeps the reader's surface separate and its dependency one-way |
| Change `Tree.ToMap` or `Tree.ToPluginMap` to emit native JSON numbers and booleans | Breaks the published plugin config contract (`ai/doors/config-yang.md`, `docs/architecture/config/syntax.md`) and `./le config coercion check` for every in-tree and third-party plugin |
| Keep `VerifyConfig` on the file for a file-configured reactor | Verify keeps judging a second parse with different inputs from the one apply applies; the reason it was kept (the selected optional schemas) was retired by da0a15d16b |
| Keep a `VerifyConfig` fallback that parses the bare `bgp` block when no `TreeReloadFunc` is installed | Only a reactor-package test builds such a reactor, so the fallback is a branch for a state production cannot reach, and it would let verify judge what apply refuses (`ai/rules/simplicity.md`) |
| Move every non-BGP consumer onto the reader in this spec | Turns a targeted fix into a repo-wide refactor; the reader is established and proven on BGP first |
| Route the section-only callers through `TreeReloadFunc` by wrapping only `"bgp"` | `buildPeerPopulations` reads the top-level `policy` and `bfd` roots, so a `bgp`-only tree would drop policy chains and BFD checks |

### Documents departed from

- `docs/architecture/config/apply-ordering.md`, section "The decisions", paragraph "Verify applies no dynamic group":
  - Before: "Only a file-configured reactor also holds the ReloadFunc, which re-reads the file; verify keeps the file."
  - After: verify reads the tree the coordinator hands it on every reactor, the same tree apply reads; only a file-configured reactor also holds the ReloadFunc, which serves the standalone `Reload()` and the section-only callers, none of which receives a whole-config tree. The sentence "On a daemon started from stdin, verify runs the tree loader on the complete candidate" becomes true of every daemon.

### Choices for Thomas

none

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** - write `TestVerifyConfigReadsHandedTreeOnFileConfiguredReactor`, `TestPeersFromTreeRefusesMalformedScalar` and `test/plugin/reload-verify-reads-handed-tree.ci`.
   - Verify: the two unit tests fail at HEAD (`VerifyConfig` calls `reloadFunc`; `aigp enabled "yes"` reads as `false`).
2. **Phase: `VerifyConfig` reads the handed tree** - route `VerifyConfig` through `loadPeersFromConfig` on every reactor, rewrite the comments on `VerifyConfig`, `loadPeersFromConfig`, `createReloadFunc` and `CreateReactor`, update `docs/architecture/config/apply-ordering.md` and `ai/digests/config-pipeline.md`, and update the A-4 tests with `ze-test-judge` review.
   - Tests: `TestVerifyConfigReadsHandedTreeOnFileConfiguredReactor`, `TestVerifyConfigRefusesWithoutTreePipeline`, `TestTreeReloadMatchesFileReloadPeerSettings`, `reload-verify-reads-handed-tree.ci`.
3. **Phase: typed reader** - add `internal/component/config/leafread` with its tests, and the paragraph in `docs/architecture/config/syntax.md`, "What a reader receives".
   - Tests: `TestLeafReaderDecodesDeclaredTypes`, `TestLeafReaderRefusesMalformedValue`, `TestLeafReaderRefusesUnknownLeafAndWidthMismatch`.
4. **Phase: BGP parsers on the reader** - move the scalar reads of the peer parsers onto the reader and delete `mapUint32`, `mapUint16`, `mapUint8`, `mapBool` and the AIGP `strconv.ParseUint`.
   - Tests: `TestPeersFromTreeRefusesMalformedScalar`, `TestPeersFromTreeTypedDecodeUnchanged`, `TestAIGPLinkMetricDecodesFull64Bit`, `./le config coercion check`, `./le arch tier check`.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-8 has its implementation and a passing test |
| Correctness | Tree-loaded `PeerSettings` equal file-loaded ones under `peerSettingsEqual`; the boundary values of the Boundary Tests table behave as listed |
| Data flow | `VerifyConfig` and `ApplyConfigDiff` both read the handed tree through `loadPeersFromConfig` |
| Registration over hardcoding | The reader dispatches only on the schema's `ValueType`; no BGP import or per-leaf case in the reader |
| Coercion and wire preservation | `./le config coercion check` passes; `ToMap`, `ToPluginMap`, `ToRunningMap` and `ze config diff` are byte-identical |
| Rule: no-layering | `VerifyConfig` no longer calls `loadPeersFullOrTree`, and no parser keeps a hand helper beside the reader |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| No disk re-read in `VerifyConfig` | `TestVerifyConfigReadsHandedTreeOnFileConfiguredReactor` and `test/plugin/reload-verify-reads-handed-tree.ci` pass |
| Schema-driven typed decode on the BGP peer parser | `grep -rn "func mapUint\|func mapBool" internal/component/bgp/reactor/` returns nothing; the reader and parser tests and `./le config coercion check` pass |
| Docs updated | `apply-ordering.md`, `syntax.md` and `ai/digests/config-pipeline.md` updated, and `./le doc check all` passes |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | The reader refuses negative numbers, non-digits, values past the declared width and non-canonical booleans with an error, and never panics |
| No silent default fallback | A present malformed value is an error, never a zero, false or default |

### Failure Routing
| Failure | Route To |
|---------|----------|
| A false diff after `VerifyConfig` moves to the tree | Compare `TreeFromPluginMap` output against `LoadConfig` output in `TestTreeReloadMatchesFileReloadPeerSettings` |
| A unit test fails because it handed `VerifyConfig` an empty map | Hand it the loaded candidate tree and obtain `ze-test-judge` approval |
| `./le config coercion check` flags the reader | Every coercion handles `case string:` and asserts no native type as the only shape |
| 3 fix attempts fail | STOP. Report all 3 approaches. Ask the user. |

## Design Insights
<!-- LIVE: write immediately when you learn something. Route each lesson to its governing surface under ai/rules/planning.md. -->
- 2026-11-26: `ApplyConfigDiff`, `RebuildRunningPeers` and `createdPeerFromRunning` already loaded through `loadPeersFromConfig`; only `VerifyConfig` stayed on the file route.
- 2026-12-07: the `uint64` goal landed in 037d7adeec as part of the IPsec volume-lifetime work, and da0a15d16b removed the reason verify kept the file. `mapBool` answers "a value was read" for every string, so the AIGP refusal for an invalid `enabled` is dead code.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `declared-format-contradicts-payload.md` | 2026-10-13 | `yangTypeToValueType`: `uint64` validated as `uint32` |

The 2026-10-13 row is fixed by 037d7adeec (`TestSchemaValidateValue`, `TestUint64LeafRangeAcceptsMaxUint64`) and still reads `open:`; it is flipped to `fixed:` with that commit and those tests, no later than this spec's commit A.

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Route `VerifyConfig` through `loadPeersFromConfig` on every reactor, with no fallback | Keep the file on a file-configured reactor; keep a bare-block fallback for test reactors | Verify and apply judge one parse; the old reason for the file route is gone; the fallback serves only tests |
| Keep `Tree` storage and the lowerings string-valued, and add a read-side schema-driven reader in its own package | Store native types in `Tree`, emit JSON numbers in `ToPluginMap`, or add the reader to the config package | Keeps the plugin wire contract, `ze config diff` and the coercion check, removes the hand parsers, and leaves the config package's API unchanged |
| Migrate only the BGP peer parsers now | Repo-wide migration in one spec | Keeps this fix closeable while it establishes the reader |

## Known Limitations
- Non-BGP config consumers keep their own coercions until a post-release follow-on moves them onto the reader.
- Standalone `Reload()` keeps reading `reloadFunc(configPath)`, and the section-only callers keep `loadPeersFullOrTree`, because none of them holds a whole-config tree.

## Review Gate

<!-- BLOCKING (ai/rules/planning.md Review Gate). Filled by /ze-implement's /ze-review gate over the complete diff. -->

### Run 1 (initial)
| # | Severity | Finding | Location | Action |
|---|----------|---------|----------|--------|
|   | BLOCKER / ISSUE / NOTE | [what /ze-review reported] | file:line | fixed in `<commit/line>` / deferred (id) / acknowledged |

### Fixes applied
- [short bullet per BLOCKER/ISSUE, naming the file and change]

### Run 2+ (re-runs until clean)
| # | Severity | Finding | Location | Action |
|---|----------|---------|----------|--------|

### Final status
- [ ] `/ze-review` re-run shows 0 BLOCKER, 0 ISSUE
- [ ] All NOTEs recorded above (or explicitly "none")

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-07 |
| Checked at | 680d967ad0 |
| Verdict | REWORK |
| Evidence | Goal 1 (`uint64`) landed in 037d7adeec: `yangTypeToValueType` (`internal/component/config/yang_schema.go`) answers `TypeUint64`, `ValidateValue` (`schema.go`) parses it at 64 bits, `parseNumericRangeValue` (`leaf_value.go`) takes it, and the web editor renders it as text (`internal/component/web/handler_config_leaf.go` `leafInputType`, `fragment.go` `valueTypeToFieldType`) |
| Evidence | Goal 3 is half done: `VerifyConfig` (`internal/component/bgp/reactor/reactor_api.go`) reads the handed tree only when the reactor is fileless; a file-configured reactor still calls `loadPeersFullOrTree` and `reloadFunc` |
| Evidence | The reason verify kept the file, `TestReloadVerifierRetainsSelectedPluginSchema`, was deleted by da0a15d16b; `loadPeersFromConfig` (`reload_tree.go`) still cites it |
| Evidence | Goal 2 is open: `mapUint32`, `mapUint16`, `mapUint8` and `mapBool` (`internal/component/bgp/reactor/config.go`) still decode the peer leaves, with callers in `config_aigp.go` and `config_prefix.go` too |
| Not verified | No test was run for this disposition: an agent runs none |

The spec was written before 037d7adeec landed the `uint64` value type, so its first goal, its web editor work and two of its acceptance criteria described work already done; they are now recorded as done and removed from the design. The `VerifyConfig` goal was narrowed to the file-configured reactor, the only case left, and its old fallback for reactors without a tree pipeline was dropped because only tests build one. The typed-decode goal stands, and the reading of the helpers at HEAD added a concrete defect to it: a malformed boolean reads as `false` and a malformed number as absent. The file lists were replaced by `## Subsystems changed`, and the design documents were re-derived from those directories.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Scope, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names feature code, not only tests
- [ ] Current Behavior, Existing Mechanisms, Design documents, Data Flow (with Changed-Wire Census), and Design presentation sections completed
- [ ] AC-1..AC-8 carry positive observable assertions and Permitted Survivors and Why
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration and Documentation checklists answered Yes/No/N-A with source evidence

### Goal Gates (MUST pass)
- [ ] AC-1..AC-8 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/config/leafread/`, `./le test unit pkg path ./internal/component/bgp/reactor/`, `./le test unit pkg path ./internal/component/bgp/config/`, `./le config coercion check`, `./le arch tier check`, `./le doc check all`, and `test/plugin/reload-verify-reads-handed-tree.ci`. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit
- [ ] Feature code integrated (`internal/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own or a stated non-goal

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests N-A (internal config change; existing BGP interop is the regression gate)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `./le spec review record`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; owned journal row `declared-format-contradicts-payload.md` (2026-10-13) marked fixed
- [ ] **Commit A:** code + tests + docs + edited spec + journal row update
- [ ] **Commit B:** `remove plan/release/fixes/spec-review-typed-config-decode.md` only, in the same `./le commit create` script
