# Spec: Daemon runtime one-off defects (2) - Config TreeFromPluginMap unordered multi-entry lists

| Field | Value |
|-------|-------|
| Status | design |
| Scope | config |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | Fixes silent zero-peer loading when `TreeFromPluginMap` reconstructs a keyed list holding two or more entries without an `@<list>` order key |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-22 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent umbrella: `plan/release/fixes/spec-daemon-runtime-one-off-defects.md`. This child owns the one remaining open `internal/component/config/` journal row routed from the umbrella.

## Task

Fix `TreeFromPluginMap` (`internal/component/config/plugin_map.go`) for unordered multi-entry keyed lists (`zero-value-as-valid-answer`, 2026-10-30):

When `TreeFromPluginMap` receives a plugin config map whose keyed list container (such as `peer`) holds two or more active map entries and no `@<key>` (`configorder.OrderKey(key)`) order array, it populates `item.target.lists[key]` but populates `item.target.listOrder[key]` only when `ordered` is true OR `entries == 1`. Because `GetListOrdered` reads `listOrder[key]`, any downstream consumer (including the BGP reload pipeline) sees zero entries and returns a nil error instead of the configured entries or an error. The BGP reactor reaches this: `writePeerList` (`internal/component/bgp/reactor/reactor_api.go`) deletes the `@peer` key when the order it holds does not name every peer, and `reactor/operation.go` then rebuilds the running tree with `config.TreeFromPluginMap(a.GetConfigTree())`.

When `!ordered` and `allMaps` is true and `entries >= 1`, collect the active map keys (skipping inactive member metadata and written-key records, the same two exclusions the entry count already applies), sort them deterministically with `slices.Sort`, and store them in `item.target.listOrder[key]`. When `@<key>` IS present (`ordered == true`), keep its explicit operator-defined order unchanged (and keep returning an error when `@<key>` is malformed or has no keyed list).

Added 2026-12-22 (`membership-answered-by-a-scan-per-item`, read, not run or measured): each repeated `name value;` statement of a leaf-list makes `appendMembersLocked` (`internal/component/config/tree.go`) build the set of all members again and join the scalar mirror again, so N statements cost N squared. The load must grow in step with the number of statements (AC-4). `plan/release/fixes/spec-config-yang-list-key-leaf-list.md` deletes the skip of a repeated member, and the set with it, but not the join of the mirror.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform contracts and registration boundaries
  → Constraint: `ConfigProvider` is the single config authority; the repair stays inside the existing converter and adds no second reconstruction path.
- [ ] `ai/doors/config-yang.md` - config pipeline, plugin maps, and transaction protocol
  → Constraint: a plugin lowers its config with `Tree.ToPluginMap`; `TreeFromPluginMap` is its inverse and MUST reconstruct every entry the lowering carried, ordered or not.
- [ ] `docs/architecture/config/transaction-protocol.md` - delivered config sections and reconstruction
  → Decision: verify, apply and rollback all read the reconstructed tree, so a silently empty list is a wrong answer in every phase, never a no-op.
- [ ] `docs/architecture/config/syntax.md` - `## Design decisions`
  → Constraint: a deactivated entry never shares its key with another entry (2026-12-05), so sorting active keys never meets two entries under one name.

## Current Behavior (MANDATORY)

Re-verified at HEAD `ab1b1789a4` on 2026-12-07 (the defect is still present):

- [ ] `internal/component/config/plugin_map.go` - `TreeFromPluginMap` (L69-132, the `map[string]any` case) counts active entries while skipping `IsInactiveMemberMetadata` and `writtenListKeyOf` private records (L73-90), restores each written key with `setListEntryKeyLocked` (L91-103), fills `listOrder[key]` from `configorder.Entries` when `@<key>` is present (L104-113), stores `lists[key]` (L119), and writes `listOrder[key]` for an unordered list only inside `if entries == 1` (L120-131). For `entries >= 2` without `@<key>`, `item.target.lists[key]` contains all entries while `item.target.listOrder[key]` stays empty, so `GetListOrdered(key)` returns an empty slice with nil error.
- [ ] `internal/component/bgp/reactor/reactor_api.go` - `writePeerList` (L1036-1044) writes `@peer` only when the order names every peer, and otherwise deletes it; `internal/component/bgp/reactor/operation.go` (L275) rebuilds the running tree with `config.TreeFromPluginMap(a.GetConfigTree())` and summarizes its peers with `infra.SummarizeBGPPeers`.

**Behavior to preserve:**
- Lists carrying `@<key>` (`configorder.OrderKey(key)`) retain their exact declared order from `configorder.Entries`, and invalid `@<key>` values still return an error.
- Inactive member metadata (`IsInactiveMemberMetadata`) continues to be excluded from active `listOrder` entries and restored afterward by `restoreRunningMembers`.
- Written-key records (`writtenListKeyOf` private names) stay out of `listOrder` and keep restoring each entry's written key through `setListEntryKeyLocked`.
- Single-entry unordered lists continue to populate `listOrder[key]` with that one key.

**Behavior to change:**
- Multi-entry unordered keyed lists (`allMaps && !ordered && entries >= 1`) populate `item.target.listOrder[key]` in deterministic ascending key order (`slices.Sort`) instead of leaving `listOrder[key]` empty.

## Existing Mechanisms (MANDATORY)

Verified at HEAD on 2026-12-07.

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Plugin map to config tree reconstruction | `internal/component/config/plugin_map.go` `TreeFromPluginMap`; `internal/core/configorder` `OrderKey`, `Entries` | Rebuilds `*config.Tree` from delivered plugin JSON maps; populates `listOrder` only when `@<key>` exists or `entries == 1` | Extends: populates sorted deterministic `listOrder` for any unordered `allMaps` keyed list with `entries >= 1` |
| Active-entry filters | `internal/component/config/plugin_map.go` `IsInactiveMemberMetadata`, `writtenListKeyOf` | Already skip inactive metadata and written-key records when counting entries | Extends: the sorted collection applies the same two filters, so it cannot disagree with the count |
| BGP running peer list writer | `internal/component/bgp/reactor/reactor_api.go` `writePeerList`, `peerEntryOrder` | Drops `@peer` rather than writing a partial order; `peerEntryOrder` answers an empty order for two or more peers when `@peer` is absent or is not a `[]string` (it does not read the `[]any` form `configorder.Entries` accepts) | Does not apply under the current design: its refusal to write a partial order stays; the converter it feeds stops reading the missing order as an empty list. Option B of `### Choices for Thomas` repairs it instead |
| The never-invent-order guard | `internal/component/config/plugin_map.go` doc comment of `TreeFromPluginMap`; `internal/component/config/plugin_map_test.go` `TestTreeFromPluginMapDoesNotInventOrder`; `docs/architecture/config/transaction-protocol.md`, "4. Stream Events" | A two-entry first-match `rule` map without `@rule` must not gain an order: lowering the rebuilt tree again carries no `@rule`, so `configorder.Entries` refuses it | Replaced under the current design (option A): the sorted fill gives that map an order, so the test goes red and the contract changes; kept under option B. See R-2 |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-------------------------------------------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "**Config is YANG-modeled, and `ConfigProvider` is its single authority** for the editor, the web UI, subsystems and plugins." | agrees | Repairs `TreeFromPluginMap` in place so delivered plugin maps reconstruct complete ordered lists without silently dropping entries. |
| `docs/architecture/config/transaction-protocol.md` | 4. Stream Events | `// Design:` page of `internal/component/config/plugin_map.go` | "An absent order stays absent, and malformed order is refused rather than substituted with Go map iteration order." | departs | The design fills an absent order of a multi-entry list with its sorted keys, so an absent order no longer stays absent. Go map iteration order is still never used. The same contract is in the doc comment of `TreeFromPluginMap` ("an absent order is never invented for a multi-entry list") and is asserted by `TestTreeFromPluginMapDoesNotInventOrder`; see `### Documents departed from` and `### Choices for Thomas`. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops" | agrees | No command path or pipe changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "A pipe operation works on the answer of the command before it." | agrees | No pipe operation changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | The graceful-restart marker is not touched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "renders its scalar key-value block above and each nested list full-width below" | agrees | No output rendering changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "never subcommands under" | agrees | No BGP peer command or pipe changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "are declarative through configuration editing and" | agrees | No interface command is added. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "refuse to start Looking Glass unless auth-mode" | agrees | The looking glass is not touched. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie (matching the web UI)" | agrees | No authentication surface changes. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | No API route changes. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC profile" | agrees | No dispatch or authorization changes. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "is sent to the login page and returned to the page it asked for after login" | agrees | No browser login flow changes. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The shared-secret authentication mode, and the leaf that holds its value" | agrees | No `auth-mode` leaf or value changes. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | No listener transport changes. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | The RFC 8522 API is not touched. |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active saved filter records in an existing backup." | agrees | Restore reads no reconstructed plugin map differently; no restore record changes. |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "During a live configuration restore, stage the selected configuration with its filter inputs." | agrees | Restore staging is not touched. |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Keep the BGP graceful-restart marker beside the database" | agrees | The marker is not touched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No data-plane verdict changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "by one verdict that is the same at each" | agrees | No start or commit verdict changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides whether" | agrees | No firewall verifier or `ze:backend` annotation changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | No selector value changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No next-hop rewriting changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting through one underlying" | agrees | No policy authoring form changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "are BGP engine steps compiled into" | agrees | No chain step changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "use standard last-write-wins folding" | agrees | No next-hop folding changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No next-hop address handling changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | No route origination changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "is published through one queryable implied-filter seam" | agrees | No implied-filter display changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The configuration of one service never makes" | agrees | No start refusal is added: a reconstruction that used to read empty now reads the configured entries. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "is superseded for the start: ze starts, that feature stays off" | agrees | No data-plane mismatch handling changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | No boot-holding rule changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "ze keeps only the management plane running" | agrees | No boot-failure handling changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "reaches the peers without the reactor lock" | agrees | No reactor locking changes; the repair is inside the converter. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family" | agrees | The fix serves this row: a configured peer stops vanishing from the reconstructed tree, so `infra.SummarizeBGPPeers` sees every peer and reports an incomplete one rather than omitting it in silence. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour" | agrees | The fix serves this row: a peer operation over the running tree finds the configured neighbour rather than reporting it not running. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | Leaf-list reconstruction is unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through" | agrees | No MPLS or RIB path changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "keeps the line intact and places an inline" | agrees | No `\| implied` display changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path." | agrees | No bus participant changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "replaces the destinations its messages have by registration" | agrees | No `send > to` handling changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "limits who may address a participant" | agrees | No `receive > from` handling changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names" | agrees | No allow-list changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "compile into one filter per participant" | agrees | No bus filter compilation changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants" | agrees | No arbitration is added. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote" | agrees | No display changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | No gNMI listener changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No RIB distribution setting is added. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "store the hash of the yang we pre-compiled" | agrees | No YANG or schema cache changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build." | agrees | No generated file is added. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "follow shell key conventions" | agrees | No CLI key handling changes. |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "installs it on the running listener at that reload" | agrees | No managed listener changes. |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "Allow first provisioning and later edits from the device" | agrees | No fleet editing changes. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "starts each declared external program in query mode, never its run loop" | agrees | No declared-schema publication changes. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "checks only the kernel capabilities it actually requires" | agrees | No interop suite changes. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison" | agrees | No interop comparison changes. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4." | agrees | No VPN helper changes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries" | agrees | No engine operation is added. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No event delivery changes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "a plugin that only an optional dependency edge loads" | agrees | No plugin boot policy changes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "mints one internal, non-wire boolean grant" | agrees | No grant changes; the delivered config section's wire shape is unchanged. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No listener changes. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The web and looking glass use the shared" | agrees | No certificate selection changes. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A certificate that cannot be presented never stops ze from starting." | agrees | No certificate handling changes; PKI reconstruction through `TreeFromPluginMap` keeps every certificate entry. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "answers on every listener the operator configures, HTTP or HTTPS" | agrees | The RFC 8522 API is not touched. |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "resolves next hops against directly connected networks" | agrees | No RIB dependency changes. |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision of 2026-11-25 | "After the configured offline grace period from declaration" | agrees | No fleet alarm changes. |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-11-28 | "A Ze release is named by calendar version" | agrees | No release naming changes. |
| `docs/architecture/appliance/self-update.md` | Design decisions | decision of 2026-11-28 | "The automatic update is for Linux only." | agrees | No update path changes. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only." | agrees | The change is in map-to-tree reconstruction; no printer, screen form or saved form changes. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | Grouped-list printing is untouched; the reconstructed tree holds the same entries the printer would see from a parse. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that opens a context" | agrees | No validation hint or editor view changes. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key with another entry of the same list." | agrees | The sorted order holds active keys only, each once; deactivated entries stay out of `listOrder` and keep their own key through `restoreRunningMembers`, so no generated key or translated key appears. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `config.TreeFromPluginMap(m map[string]any)` called by reload, PKI, BGP, and plugin config parsers reconstructing a `*config.Tree` from a plugin config map; in the daemon, the BGP reactor's operation path (`reactor/operation.go`) over the running tree that `writePeerList` wrote.

### Transformation Path
1. `TreeFromPluginMap` visits each `map[string]any` value in the explicit work queue.
2. When `allMaps` is true and `@<key>` is present, `configorder.Entries` fills `item.target.listOrder[key]` in declared order.
3. When `allMaps` is true and `@<key>` is absent (`entries >= 1`), active map keys (excluding `IsInactiveMemberMetadata` and `writtenListKeyOf` private records) are collected, sorted with `slices.Sort`, and stored in `item.target.listOrder[key]`.
4. Downstream `tree.GetListOrdered(key)` returns every active entry in deterministic order.

### Boundaries Crossed
- Stays entirely within `internal/component/config`. No upward or cross-component imports added.

### Integration Points
- `config.Tree.GetListOrdered`, `configorder.Entries`, and every plugin/BGP config consumer calling `TreeFromPluginMap`.

### Changed-Wire Census

No wire format, RPC payload, event schema, or external protocol changes in this spec. `TreeFromPluginMap` is an in-process map-to-tree helper inside `internal/component/config`.

### Architectural Verification
- [ ] Two-entry and multi-entry unordered keyed list maps reconstruct all active entries via `GetListOrdered` in deterministic sorted order
- [ ] Explicit `@<key>` order metadata still takes precedence over lexicographic sorting

## Risks & Assumptions

### Assumptions
- A-1: Callers that require operator-specified ordering (such as policy chains or ordered lists) already carry `@<key>` via `Tree.ToPluginMap` / `Tree.ToRunningMap`; deterministic lexicographic ordering applies only when `@<key>` was omitted. Basis: the `ordered` branch reads `configorder.Entries` first. If wrong: an ordered list lowered without `@<key>` would load sorted rather than in written order. Validation: the unit test asserts `@<key>` order wins over sorting.
- A-2: A daemon route delivers a peer map of two or more entries without `@peer` to `TreeFromPluginMap`: `writePeerList` deletes the key whenever its order does not name every peer, and `reactor/operation.go` reads that running tree. Basis: the journal row (found under `spec-bgp-rfc8212-ebgp-default-reject`) and the two producers above. If wrong: the functional test cannot go red at HEAD through the daemon. Validation: the implementer runs the functional test at HEAD before the fix and records the red; if no daemon route produces the map, that finding and the route searched are written into this spec and the unit test carries the red alone.

### Risks
- R-1: Inactive member metadata keys or written-key records leaking into active `listOrder`. Early signal: `GetListOrdered` returns a metadata name or a generated key. Mitigation: the collection reuses the exact two filters of the entry count, and the unit test carries one of each.
- R-2: The sorted fill breaks a deliberate guard. `TestTreeFromPluginMapDoesNotInventOrder` asserts that a two-entry first-match `rule` map without `@rule` stays orderless, so that `configorder.Entries` refuses it after the rebuilt tree is lowered again, and the doc comment of `TreeFromPluginMap` and `transaction-protocol.md` "4. Stream Events" state the same contract. `TreeFromPluginMap` holds no schema, so it cannot tell a list whose order is significant (`ze:ordered`, a first-match policy) from one whose order is not (`peer`): under the sorted fill a malformed first-match policy loads in key order instead of being refused, which is a silently wrong value, as the empty list is today. Early signal: that test goes red at step 3. Mitigation: the departure is presented to Thomas (`### Documents departed from`) with option B under `### Choices for Thomas`; changing that test needs a `ze-test-judge` verdict and its `Weakening-approved:` line, and the judge refuses a change that lowers what it proves, so option A is not implemented before Thomas chose it.

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `TreeFromPluginMap` given a two-entry `peer` map without `@peer` | → | `TreeFromPluginMap` sorted `listOrder` fallback | `TestTreeFromPluginMapOrdersUnorderedMultiEntryList` (`internal/component/config/plugin_map_test.go`) |
| Daemon with two configured BGP peers whose running peer list lost `@peer`, then a peer operation over the running tree | → | `reactor/operation.go` `TreeFromPluginMap(a.GetConfigTree())` | `test/plugin/bgp-running-peer-list-without-order.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Calling `TreeFromPluginMap` on a plugin map with two or more active keyed-list entries and absent `@<key>` order metadata (`zero-value-as-valid-answer`, 2026-10-30) | `TreeFromPluginMap` populates `listOrder[key]` in deterministic ascending key order so `GetListOrdered(key)` returns every active entry in sorted order and excludes inactive metadata entries and written-key records | Inactive member metadata keys remain outside active `listOrder` and are restored through `restoreRunningMembers`, preserving inactive-config semantics |
| AC-2 | Calling `TreeFromPluginMap` on a plugin map carrying explicit `@<key>` order metadata (`zero-value-as-valid-answer`, 2026-10-30) | `TreeFromPluginMap` preserves the exact declared entry sequence from `@<key>` in `GetListOrdered(key)` and returns a non-nil error for malformed `@<key>` entries | Single-entry unordered keyed lists continue populating `listOrder[key]` with that one key, matching existing behavior |
| AC-3 | A running daemon with two configured BGP peers whose running peer list carries no `@peer`, then a peer operation that resolves its peer from the running tree | The operation finds the named configured peer and both peers stay listed by `show bgp peer` | None: a configured peer reported "is not running" because the list read empty is the defect |
| AC-4 | A config writes one leaf-list as N repeated statements, and then as 10 N (added 2026-12-22) | The work grows in step with N: counted in the test (members visited), not timed. The members, their order, the handling of a repeated member and the scalar mirror stay as they are when this is implemented (today `Tree.AppendSlice` skips a repeated member with no message) | None |

## 🧪 TDD Test Plan

### Unit Tests

| Test | File | AC |
|------|------|----|
| `TestTreeFromPluginMapOrdersUnorderedMultiEntryList` | `internal/component/config/plugin_map_test.go` | AC-1, AC-2 |

### Functional Tests

| Test | AC |
|------|----|
| `test/plugin/bgp-running-peer-list-without-order.ci` | AC-3 |

## Subsystems changed
- `internal/component/config`: `TreeFromPluginMap` fills the list order of an unordered keyed list from its sorted active entry names, and its doc comment stops promising that an absent order is never invented. The function sits in the package root, so no narrower directory holds the change; the planned tests (the unit test beside it and the `.ci` under `test/plugin`) are named in the TDD plan.

### Integration Checklist
- [ ] `TreeFromPluginMap` returns deterministic sorted entries for unordered multi-entry keyed lists
- [ ] Existing `@<key>` ordering and inactive-member restoration tests remain green

### Documentation Update Checklist (BLOCKING)
- [ ] `docs/architecture/config/transaction-protocol.md`, "4. Stream Events": the sentence "An absent order stays absent" is rewritten to state the sorted fill for a multi-entry list with no order (option A), in the same change as the code; under option B the sentence stays.

## Design presentation

### What changes
- Extends `TreeFromPluginMap` (package `internal/component/config`) so any unordered keyed list (`allMaps && !ordered && entries >= 1`) collects its active entry names, sorts them with `slices.Sort`, and writes `item.target.listOrder[key]`. Its doc comment, which promises that an absent order is never invented for a multi-entry list, is rewritten to match.

### Before and after
- **Before:** `TreeFromPluginMap` populated `listOrder[key]` only when `@<key>` was present or `entries == 1`; a two-entry unordered map returned a tree whose `GetListOrdered("peer")` yielded zero peers with nil error, so a peer operation over the running tree could answer that a configured peer "is not running".
- **After:** An unordered multi-entry keyed list yields all active entries in deterministic sorted order; explicit `@<key>` metadata continues to preserve operator-declared order.

### Alternatives set aside
- **Refusing an unordered multi-entry keyed list with an error:** Rejected because hand-constructed Go maps in tests and external config JSON payloads without `@<key>` metadata (where order is not semantically significant, such as `peer` maps keyed by IP) would fail unnecessarily; sorting deterministically preserves both safety and compatibility while eliminating silent zero-entry loads.
- **Making `writePeerList` always write a full `@peer`:** Set aside because it repairs one producer and leaves every other caller of `TreeFromPluginMap` reading a missing order as an empty list.

### Documents departed from
- `docs/architecture/config/transaction-protocol.md`, "4. Stream Events": "An absent order stays absent, and malformed order is refused rather than substituted with Go map iteration order." The same contract is the doc comment of `TreeFromPluginMap` and the assertion of `TestTreeFromPluginMapDoesNotInventOrder`.
  - **Before:** a delivered `rule` list holding `first` and `last` with no `@rule` rebuilds with no order; lowered again it carries no `@rule`, and `configorder.Entries` refuses it, naming the list. A delivered `peer` list holding `10.0.0.1` and `10.0.0.2` with no `@peer` rebuilds the same way, and `GetListOrdered("peer")` answers no peer.
  - **After:** both lists rebuild with their keys sorted: `rule` reads `first`, `last` and lowers again with `@rule` set to that order, so `configorder.Entries` accepts it; `peer` reads `10.0.0.1`, `10.0.0.2`. Go map iteration order is still never used, and a malformed `@<key>` is still refused.

### Choices for Thomas
- **How the empty peer list is fixed.** The converter holds no schema, so it cannot tell a list whose order is significant from one whose order is not (R-2).
  - **Option A (the current design):** sort the keys of any multi-entry list that arrives with no order. A delivered `peer` map with two peers and no `@peer` reads both, sorted. A first-match `rule` map with no `@rule` also loads, in key order, where today it is refused; `TestTreeFromPluginMapDoesNotInventOrder` and the page sentence above change with it.
  - **Option B:** keep the converter's contract and repair the producer. In `internal/component/bgp/reactor`, `peerEntryOrder` answers the order of every peer the running map holds (reading the `[]any` form `configorder.Entries` accepts as well as `[]string`), so `writePeerList` always writes a full `@peer` for two or more peers and the daemon route of AC-3 is closed at its source; `TreeFromPluginMap` keeps refusing to invent an order, and AC-1 becomes a test that every in-tree producer of a delivered map writes `@<key>` for a list of two or more entries. The spec gains the `internal/component/bgp/reactor` subsystem and its door.
  - **Recommendation:** B. It fixes the route that loses the peers without turning a malformed first-match policy into a silently ordered one; A trades one silently wrong answer (no entries) for another (an order nobody wrote) on every list whose order matters.

## Implementation Steps
1. Add `TestTreeFromPluginMapOrdersUnorderedMultiEntryList` in `internal/component/config/plugin_map_test.go` (covering two active entries without `@peer`, inactive metadata and written-key record exclusion, and explicit `@peer` order preservation) and confirm red at HEAD.
2. Write `test/plugin/bgp-running-peer-list-without-order.ci` and confirm red at HEAD (A-2).
3. Replace the `if entries == 1` branch in `TreeFromPluginMap` with sorted collection for any `entries >= 1` when `!ordered`, rewrite its doc comment, and change `TestTreeFromPluginMapDoesNotInventOrder` only under a `ze-test-judge` approval (R-2).
4. Verify `go test -race ./internal/component/config/...` and the functional test pass, and mark the owned journal row `fixed:` in `plan/journal/zero-value-as-valid-answer.md`.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `zero-value-as-valid-answer` | 2026-10-30 | `TreeFromPluginMap` unordered multi-entry list loads zero peers |
| `membership-answered-by-a-scan-per-item` | 2026-12-22 | AC-4: `Tree.AppendSlice` builds the member set again for each statement |

## Work Not Done

Sibling runtime defects routed from `plan/release/fixes/spec-daemon-runtime-one-off-defects.md` live in Child 1 and Children 3 through 6.

## Review Gate

- [ ] Code review clean (`/ze-review`)
- [ ] Spec compliance verified (`/ze-review-spec`)
- [ ] Owned journal row marked `fixed:` in `plan/journal/zero-value-as-valid-answer.md`

## Checklist

### TDD
- [ ] Tests written
- [ ] Tests FAIL (red recorded)
- [ ] Tests PASS
- [ ] Scoped runs: `./le job run label config-plugin-map command go test -race ./internal/component/config/...`, `./le test functional plugin` on the new `.ci`

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-07 |
| Checked at | `ab1b1789a4` |
| Verdict | CURRENT |
| Evidence | `internal/component/config/plugin_map.go` `TreeFromPluginMap` still writes `listOrder[key]` for an unordered list only under `if entries == 1` (L120-131) |
| Evidence | Commits since the baseline (`86693d26c3`, `7753acee57`, `502ca26aac`) added written-key restoration and printer short forms; none fills `listOrder` for an unordered multi-entry list |
| Evidence | `plan/release/fixes/spec-editor-refusal-names-the-active-entry.md` also reads `TreeFromPluginMap`, for the written key of a deactivated entry, not for list order; no overlap of defect |

The defect is still present at the producer. The code moved under the spec in one place: the entry count now also skips written-key records, so the design names that second filter for the sorted collection. The spec gains a functional test through the BGP reactor path that reaches the converter, because the unit test alone does not prove the daemon route. The goal, the approach and the first two acceptance criteria are unchanged.
