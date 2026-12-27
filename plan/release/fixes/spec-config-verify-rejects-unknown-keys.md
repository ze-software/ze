# Spec: config-verify-rejects-unknown-keys

| Field | Value |
|-------|-------|
| Status | in-progress |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | Accepted strict config-fidelity scope must reject unknown keys without rejecting legitimate module contributions. |
| Scope | config |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-27 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

A key the applicable schema does not declare must be refused where it is
written, with the closest valid key, and never accepted or dropped in silence
(`ai/rules/config.md`). This spec owns that obligation, inherited from child 7
of `plan/post-release/engineering/spec-improve-0-umbrella.md`.

The skeleton of 2026-09-19 named `validateContainerEntry` as the place an
unknown key gets through. Reading the producers on 2026-12-07 shows a different
picture.

1. That function is dead. Only `Validator.ValidateContainer` calls it, only
   the block reader in `internal/component/config/reader.go` calls that, and
   `newReader` has no caller outside its own tests. No operator input reaches
   it.
2. The live guard is the parser. The file parser refuses an unknown key at the
   root, in a container, in a list entry and at an editor context, and the set
   and set-meta parsers refuse it too, each with the closest key. `ze config
   validate`, the daemon load and the editor all parse through them.
3. Two arms of the file parser still let an unknown key through. Both serve
   node kinds a module selects with `ze:syntax`, which today only the ExaBGP
   migration schema uses, and which a third-party plugin's module may use.
   - A named block of a flex node (`vpls site5 { ... }`): `parseFlexValue`
     adds a line to the parser's warnings, skips the statement and goes on.
     `ParseExaBGPConfig` and the daemon load never read the warnings, so the
     field is dropped with no message. The migration's consumption ledger
     cannot refuse it, because the field never reaches the tree it walks.
   - The one-line form of an inline-list entry (`route 10.0.0.0/24 next-hop
     192.0.2.1 bogus 5;`): `parseInlineList` stores any attribute name without
     asking the schema.
4. At HEAD, the nameless flex block (`parseFlex`) and the block arm of `parseInlineList` already call `KeywordHint(p.path, fieldName, node)`. The two newly-refusing arms (`parseFlexValue` named block and `parseInlineList` one-line arm) must carry the same `KeywordHint` so every unknown-field refusal of the file parser names the closest valid key (or lists valid keys).

The fix closes the two arms, gives every unknown-field refusal of the file
parser the closest key, deletes the dead reader (`ai/rules/no-layering.md`:
it is a second route from config text to validated data, and the live route
is the one above), and corrects the two comments that name the dead code as
the guard.

The validation walk keeps skipping a key the module it is walking does not
declare. `ValidateTreeAllModules` walks each contributing module alone, so a
key another module contributes to the same section is legitimate there. The
containers marked `ze:allow-unknown-fields` keep accepting any key.

One more defect of the same family is carried here because it is small and
sits on the same path: `ParseExaBGPConfig` discards the parser's warnings, so
the warning that a freeform block holds a nested block whose data may be lost
never reaches the operator who runs `ze exabgp migrate`.

**ExaBGP neighbor options the migration schema does not declare (added
2026-12-18, designed 2026-12-27).** The schema of `ze exabgp migrate`
(`internal/exabgp/migration/yang/exabgp.yang`) must hold every neighbor option
ExaBGP 4.2, 5.0 and 6.0 accept, because a name it lacks is refused as unknown
although ExaBGP runs the file. Upstream grammar, GTSM TTL, and value parsers in ExaBGP 4.2.25
(`ee02a9e87d3e0a10d33231bf9b67bc4c3a0e496b`, `ParseNeighbor.known`), 5.0.15
(`b70054ffdf210e3a6001e1dd282d08309d4552dd`, `ParseNeighbor.known`,
`Outgoing._setup`, `sending_ttl`), and 6.0
(`f9bfb853b924e97deba646b0bd50693ab07c4f3e`, `LEAVES`, `SECTIONS`, `ROLE`,
`CONFEDERATION`, `TCP_AO`, `PORT`, `TTL`, `RATE_LIMIT`, `IP_RANGE`,
`sending_ttl`) are recorded in the 2026-12-27 `## Facts` row of
`docs/architecture/exabgp-bridge.md`.
Each missing option is declared in `exabgp.yang` and handled as follows:

| ExaBGP option | Releases | Grammar / values | Migration mapping or named refusal |
|---|---|---|---|
| `connect` | all | port `1..65535` | Writes `connection { remote { port <n>; } }`; refuses values outside `1..65535` by name. |
| `listen` | all | port `1..65535` | Writes `connection { local { port <n>; } }`; refuses values outside `1..65535` by name. Emits a warning when `md5-ip` and `local-address` differ because ExaBGP binds `listen` on `md5-ip` and accepts on `local-address`, whereas a Ze peer has one local address. |
| `outgoing-ttl` | all | `0..255`, `false`, `disable`, `disabled` | Writes `connection { ttl { set <n>; } }`. `false`, `disable`, and `disabled` are accepted no-ops; any other value is refused by name. |
| `incoming-ttl` | all | `0..255`, `false`, `disable`, `disabled` | For `1..255`, writes `connection { ttl { min <n>; } }`, and also writes `connection { ttl { set 255; } }` when no `outgoing-ttl` is set (matching ExaBGP 5.0/6.0 GTSM). `0`, `false`, `disable`, and `disabled` are accepted no-ops; any other value is refused by name. |
| `md5-base64` | all | bool or `auto` | `false`, `disable`, `disabled`, `no`, `0` are accepted no-ops. `auto` is refused by name (matching ExaBGP 6.0 `MD5_BASE64_AUTO_REMOVED`), instructing the operator to write `md5-base64 true;` or `md5-base64 false;`. `true` (and its true boolean spellings or bare flag) base64-decodes `md5-password`, refusing invalid base64, decoded length > 80 bytes (RFC 2385 `MAX_MD5_PASSWORD_LENGTH`), or non-printable-UTF-8 bytes by name, and otherwise writes the decoded password into `connection { md5 { password ...; } }`. |
| `peer-address` | all | `<ip>[/<mask>]` | Overrides the `neighbor` block header address as the effective remote peer address for `connection { remote { ip <ip>; } }`, `writeOutRouterIDNextHop`, and `endpoints.record`. |
| `role` | 6.0 | block: `local` (`provider`, `rs`, `rs-client`, `customer`, `peer`), `strict` (`enable`, `disable`), `add-meta` (`enable`, `disable`), `otc` | Writes `role { import <role>; strict <true\|false>; }` (`local` required when `role` block is present). `add-meta disable` is an accepted no-op; `add-meta enable` is refused by name (Ze does not attach role metadata to ExaBGP API events). `otc` is refused by name citing RFC 9234 Section 5 (`ROLE_OTC_REMOVED`). |
| `rate-limit` | all | `0`, `disable`, `disabled`, or integer `> 0` | `0`, `disable`, and `disabled` are accepted no-ops. Any value `> 0` is refused by name because Ze has no per-peer UPDATE send rate limit (instruct operator to remove `rate-limit` or set it to `0`/`disable`). |
| `adj-rib-in` | all | bool | `false`, `disable`, `disabled`, `no`, `0` are accepted no-ops. `true` (and bare flag) is refused by name because migrated peers emit `rib { to disable; }` to keep ExaBGP's non-forwarding behavior; instruct the operator to remove `adj-rib-in` and configure `bgp-rib` / `rib { to enable; }` after migration if incoming RIB retention is wanted. |
| `adj-rib-out` | all | bool | `false`, `disable`, `disabled`, `no`, `0` are accepted no-ops. `true` (and bare flag) is accepted and makes `needsRIBPlugin` load `bgp-rib` so `flush`/`clear`/`show adj-rib out` and reconnect/route-refresh replay retain sent routes. |
| `source-interface` | 5.0, 6.0 | interface name string | Refused by name: Ze has no per-peer `SO_BINDTODEVICE`; instruct the operator to remove `source-interface` and bind via `local-address` (or a link-local address with zone). |
| `confederation` | 6.0 | block: `identifier <asn>`, `members <asn\|[ <asn> ... ]>` | Refused by name: Ze does not support RFC 5065 BGP confederations; instruct the operator to remove `confederation`. |
| `flow-validation` | 6.0 | `disable`, `enable`, `relaxed` | `disable` is an accepted no-op. `enable` and `relaxed` are refused by name: migrated peers run with `rib { to disable; }` and Ze has no per-peer FlowSpec validation mode there (Ze validates FlowSpec in `bgp-rib`/`bgp-adj-rib-in` when RIB is enabled). |
| `route-target-filter` | 6.0 | bool | `false`, `disable`, `disabled`, `no`, `0` are accepted no-ops. `true` (and bare flag) is refused by name: Ze has no per-peer RTC outbound filter toggle. |
| `tcp-ao` | 6.0 | block: `keyid`, `algorithm`, `password`, `base64` | Refused by name: Ze does not support TCP-AO until `plan/post-release/features/spec-tcp-ao-rfc5925.md`; instruct the operator to switch to `md5-password` or remove `tcp-ao`. |

Three smaller differences of the same kind:

- `ttl-security` is removed from `internal/exabgp/migration/yang/exabgp.yang`
  and `internal/exabgp/migration/migrate.go` (`copySimpleFields`), because none
  of ExaBGP 4.2, 5.0, or 6.0 declares a `ttl-security` neighbor option (they
  spell it `outgoing-ttl` and `incoming-ttl`).
- Boolean flexibility: ExaBGP neighbor boolean fields (`passive`,
  `group-updates`, `auto-flush`, `manual-eor`, `shutdown`, `enforce-first-as`,
  `adj-rib-in`, `adj-rib-out`, `route-target-filter`, `md5-base64`) are
  declared as `container <name> { ze:syntax "flex"; }` in `exabgp.yang` so a
  bare flag (`passive;`) and any word value parse into the tree, and are parsed
  by one shared `parseExaBGPBool` helper accepting `true`, `enable`, `enabled`,
  `yes`, `1`, and the bare flag as true, and `false`, `disable`, `disabled`,
  `no`, `0` as false (case-insensitive), refusing any other word by name
  (`md5-base64` adds the named `auto` refusal before falling through to
  `parseExaBGPBool`).
- Missing `local-address`: when neither `local-address` nor a valid `md5-ip`
  sets `connection > local > ip`, the migration writes
  `connection { local { ip auto; } }` so `ze config validate` accepts the
  migrated peer without failing on missing local IP.

**`next-hop self` from an API script on an IPv6 neighbor (added 2026-12-18,
designed 2026-12-27).**
An ExaBGP script that announces an IPv4 route with `next-hop self` to a
neighbor on an IPv6 session is answered an error today, and the route is not
sent. ExaBGP sends the neighbor's `router-id` as the next hop.

| Where | Function | What it does for an IPv4 route |
|-------|----------|--------------------------------|
| ExaBGP 4.2.25 and 5.0.15 | `Neighbor.ip_self`, `bgp/neighbor.py` | Answers `local-address` when it is IPv4, and the `router-id` otherwise |
| ExaBGP 6.0 (its `main` branch) | `Session.ip_self`, `bgp/neighbor/session.py` | Answers `local-address` when it is written and IPv4, and the `router-id` when the peer address is IPv6 and a `router-id` is set |
| Ze, the bridge | `familyNextHop`, `internal/exabgp/bridge/bridge_attribute.go` | Passes the word `self` on |
| Ze, the engine | `Peer.resolveNextHopIntent`, `internal/component/bgp/reactor/peer.go` | Resolves `self` to the address of the session. An IPv6 one is refused, or sent as an IPv6 next hop when the peer negotiated Extended Next Hop |
| Ze, the migration | `writeOutRouterIDNextHop`, `internal/exabgp/migration/migrate_next_hop_self.go` | Writes the `router-id` into each configured route, so only the API half is missing |

Design for AC-12 (stays entirely in the bridge and its `bridgerun` wrapper so
Ze's own CLI/API `send bgp ... nhop self` keeps its meaning):

1. **Per-peer router-ID and wildcard-peer metadata on `bridge.Translator`:**
   `bridge.Translator` gains `PeerRouterIDs map[netip.Addr]netip.Addr` (mapping
   each peer's remote IP to its local IPv4 BGP `router-id`) and
   `WildcardPeers []string` (optional list of peer remote IP strings used when
   `Translator.Peers` is unscoped `*` so an unscoped IPv4 `next-hop self` line
   can still partition between IPv4 and IPv6 peers).
2. **Per-command selector on `bridge.Command`:** `bridge.Command` gains
   `Selector string`. When non-empty, it overrides `Translation.Selector` for
   batch netting (`Net`, `netRun`), per-peer flushing (`BatchSelectors`),
   watchdog hand-off (`setText`), and flush failure attribution
   (`failSelectorLines`), read everywhere through one shared
   `dispatchSelector(line, cmd)` helper in `bridge_batch.go` / `bridge_lines.go`.
3. **Partitioning IPv4 `next-hop self` announces in `bridge_command.go`:**
   When an announce command is for an IPv4 family (`ipv4/*`) and carries
   `nhop self`, the translator resolves the target peer list from the line's
   explicit selector, `t.Peers`, or (when the selector is `*`) `t.WildcardPeers`.
   If any target is an IPv6 address that has a valid IPv4 `router-id` in
   `t.PeerRouterIDs`, the translator partitions targets while preserving order:
   - IPv4 targets (and any target without a router-ID override) keep `nhop self`
     under their joined selector.
   - IPv6 targets sharing router-ID `R` get `nhop <R>` under their joined
     selector. Because `R` is IPv4, `ipv4/unicast` stays on the traditional
     `nlri add` path (never `mp ipv4/unicast`), so Ze encodes traditional IPv4
     `NEXT_HOP = R` whether or not Extended Next Hop (RFC 8950) was negotiated.
   - Each partition emits its `Command` entries into the single `Translation.Commands`
     slice with `Command.Selector` set to that partition's selector.
   - `BatchSelectors` collects `dispatchSelector(line, cmd)` for every route
     command so `ScriptLines.dispatch` flushes every partition's selector before
     `AnswerBatch` emits exactly ONE answer (`done` or `error`) for the script
     line.
   - IPv6 routes carrying `next-hop self` are NOT rewritten, so an IPv6 route
     with `next-hop self` on an IPv4 peer still reaches Ze with `nhop self` and
     returns an error, matching ExaBGP.
4. **Lazy router-ID lookup and invalidation in `internal/plugins/exabgp/bridgerun/`:**
   Before translating a batch that contains both `next-hop` and `self`
   (case-insensitive), `script.batch` checks whether any target IPv6 peer is
   missing from the script's cached `PeerRouterIDs`, or whether the script is
   unscoped (`len(Peers) == 0 && !NoPeers`) and `WildcardPeers` is unpopulated.
   When a lookup is needed, it dispatches `show bgp peer | session-facts` once
   through `Dispatcher`, decodes the peer list with existing
   `bridge.ParseShowNeighborPeers`, populates `PeerRouterIDs` (for peers with a
   valid IPv4 `RouterID`) and `WildcardPeers` under `filterMu`, and snapshots
   the updated translator for the batch. Whenever a batch translates a
   `create neighbor` or `delete neighbor` command, `bridgerun` invalidates the
   cached `PeerRouterIDs` and `WildcardPeers` so subsequent `next-hop self`
   batches see the updated peer set.

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-07 |
| Checked at | 2f0d41480d |
| Verdict | REWORK |
| Evidence | `newReader` (`internal/component/config/reader.go`) has no caller outside the reader's own tests; a search of `internal`, `cmd` and `pkg` finds `ValidateContainer` called only from that file |
| Evidence | `parseContainer`, `parseListFieldBlock` and `parseBody` (`internal/component/config/parser.go`, `parser_list.go`) and `SetParser.unknownField` (`setparser.go`) refuse an unknown key with a hint |
| Evidence | `parseFlexValue` (`internal/component/config/parser_freeform.go`), named-block arm: an unknown field is appended to the warnings and skipped |
| Evidence | `parseInlineList` (same file), one-line arm: the attribute is stored whether or not the node declares it |
| Evidence | `ParseExaBGPConfig` (`internal/exabgp/migration/schema.go`) and `parseTreeWithYANG` (`internal/component/config/loader.go`) never read `Parser.Warnings` |

The goal holds: an unknown key must be refused. The design the skeleton
pointed at does not fit `main`, because the function it names runs for no
operator, and a refusal added to the per-module walk would refuse the keys of
every other module that contributes to a section. The guard already exists at
the parser, and the work that remains is the two parser arms that do not apply
it, the missing hint on two refusals, and the removal of the dead route. No
landed commit or other spec does this work.

## Required Reading

- [x] `ai/doors/config-yang.md` - the config and YANG boundaries
  → Constraint: config text changes through a parsed tree or `set` lines only, so the parsers are the one place a written name meets the schema.
  → Constraint: the schema is spread across components, and several modules may contribute to one top-level section.
- [x] `ai/rules/config.md`
  → Constraint: "An unknown key MUST fail at every level with the closest valid key suggested, and MUST NOT be ignored."
- [x] `docs/architecture/config/syntax.md`, "Unknown keys"
  → Decision: every unknown-key refusal names the closest key valid at that position, with the distance `suggest.Command` uses; a retired keyword gets its replacement, and a name close to no key gets no hint.
- [x] `docs/exabgp/exabgp-migration.md`, "Config Migration"
  → Constraint: a node `ze exabgp migrate` cannot translate is refused, never dropped in silence. The flex named-block arm breaks this today.
- [x] `ai/META-DECISIONS-SITUATIONAL.md`, "ExaBGP compatibility"
  → Constraint: ExaBGP compatibility lives only in the bridge and the migration. Refusing a field the migration schema does not hold is not Ze being stricter than ExaBGP about a config ExaBGP accepts: it is the migration saying it cannot translate what it read.
- [x] `ai/rules/no-layering.md`
  → Constraint: the dead reader is deleted, not wired beside the live load.

## Current Behavior

**Source files read:**
- [x] `internal/component/config/parser.go` - `parseBody` refuses an unknown keyword at the root and at a `ParseAt` context with `KeywordHint`; `parseContainer` refuses an unknown field with a relocated, retired, misplaced or closest-key hint, unless the container is `AllowUnknown` (then `parseUnknownField` stores `key value;`) or the parse is a first pass skipping outside its projection (`SkipUnknownRoots`). `Parser.Warnings` answers the warnings of the last parse.
- [x] `internal/component/config/parser_list.go` - `parseListFieldBlock` refuses an unknown field of a list entry with the same hints.
- [x] `internal/component/config/parser_freeform.go` - `parseFlex` (nameless block) and the block arm of `parseInlineList` already refuse an unknown field with `KeywordHint(p.path, fieldName, node)` at HEAD. `parseFlexValue` (named block) still warns and skips. The one-line arm of `parseInlineList` validates an attribute only when the node declares it and stores it either way. `parseFreeform` stores every statement by design and warns when it skips a nested block.
- [x] `internal/component/config/setparser.go` - `SetParser.unknownField` refuses with `unknownFieldHint`. In pre-migration mode (`SetPreMigration`) an unknown field is skipped and recorded.
- [x] `internal/component/config/loader.go` - `parseTreeWithYANG` parses the daemon's config with the file parser or `parseSetConfig`. `parseSetConfig` uses the pre-migration parse only after the strict parse refused, to name every unknown field in one refusal, and never returns its tree.
- [x] `internal/component/config/retired.go` - `UnknownKeywordHint` answers a retired keyword's replacement, else the closest name, else nothing.
- [x] `internal/component/config/compiled_out_root.go` - `KeywordHint` adds the build tag of a compiled-out plugin's root before falling back to `UnknownKeywordHint`.
- [x] `internal/component/config/cli/cmd_validate.go` - `ze config validate` parses with `ParseDiagnostics` or `ParseSetDiagnostics` and prints parser warnings only when the parse had no error.
- [x] `internal/component/config/yang/validator.go` - `walkTree` skips a data key the walked module does not declare, with a comment that says the config reader handles it. `ValidateTreeAllModules` walks each module that declares the section. `ValidateContainer`, `validateContainerEntry` and `applyContainerCustomValidators` are reached only from the dead reader.
- [ ] `internal/component/config/validate_sections.go` - `ValidateCustomSections` is the live walk; it calls `ValidateTreeAllModules`.
- [ ] `internal/component/config/reader.go` - a block reader with its own tokenizer and set-parser front ends, a handler map and a block diff. `newReader` has no production caller.
- [ ] `internal/component/hub/yang/ze-hub-conf.yang` and `internal/component/config/system/yang/ze-system-conf.yang` - `environment { log }` moved to `system { log }` with typed `list subsystem` entries; `ContainerNode.AllowUnknown` (`ze:allow-unknown-fields`) remains a supported parser mechanism tested directly on an `AllowUnknown` container schema.
- [ ] `internal/component/cli/editor_draft.go` - `parseConfigLenient` opens a draft the strict parse refused, with unknown fields skipped, so the editor can show a tree.
- [ ] `internal/exabgp/migration/schema.go` - `ParseExaBGPConfig` parses with the migration schema and answers the tree and the error; the warnings are not read.
- [ ] `internal/exabgp/migration/yang/exabgp.yang` - the only module that uses `ze:syntax` flex, inline-list and freeform. A search of every other `.yang` file in the tree finds only `ze:syntax "bracket"`.
- [ ] `internal/exabgp/migration/migrate_ledger.go` - `consumptionLedger.check` refuses the first node of the parsed tree no translator consumed.
- [ ] `internal/plugins/exabgp/migration_bytes.go` - `migrationConfigBytes` prints the converter's warnings as diagnostic lines, for the local command and the daemon route.
- [ ] `internal/exabgp/migration/migrate.go`, `migrate_md5_ip.go`, `migrate_next_hop_self.go` - `migrateNeighbors` sets `connection > remote > ip` from the block header key, `copySimpleFields` translates `ttl-security` and uses `exabgpBoolean`, `applyMD5IP` resolves `md5-ip` against `local-address`, and `writeOutRouterIDNextHop` rewrites static IPv4 `next-hop self` routes on IPv6 neighbors.
- [ ] `internal/exabgp/bridge/bridge_command.go`, `bridge_batch.go`, `bridge_lines.go`, `bridge_selector.go`, `bridge_attribute.go`, `bridge_show_neighbor.go` - `Translator` holds `Peers`, `NoPeers`, and `APIEndpoints`; `Command` carries no per-command selector (every site reads `Translation.Selector`); `ParseShowNeighborPeers` already decodes `show bgp peer | session-facts` including each peer's `Address` and `RouterID`.
- [ ] `internal/plugins/exabgp/bridgerun/fleet.go`, `script.go` - `script.batch` snapshots `s.translator` and dispatches through `bridge.ScriptLines.Batch`; `script.showNeighbor` already queries `session-facts` via `Dispatcher` and `bridge.ParseShowNeighborPeers`.
- [ ] `internal/le/config/claims/configclaims.go` - the package comment says nothing rejects an unclaimed path "because validateContainerEntry validates only the keys it already knows".

**Behavior to preserve:**
- Every refusal a parser gives today, with its text. A refusal that gains a hint keeps the words before it, so `TestFreeformUnknownFieldIsAnUnknownName` still holds.
- A container marked `ze:allow-unknown-fields` accepts any `key value;` statement.
- A freeform node accepts any statement: that is what the syntax declares.
- The per-module walk reports the findings it reports today and no new one.
- The first-pass parse (`SkipUnknownRoots`), the pre-migration parse and the editor's lenient open keep skipping: none of their trees is loaded, saved or validated as the operator's config.
- Every ExaBGP config the repository carries still migrates to the same Ze text.
- The parser's warnings stay for their two other producers.

**Behavior to change:**
- A named flex block refuses an unknown field.
- A one-line inline-list entry refuses an attribute the node does not declare.
- The flex and inline-list refusals name the closest key.
- `ze exabgp migrate` prints the parser's warnings.
- The dead reader and the validator entry point only it used are gone.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The file parser's unknown-field refusal | `internal/component/config/parser.go`, `parseContainer` and `parseBody`; `parser_list.go`, `parseListFieldBlock` | Refuses a name the schema node does not hold, with the line and a hint | Extends: the named flex block and the one-line inline-list entry apply the same refusal instead of a warning or a blind store |
| The closest-key hint | `internal/component/config/retired.go`, `UnknownKeywordHint`; `compiled_out_root.go`, `KeywordHint` | Answers a retired keyword's replacement or the closest valid key | Extends: the flex and inline-list refusals carry it, so no arm writes a refusal without it |
| The set parser's refusal | `internal/component/config/setparser.go`, `SetParser.unknownField` | Refuses an unknown field of a set or set-meta line with a hint | Does not change: it already holds the rule |
| Arbitrary keys by declaration | `internal/component/config/parser.go`, `parseUnknownField`, read from `ContainerNode.AllowUnknown` | Stores `key value;` under a container marked `ze:allow-unknown-fields` | Does not change: the declared exception stays, and gains a test of both sides |
| The per-module section walk | `internal/component/config/yang/validator.go`, `ValidateTreeAllModules` and `walkTree` | Judges the values of the keys one module declares and skips the rest | Does not apply a refusal: a skipped key may belong to another module of the same section. Its comment is corrected to name the parser as the guard |
| The migration's consumption ledger | `internal/exabgp/migration/migrate_ledger.go`, `consumptionLedger.check` | Refuses a parsed node no translator consumed | Does not change: it judges what reached the tree. The parser fix is what stops a field from being dropped before the ledger can see it |
| Parser warnings | `internal/component/config/parser.go`, `Parser.Warnings` | Carries the nested-block warning of a freeform node and the ignored `inactive:` prefix | Extends: `ze exabgp migrate` prints them. The flex arm stops using them for a refusal |
| The block reader | `internal/component/config/reader.go`, `newReader`; `internal/component/config/yang/validator.go`, `Validator.ValidateContainer` | A second route from config text to validated blocks, reached by no caller | Replaces by deletion: the live route is the parser and `ValidateCustomSections`. Wiring it would put two loaders side by side |
| The lenient parses | `internal/component/config/setparser.go`, `SetPreMigration`; `parser.go`, `SkipUnknownRoots` | Skip an unknown field to name them all, to read a projection, or to show a draft | Does not change: their trees are never the operator's config |
| The claim gate | `internal/le/config/claims/configclaims.go` | Fails when a writable config subtree is delivered to nobody | Does not change: only its comment, which names the deleted function, is corrected |
| The bridge's next hop of the other address family | `internal/exabgp/bridge/bridge_attribute.go`, `familyNextHop`; `bridge_command.go`, `Translator` and `Command`; `bridge_batch.go`, `Net` and `BatchSelectors`; `bridge_lines.go`, `ScriptLines.dispatch` | Maps an IPv4 next hop of an IPv6 route into IPv6, passes `self` on unchanged, and uses one `Translation.Selector` for all commands of a line | Extends: `Translator` gains `PeerRouterIDs` and `WildcardPeers`; `Command` gains `Selector` read via shared `dispatchSelector(line, cmd)`; IPv4 `nhop self` announces partition IPv6 peers with an IPv4 `router-id` into `nhop <router-id>` commands while flushing every partition and answering the script line once (AC-12) |
| Peer session-facts query | `internal/exabgp/bridge/bridge_show_neighbor.go`, `ParseShowNeighborPeers`; `internal/plugins/exabgp/bridgerun/script.go`, `script.showNeighbor` | Queries `show bgp peer \| session-facts` via `Dispatcher` and parses `Address` and `RouterID` per peer | Extends: `bridgerun` reuses the same `show bgp peer \| session-facts` query and `ParseShowNeighborPeers` lazily on batches containing `next-hop` + `self` to populate `PeerRouterIDs` and `WildcardPeers`, invalidating on `create neighbor` / `delete neighbor` (AC-12) |
| The migration's `router-id` next hop | `internal/exabgp/migration/migrate_next_hop_self.go`, `writeOutRouterIDNextHop` | Writes the `router-id` as the next hop of a configured IPv4 route with `next-hop self` on an IPv6 neighbor | Extends: uses effective remote peer address (including `peer-address` override under AC-11); the bridge gives API routes the same next hop (AC-12) |
| ExaBGP migration schema and boolean/option translation | `internal/exabgp/migration/yang/exabgp.yang`, `migrate.go` (`copySimpleFields`, `needsRIBPlugin`, `exabgpBoolean`) | Declares a subset of ExaBGP neighbor options and `ttl-security`, rejects `enabled`/`disabled`/bare booleans, and leaves `connection local ip` unset when `local-address` is absent | Extends: declares all ExaBGP 4.2/5.0/6.0 neighbor options, removes `ttl-security`, parses flex booleans via shared `parseExaBGPBool`, defaults absent `local-address` to `auto`, and translates or refuses each option by name (AC-11) |

## Design documents

Four rows say something about this change: the door's rule on messages, the door's rule on how config text changes, the page that states the unknown-key rule, and the page that says the migration never drops a node in silence. The decision rows of the derived pages decide subjects this change does not reach, and each of those rows says in a few words why the change stays clear of what the row forbids.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "**Every message a user sees names the problem, why, and the exact fix**" | agrees | Each new refusal names the line, the node, the unknown name and the closest key (AC-1 to AC-3). |
| `docs/architecture/config/syntax.md` | Unknown keys | the section this design relies on | "the closest key valid at that position" | agrees | The flex and inline-list refusals join the rule the section states for every other refusal; the section is extended to name them (AC-10). |
| `docs/exabgp/exabgp-migration.md` | Config Migration | the section this design relies on | "for is **refused** rather than dropped silently" | agrees | The named flex block is the one place a field is dropped before the ledger sees it; refusing it at the parse makes the sentence true (AC-1). |
| `docs/architecture/exabgp-bridge.md` | Facts | verified upstream ExaBGP 4.2.25, 5.0.15, and 6.0 neighbor option grammar and GTSM TTL (AC-11) | "ExaBGP 4.2.25 (`ParseNeighbor.known`, same as 5.0.15 minus `source-interface`), 5.0.15 (`ParseNeighbor.known`), and 6.0 (`LEAVES`, `SECTIONS`) declare neighbor options `connect` and `listen` (ports 1-65535), `outgoing-ttl` and `incoming-ttl` (0-255 or `false`, `disable`, `disabled`), `md5-base64` (boolean; 4.2 and 5.0 also accept `auto`, 5.0 enforces `MAX_MD5_PASSWORD_LENGTH = 80`, while 6.0 removes `auto` with `MD5_BASE64_AUTO_REMOVED`), `peer-address` (`<ip>[/<mask>]`), `rate-limit` (0 or `disable`, `disabled`, or positive integer), `adj-rib-in`, and `adj-rib-out`; 5.0.15 and 6.0 add `source-interface`, and 6.0 adds `flow-validation` (`disable`, `enable`, `relaxed`), `route-target-filter`, `role` (`local`, `strict` and `add-meta` taking `enable` or `disable`, and `otc` refused via `ROLE_OTC_REMOVED`), `confederation` (`identifier`, `members`), and `tcp-ao` (`keyid`, `algorithm`, `password`, `base64`). ExaBGP 5.0.15 and 6.0 send `GTSM_SENDING_TTL` (255) via `sending_ttl` when `incoming-ttl` is non-zero (1-255) and `outgoing-ttl` is unset, zero, or disabled. ExaBGP 6.0 neighbor booleans accept `BOOLEAN_TRUE` (`true`, `enable`, `enabled`, `yes`, `1`), `BOOLEAN_FALSE` (`false`, `disable`, `disabled`, `no`, `0`), and a bare flag as true (`boolean(True)`). None of 4.2.25, 5.0.15, or 6.0 declares a `ttl-security` neighbor option." | agrees | AC-11 declares every listed option in `exabgp.yang`, removes `ttl-security`, implements `parseExaBGPBool` matching `BOOLEAN_TRUE`/`BOOLEAN_FALSE` plus bare flags, writes `ttl set 255` with non-zero `incoming-ttl` when `outgoing-ttl` is unset/zero/disabled, refuses `md5-base64 auto` and `role otc`, and maps or refuses each option by name. |
| `standards/rfc/short/rfc7950.md` | Compliance Checklist | derived for `internal/component/config` | "[RFC7950-8.1-2] [MUST] The running configuration datastore MUST always be valid. (Section 8.1)" | agrees | Closing the two undeclared-key parser arms ensures every parsed tree holds only schema-declared nodes (outside `ze:allow-unknown-fields` and `freeform`), keeping config validation strict without weakening any existing validator check. |
| `standards/rfc/short/rfc9234.md` | Compliance Checklist | derived for `test/parse` | "[RFC9234-5-11] [MUST NOT] The operator MUST NOT have the ability to modify the procedures defined in this section. (S5)" | agrees | AC-11 refuses ExaBGP's `role { otc ...; }` option by name citing RFC 9234 Section 5 rather than exposing any override of OTC procedures. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "Repeated members of a leaf-list are values, not entries, and keep their own rule" | agrees | No list key and no entry rule is touched. An inline list whose entries differ in `path-information` keeps its entries; only an attribute name the node does not declare is refused. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "The short form at the edge of the tree is a screen display only" | agrees | No printer changes, and the parser accepts both forms as before. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "A list the printer groups into one multi-entry block" | agrees | Grouped lists and their one-line form are not touched; an inline list of the migration schema is not a grouped list of the printer. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "is not shown in the view under that context's path" | agrees | Where a hint is drawn is unchanged; the new refusals are parse errors with a line. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "`ze config edit -f` refuses a config name the folder's store holds as a stored config" | agrees | `ze config edit -f` stored-name refusal is not touched. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "`connection md5` of a BGP peer, a group and a dynamic group holds `password` alone." | agrees | AC-11 decodes `md5-base64` into `connection { md5 { password ...; } }` only and never writes `connection md5 ip`. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "A BGP configuration where the address of a single peer is inside the `range` of a dynamic group is refused" | agrees | Dynamic group range overlap validation is not touched. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "A duplicate watchdog route, or a watchdog route of an address family Ze does not know" | agrees | Startup watchdog route isolation is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "The configuration of one service never makes `ze start` exit or refuse to start" | agrees | What a start does with a file that does not parse is not changed. No module Ze ships uses a flex or inline-list node (A-3), so no shipped config gains a parse refusal. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | No leaf-list and no editor command is touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "is superseded for the start" | agrees | The data-plane mismatch verdict is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | Which services hold the boot is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "ze keeps only the management plane running" | agrees | Plugin boot failure handling is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | The data-plane gate is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "by one verdict that is the same at each" | agrees | The data-plane verdict is not touched. The unknown-key refusal is likewise one parser rule that validate, load and commit share. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "The VPP firewall verifier, not a YANG annotation" | agrees | No `ze:backend` annotation and no verifier is touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "Every data-plane selector names the plane it programs" | agrees | No selector value is touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No BGP session or filter configuration is touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "exposed in two authoring forms" | agrees | The policy statement and built-in chain references are not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "are BGP engine steps compiled into `policychain.Chain`" | agrees | The export chain's built-in steps are not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "use standard last-write-wins folding" | agrees | Next-hop folding is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Next-hop address support is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | The bridge writes the `router-id` as an explicit next hop (AC-12), which the trailing `next-hop:auto` leaves alone, as it does a migrated route's. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "is published through one queryable implied-filter seam" | agrees | Implied members are shown beside what the operator wrote and never pass through a parser as written keys. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "reaches the peers without the reactor lock `r.mu`" | agrees | The reactor is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "is reported for the affected peers" | agrees | Peer definition failures are not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Commit-time peer retry is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "flow through `locrib` and `sysrib` in the hybrid router model" | agrees | MPLS route installation is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | Plugin boot-mandatory registration is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above." | agrees | Plugin failure handling and config apply ordering are not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "The two reactor commands that write to a peer's session under the reactor lock `r.mu`" | agrees | Reactor lock handling is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Built-in authorization profiles are not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one prefix." | agrees | Prefix-list address-group resolution is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "Ze accepts by default a second BGP session whose neighbor presents a router-id that another neighbor of the same AS already uses" | agrees | Shared router-id session acceptance is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "Ze never starts with a policy route (`policy route`) left out because its configuration was refused" | agrees | Startup policy-route rescue behavior is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path" | agrees | Earlier-configuration startup rescue is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "use/store the hash of the yang we pre-compiled" | agrees | A YANG input changes only if the migration schema gains a node under R-1 or AC-11, and then through normal regeneration, so no stale compiled schema is used. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated YANG file is added to Git. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "follow shell key conventions" | agrees | No key binding is touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "The settings a client gives feature X (the BFD timers or the BFD profile a BGP peer uses) are X's configuration." | agrees | No client module defines another feature's settings; only the isolated `exabgp.yang` migration schema changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them together with BGP BFD" | agrees | BFD YANG augments are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "Standardize all BFD clients on the BGP form" | agrees | BFD client grammar is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | Session adoption offers are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "The adoption offer is by identity (account and origin)." | agrees | Session adoption identity rules are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "Adopting requires the `config set` permission" | agrees | Session adoption permissions are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | Session adoption scoping is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "The config editor's session verbs are verb first" | agrees | Editor session verbs are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "The allow and deny source lists of a service are checked by the service itself" | agrees | Service allow/deny source list checks are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | WireGuard source lists are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes." | agrees | Policy address-group references are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "Refuse the commit: a deny, drop or reject rule that names an empty address group is refused at commit" | agrees | Empty address-group commit checks are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | Address-list `none` semantics are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "A deny, drop or reject rule whose own address list is the literal `[ none ]` is accepted and blocks nobody" | agrees | Literal `[ none ]` blocking rules are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "is superseded where it refuses a blocking rule naming a group that holds `none`" | agrees | Blocking rules referencing a `none` group are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "Every named definition a config references by `@name` lives under `policy`" | agrees | Policy named-set definitions are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "An address group names each source of its members by the form of its entries" | agrees | Address-group member source leaves are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "A list may name a defined empty group alongside other members." | agrees | Mixed empty-group list rules are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | Policy group names are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "A nonempty group with no address of the table’s family is refused even beside usable literals or groups." | agrees | Table-family address-group checks are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "The longest matching prefix wins across service `allow-from` and `deny-from`." | agrees | Service ACL longest-prefix matching is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "Equal-length matches on both service lists deny access." | agrees | Service ACL tie-breaking is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "A management access change that would lock out the committing session requires a confirmed commit" | agrees | Management lockout confirmed-commit checks are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | Startup policy-root protection is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "Investigate chained set lookups and XFRM marks before setting any expansion limit" | agrees | IPsec bypass/discard expansion is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | Address-group source exclusivity is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "An address group `url` accepts HTTP and HTTPS without a scheme warning." | agrees | URL address-group scheme handling is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "Use the group-level `invert yes` modifier for the complement of membership." | agrees | Address-group inversion syntax is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | Address-group inversion validation is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit: refuse `invert yes` on `dynamic`" | agrees | Dynamic group inversion refusal is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "Correlated `(source, destination)` 2-tuples stay separate from unary `address-group`" | agrees | Address-pair-group rules are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "Add `external` as a 6th mutually exclusive firewall-augmented membership source" | agrees | External address-group sources are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "The two 2026-12-18 rows above are superseded where they add `policy address-pair-group`" | agrees | Removal of `address-pair-group` is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "When the same YANG structure or type is needed in two places, factor it into a reusable grouping or typedef" | agrees | `exabgp.yang` uses `grouping neighbor-fields` shared by `list neighbor` and `container template > list neighbor` rather than duplicating leaves. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "Use `tcp-mss` for the fixed MSS in firewall and policy routing rules" | agrees | Firewall and IGP YANG leaf names are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "Every service that contacts a configured server states the source address of its packets" | agrees | AC-11 writes explicit `connection { local { ip auto; } }` when `local-address` is omitted, never leaving an implicit unset source address. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "The source address of the row above is set on each server, not once for the service" | agrees | Per-server outbound source address rules are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "Ze has no built-in server. It contacts no outside service" | agrees | No built-in external server is added. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | IPsec peer source-address rules are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "Completion lists the well-known public DNS servers (Google, Cloudflare and others)" | agrees | DNS and whois completion lists are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "On a service that binds its own listeners (`service dns-resolver`, `environment mcp`, `l2tp auth radius`)" | agrees | Listener-bound outbound source-address selection is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "The 2026-12-12 `policy` root protection row above stands with the earlier-configuration start path" | agrees | Startup policy-root rescue path is not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "The pipe wins: a command path names the subject and stops" | agrees | No command or pipe is added or changed; `bridgerun` reuses existing `show bgp peer \| session-facts`. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "A pipe operation works on the answer of the command before it. It may narrow that answer" | agrees | No pipe operation is touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "reserve storage for its restart marker before it is needed" | agrees | The restart marker is not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "renders its scalar key-value block above" | agrees | No renderer is touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "while `RegisterChildBoundary` continues to confine" | agrees | `show bgp` pipe boundaries are not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "no `request interface` command" | agrees | No interface command is added. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Shell interface commands are not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "Each operational subject owns one rich, logically nested data tree." | agrees | Operational command data trees are not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "Generic row filtering and shaping follow a simpler Nushell-inspired set" | agrees | Generic pipe verbs are not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "Ze uses horizontal columns when they fit and switches to transposed layout" | agrees | Human table auto-fit rendering is not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | No operational command response shape is changed. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | `show bgp` peer-row fields are not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "Uniform route payload shape and pipe lookup: every BGP route row" | agrees | BGP route row payloads are not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "The plugin declares it where it registers its pipe filters." | agrees | Default pipe selectors are not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "When the one word typed after a command names a view that command registers" | agrees | One-word view rewrites are not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "A word left over after a command's declared grammar, and after the view-word or default-selector rewrite" | agrees | Dispatcher leftover-word refusal is not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "The type belongs to the command's key, so the same key name has a different type on another command" | agrees | Per-command limit key types are not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "the address-family registry lookup with no shorthand expansion" | agrees | BGP address-family limit validation is not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | No retired Ze command spelling is added; compatibility stays strictly in the ExaBGP bridge and migration. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | No view or child command is registered. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "A configured object whose name is the word of a child command" | agrees | Configured-object child-command collision warnings are not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | `show bgp rib` / `show rib` selector parsing is not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "it narrows the command's own data, in the daemon or the plugin, before the command answers." | agrees | Pipe stage ordering is not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "The BGP peers are their own subject, `show bgp peer`, singular as every command is" | agrees | `bridgerun` queries `show bgp peer \| session-facts` on the canonical singular subject. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "`show bgp peer` answers the peer rows themselves, a list, not the overview record" | agrees | `show bgp peer` row shape is not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "the speaker header (the router id, the local AS, the table version, the RIB entries, and the peers configured, established and down)" | agrees | `show bgp \| summary` and view placement are not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "Every peer row of `show bgp peer` and every compact row of" | agrees | BGP summary state cell and `routes-received` are not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "the row carries no `peer` field, neither beside `name` nor in its place" | agrees | `show bgp peer \| history` fields are not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected" | agrees | Operational JSON keys and CLI table headings are not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "On `show bgp peer`, the default key is `name`." | agrees | `show bgp peer` default key is not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "matching one remote IPv4 or IPv6 address. A peer must match every limit on the line." | agrees | `show bgp peer \| limit ip` filtering is not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "selects peers in remote AS 65001." | agrees | `show bgp peer \| limit asn` filtering is not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "On `show bgp peer`, `name` selects a configured name only." | agrees | `show bgp peer` `name` vs `ip` disambiguation is not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "A named commit holds announcements through its own action" | agrees | `send bgp` stays immediate; AC-12 keeps emitting ordinary `send bgp <sel> update text ...` commands. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for `internal/component/config` | "Every engine operation names the message it carries" | agrees | No engine operation is added. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for `internal/component/config` | "never drops events on queue overflow" | agrees | Event delivery is not touched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for `internal/component/config` | "is dropped when it fails, and ze starts without it" | agrees | Plugin boot is not touched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for `internal/component/config` | "mints one internal, non-wire boolean grant" | agrees | No grant is touched. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived for `internal/component/config` | "starts each declared external program in query mode" | agrees | Offline validation still joins a declared external plugin's schema first; a flex or inline-list node that schema declares is then parsed by the same rule offline and in the daemon. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived for `internal/component/config` | "Every Ze routing plugin (`bgp`, `bgp-rib`, `bgp-rpki`, `bgp-adj-rib-in`, `bgp-gr`, `bgp-role`, `bgp-rs`, `bgp-rr`, BGP filters and capability plugins, `ospf`, `isis`) runs as one VRF-aware process" | agrees | Single-process VRF-aware routing plugins and endpoint `network-instance` scoping are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "it keeps the line intact and places an inline `# implied: ...` comment" | agrees | The implied display is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "Everything on the bus is a participant named by its configuration path" | agrees | Bus participants are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "replaces the destinations its messages have by registration" | agrees | What a written `send > to` list means is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "limits who may address a participant" | agrees | The meaning of an absent or empty list is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "A send and a receive allow-list of message names" | agrees | The allow-lists are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "compile into one filter per participant" | agrees | Filter compilation is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "The bus does not arbitrate between participants" | agrees | No arbitration is added. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "One display shows every registered default beside what the operator wrote" | agrees | The display is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "Keep allowing plaintext gNMI on loopback" | agrees | Listener TLS rules are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | Management API authentication is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "is controlled on the bus only, never on a BGP peer" | agrees | No RIB distribution setting is added on BGP peers; `adj-rib-in true` is refused by name instead of changing migrated `rib { to disable; }`, and `adj-rib-out true` only loads `bgp-rib` via `bus { endpoint bgp-rib }`. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "An origin NLRI that carries an explicit `path-information` (Path Identifier 0 included) goes to a destination peer on the direct rail" | agrees | Direct-rail ADD-PATH routing is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "The dissemination role graph is compiled once per input generation" | agrees | Bus role-graph compilation is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "An API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | API config session delta commits are not touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "refuse to start Looking Glass unless auth-mode" | agrees | Looking-glass authentication is not touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "Login form + session cookie" | agrees | No login surface is touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "Gate the JSON API under the same per-user authentication" | agrees | No API route is touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "Enforce each authenticated user's RBAC profile" | agrees | Authorization is not touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "is sent to the login page and returned to the page it asked for after login" | agrees | No redirect is touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "are both named `secret` on every surface" | agrees | No leaf is renamed. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | Looking-glass transport is not touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | The API's transport rule is not touched. |
| `docs/architecture/storage-backends.md` | Design decisions | derived for `internal/component/config` | "uses the active saved filter records in an existing backup" | agrees | Restore is not touched. A restored config is parsed by the same parsers a load uses. |
| `docs/architecture/storage-backends.md` | Design decisions | derived for `internal/component/config` | "stage the selected configuration with its filter inputs" | agrees | Restore staging is not touched. |
| `docs/architecture/storage-backends.md` | Design decisions | derived for `internal/component/config` | "Keep the BGP graceful-restart marker beside the database" | agrees | The marker is not touched. |
| `docs/architecture/fleet-config.md` | Design decisions | derived for `internal/component/config` | "installs it on the running listener at that reload" | agrees | Managed listener reload is not touched. |
| `docs/architecture/fleet-config.md` | Design decisions | derived for `internal/component/config` | "while it is offline, through the post-release fleet web surface" | agrees | Fleet device editing is not touched. |
| `docs/architecture/testing/interop.md` | Design decisions | derived for `test/parse` | "checks only the kernel capabilities it actually requires" | agrees | No interop suite is touched; the new functional test needs no kernel feature. |
| `docs/architecture/testing/interop.md` | Design decisions | derived for `test/parse` | "End the historical 4.2 api-flow comparison" | agrees | No historical fixture is changed. A fixture that R-1 names gains a schema node, never an edit of the fixture. |
| `docs/architecture/testing/interop.md` | Design decisions | derived for `test/parse` | "Repair the scoped VPN helper startup race in spec #4" | agrees | That repair is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/config` | "The looking glass may serve plain HTTP" | agrees | Listener protocol choice is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/config` | "use the shared `listenerTLSMaterial` precedence" | agrees | Certificate selection is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/config` | "A certificate that cannot be presented never stops ze from starting" | agrees | Certificate handling at start is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/config` | "answers on every listener the operator configures, HTTP or HTTPS, and the people calling it choose which to use" | agrees | The API's transport is not touched. |
| `docs/architecture/route-selection.md` | Design decisions | derived for `internal/component/config` | "resolves next hops against directly connected networks" | agrees | Implied plugin loading is not touched. |
| `docs/architecture/fleet-alarms.md` | Design decisions | derived for `internal/component/config` | "After the configured offline grace period from declaration" | agrees | Fleet alarms are not touched. |
| `docs/architecture/config/system-update.md` | Design decisions | derived for `internal/component/config` | "A Ze release is named YY.WW.DR: the two-digit ISO 8601 week-numbering year" | agrees | Release naming is not touched. |
| `docs/architecture/config/system-update.md` | Design decisions | derived for `internal/component/config` | "R in YY.WW.DR is the build's number within its UTC day" | agrees | Build-number allocation is not touched. |
| `docs/architecture/appliance/self-update.md` | Design decisions | derived for `internal/component/config` | "The automatic update is for Linux only" | agrees | Self-update is not touched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived for `internal/exabgp/migration` | "answers a route refresh the way ExaBGP does" | agrees | Route refresh is not touched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived for `internal/exabgp/migration` | "Use the 5.0 format for API 4 neighbor inspection" | agrees | Neighbor inspection is not touched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived for `internal/exabgp/migration` | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | No config root and no runner is added; the endpoints the migration writes are unchanged. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived for `internal/exabgp/migration` | "The routes of a migrated ExaBGP script skip the RIB" | agrees | The `rib` lines the migration writes are unchanged: the text it produces for a config it accepts is the text it produces today. AC-12 changes the next hop the bridge writes for `self`, not the rail the route takes. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived for `internal/exabgp/migration` | "request `base64` (`plugin.FormatBase64`) UPDATE delivery" | agrees | The wrapper's transport is not touched. |
| `docs/architecture/update-building.md` | Design decisions | derived for `internal/exabgp/migration` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | The opt-in the migration writes is unchanged. |
| `docs/architecture/update-building.md` | Design decisions | derived for `internal/exabgp/migration` | "is a same-session write that carries the stored sent receipt and no replay marker" | agrees | Rebuild and replay are not touched. |
| `docs/architecture/le-tooling.md` | Design decisions | derived for `internal/le/config/claims` | "Publish development documentation under `release/master/` and reserve `release/YY.WW.XX/` for each release." | agrees | Website release documentation paths are not touched. |
| `docs/architecture/le-tooling.md` | Design decisions | derived for `internal/le/config/claims` | "Use the feature catalogue for discovery, a primary operator guide for instructions and the feature inventory for evidence." | agrees | Feature catalogue and guide linking are not touched. |
| `docs/architecture/le-tooling.md` | Design decisions | derived for `internal/le/config/claims` | "Validate rendered examples using the checkout's daemon and the CLI parser for laptop profiles." | agrees | Website example validation is not touched. |
| `docs/architecture/le-tooling.md` | Design decisions | derived for `internal/le/config/claims` | "For Codex CLI, use the in-process adapter and verified reads." | agrees | Codex CLI hook adapter is not touched. |
| `docs/architecture/le-tooling.md` | Design decisions | derived for `internal/le/config/claims` | "`le` and `ze` are separate programs, and `le` contains no tool that loads Ze." | agrees | Only the package comment in `internal/le/config/claims/configclaims.go` is updated; no Ze linking changes. |
| `docs/architecture/le-tooling.md` | Design decisions | derived for `internal/le/config/claims` | "`le` hands the building of an appliance image to `ze-host`." | agrees | Appliance image building is not touched. |
| `docs/architecture/config/environment.md` | Design decisions | derived for `internal/component/config` | "updated from the initial env-first order by the third 2026-12-24 row" | agrees | CLI/env/config precedence and automatic GNU flags are not touched. |
| `docs/architecture/config/environment.md` | Design decisions | derived for `internal/component/config` | "Configuration settings remain in their own configuration blocks rather than being placed under `environment { ... }`" | agrees | Environment path overrides and startup warnings are not touched. |
| `docs/architecture/config/environment.md` | Design decisions | derived for `internal/component/config` | "The precedence order in the first 2026-12-24 row above is superseded: precedence is strictly (1) command-line option" | agrees | Overlap warning and cross-layer info logging are not touched. |
| `docs/architecture/config/environment.md` | Design decisions | derived for `internal/component/config` | "An environment-only bootstrap variable (with its automatic matching command-line option under `CLI > env` precedence" | agrees | Default config file selector variable is not touched. |
| `docs/architecture/config/environment.md` | Design decisions | derived for `internal/component/config` | "Syslog accepts hostnames as well as addresses (resolving them through Ze's own DNS client once available" | agrees | Syslog hostname resolution and memory buffer are not touched. |
| `docs/architecture/config/environment.md` | Design decisions | derived for `internal/component/config` | "Logging configuration lives under `system { log { ... } }` (outside `environment { ... }`)" | agrees | System log block and subsystem names are not touched; AC-5 tests `ze:allow-unknown-fields` directly rather than assuming `environment { log }`. |
| `docs/architecture/config/environment.md` | Design decisions | derived for `internal/component/config` | "`system { log { syslog { ... } } }` supports multiple syslog hosts" | agrees | Multi-host syslog and dropped ExaBGP log compatibility are not touched. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived for `internal/component/config` | "Start interfaces first, then configured SSH independently of BGP, then routing protocols in routing priority order." | agrees | Boot ordering is not touched. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived for `internal/component/config` | "Start eligible routing protocols in ascending order of configured `rib distance`." | agrees | Routing protocol startup ordering is not touched. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived for `internal/component/config` | "Start configured SSH without waiting for VPP firewall programming." | agrees | SSH startup independence is not touched. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived for `internal/component/config` | "Stagger eligible routing protocol starts by one second, starting the first immediately." | agrees | Routing protocol stagger timing is not touched. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived for `internal/component/config` | "The three ordering decisions of 2026-12-13 govern configuration apply order on boot, recovery and live commits." | agrees | Configuration apply ordering is not touched. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived for `internal/component/config` | "Order BGP in the routing configuration apply sequence by `rib distance ebgp`" | agrees | BGP distance ordering is not touched. |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | derived for `internal/component/config` | "The IPsec engine (the `ike` plugin) runs inside the daemon only, for now" | agrees | The `ike` plugin placement is not touched. |
| `docs/architecture/cli/command-completion.md` | Design decisions | derived for `internal/component/config` | "Tab in the value position offers the values that type accepts, enumerated from the registry its check reads" | agrees | Tab completion of limit values is not touched. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived for `internal/component/config` | "The token-position rule for operational commands stays unchanged." | agrees | Operational command namespacing is not touched. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived for `internal/component/config` | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`." | agrees | BGP EPE and LS-export config paths are not touched. |
| `docs/architecture/resolve.md` | Design decisions | derived for `internal/component/config` | "Ze itself never reads or uses `resolv.conf` at runtime on any platform" | agrees | DNS resolver configuration is not touched. |
| `docs/architecture/resolve.md` | Design decisions | derived for `internal/component/config` | "Ze CLI commands obtain their DNS servers from the local Ze configuration rather than from the host's DNS" | agrees | CLI DNS configuration is not touched. |
| `docs/architecture/resolve.md` | Design decisions | derived for `internal/component/config` | "Local CLI DNS configuration lives in the standard `ze.conf`" | agrees | Standard `ze.conf` usage is not touched. |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | derived for `internal/component/config` | "`ze_exabgp` is a dependent gate of `ze_bgp`" | agrees | All ExaBGP bridge and migration edits remain inside `ze_exabgp`-gated packages under `internal/exabgp` and `internal/plugins/exabgp`. |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | derived for `internal/component/config` | "Every shipped optional feature is default-on and compile-out-able" | agrees | No feature gate is removed or made unconditional. |
| `docs/architecture/address-group-owner.md` | Design decisions | derived for `internal/component/config` | "Replace `firewall domain-group` with an address group" | agrees | Address-group ownership is not touched. |
| `docs/architecture/address-group-owner.md` | Design decisions | derived for `internal/component/config` | "Move the bounded change log for sourced address groups" | agrees | Address-group history persistence is not touched. |
| `docs/architecture/mcp/overview.md` | Design decisions | derived for `internal/component/config` | "MCP gives no access to a caller that did not log in." | agrees | MCP authentication is not touched. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived for `internal/component/config` | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support." | agrees | Route-flap dampening stays excluded. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived for `internal/component/config` | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | Interface change re-advertisement is not touched. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived for `internal/component/config` | "The unit of an interface or neighbor change re-advertisement is the candidate family toward the peer whose answer changed" | agrees | Candidate-family re-advertisement is not touched. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived for `internal/component/config` | "A peer's link scope is published by the watch fan-out, the configuration reload and the establishment" | agrees | Link-scope publication is not touched. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived for `internal/component/config` | "A commit that removes an address BGP uses is refused." | agrees | Local-address removal commit checks are not touched. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived for `internal/component/config` | "The loss of its local address does not stop an established session." | agrees | Dormant peer handling is not touched. |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | derived for `internal/component/config` | "The RIB code the reactor code are based on the same commit compile" | agrees | RIB/reactor family alignment is not touched. |
| `docs/architecture/aaa-tacacs.md` | Design decisions | derived for `internal/component/config` | "A RADIUS or TACACS+ server that stops answering is handled as Nokia SR OS handles it" | agrees | AAA server failover is not touched. |
| `docs/architecture/provisioning/image-server.md` | Design decisions | derived for `internal/component/config` | "An enabled image server names the interfaces it listens on, one or several, and Ze refuses the configuration when it names none." | agrees | Image-server listener validation is not touched. |

## Data Flow

### Entry Point
- A Ze config: `ze config validate <file>`, the daemon at start and on reload, a `set` line or a loaded fragment in the editor.
- An ExaBGP config: `ze exabgp migrate <file>`, and `show exabgp migration config content` through the daemon.

### Transformation Path
1. The parser of the format reads a name and asks the schema node at that position for it.
2. A name the node does not hold is refused there, with the line, the node, the name and the closest key. A container marked `ze:allow-unknown-fields` and a freeform node store it instead.
3. A tree that parsed holds only names the schema declares, so the section walk and the migration's ledger judge every statement the operator wrote.
4. `ze exabgp migrate` prints the parser's warnings with the converter's own.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config text to tree | `Parser.Parse`, `Parser.ParseAt`, `SetParser.Parse` | Yes (`TestUnknownKeyRefusedOnEveryParsePath`) |
| ExaBGP text to tree | `ParseExaBGPConfigWithWarnings` (and `ParseExaBGPConfig`), which gains the warnings in its answer | Yes (`TestParseExaBGPConfigRefusesUnknownFieldInNamedBlock`, `TestMigrationConfigBytesPrintsParserWarnings`) |
| Tree to validator | `Tree.ToMap` into `ValidateTreeAllModules` | Yes (`TestWalkSkipsKeyOfAnotherModuleAndJudgesItsOwn`) |
| ExaBGP API script ↔ `bridgerun` ↔ BGP engine | `bridgerun` queries `show bgp peer \| session-facts` via `Dispatcher`, populates `Translator.PeerRouterIDs`/`WildcardPeers`, and dispatches partitioned `send bgp <selector> update text nhop <router-id> ...` commands with per-partition flushes | Yes (`TestAnnounceSelfToIPv6NeighborSendsRouterID`, `TestBridgerunAnnounceSelfIPv6QueriesRouterID`) |

### Changed-Wire Census

No internal plugin IPC framing, JSON event envelope, or BGP wire attribute format changes. AC-12 emits existing `send bgp <selector> update text nhop <ipv4> nlri add <prefix>` commands (so Ze encodes standard RFC 4271 traditional IPv4 `NEXT_HOP` = router-id) and reuses existing `show bgp peer | session-facts` (`ParseShowNeighborPeers`).

**Search evidence:** Read `internal/exabgp/bridge/bridge_command.go` (`Translator.Line`, `convertRoute`, `buildRouteCommand`), `bridge_batch.go` (`Net`, `BatchSelectors`), `bridge_lines.go` (`ScriptLines.dispatch`, `failSelectorLines`), `bridge_show_neighbor.go` (`ParseShowNeighborPeers`), and `internal/plugins/exabgp/bridgerun/script.go` (`script.batch`, `script.showNeighbor`); all command and reply formats remain unchanged.

### Integration Points
- `parseFlexValue` and `parseInlineList`: the two arms that gain the refusal and `KeywordHint`.
- `migrationConfigBytes`: the one production caller of `ParseExaBGPConfig`, which prints the parser's warnings beside the converter's.
- `exabgp.yang`, `copySimpleFields`, `needsRIBPlugin`, `applyMD5IP`, `writeOutRouterIDNextHop`, and `parseExaBGPBool`: AC-11 neighbor option declarations, boolean parsing, and translations/refusals.
- `bridge.Translator` (`PeerRouterIDs`, `WildcardPeers`), `bridge.Command` (`Selector`), `dispatchSelector`, `bridge_command.go` IPv4 `nhop self` partitioning, and `bridgerun/script.go` lazy `session-facts` lookup + cache invalidation: AC-12.

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | Every writer of an operator's config tree resolves each name through the schema first, so a tree that parsed holds no undeclared key outside an `AllowUnknown` container and a freeform node | The file, set and set-meta parsers were read; the editor's and the web editor's own writers were not | `TestUnknownKeyRefusedOnEveryParsePath` passes across `Parse`, `ParseAt`, `SetParser`, and set-meta paths | confirmed |
| A-2 | A flex node and an inline-list node list their children, so the hint can be computed from the node | `FlexNode` is walked as a child provider by the editor; `InlineListNode` was checked and holds child definitions | `TestFlexAndInlineRefusalsNameClosestKey` passes on both flex and inline-list forms | confirmed |
| A-3 | No module Ze ships uses flex, inline-list or freeform syntax, so no Ze config changes verdict | The search recorded under Current Behavior: every `ze:syntax` outside `exabgp.yang` is `bracket` | Scoped unit tests of `internal/component/config`, `internal/component/config/yang`, and `test/parse` pass unchanged | confirmed |
| A-4 | An undeclared attribute of a one-line route is refused today by the consumption ledger after the parse, with no closest key | Inferred from `consumptionLedger.check`; parser refusal now catches undeclared attributes at parse time | Confirmed and superseded at parse time: `TestInlineListOneLineRefusesUndeclaredAttribute` and `TestParseExaBGPConfigRefusesUndeclaredRouteAttribute` prove parse-time refusal with `KeywordHint` | confirmed |
| R-1 | An ExaBGP config the repository carries writes, in a named flex block or a one-line route, an attribute `exabgp.yang` does not declare, and migrates today only because nothing asked the schema | A new refusal in the tests of `internal/exabgp/migration` or the `exabgp-compat` suites | Resolved: checked against full `internal/exabgp/migration/` and `internal/plugins/exabgp/` test suites (all pass) and declared all ExaBGP 4.2/5.0/6.0 neighbor options and flex booleans in `exabgp.yang` | mitigated |
| R-2 | Deleting the reader's tests removes the only test of a validator behavior | A validator function left with no test | Mitigated: `ze-test-judge` approved deleting `reader_test.go` (carried as `Weakening-approved:` trailers in `143d980d71`), shared `newTestValidator` moved to `validator_helpers_test.go`, and live `ValidateTree`/`Parser`/`SetParser` suites pass | mitigated |
| R-3 | A plugin outside the repository whose module uses a flex or inline-list node ships a config that relied on the drop | A load refusal naming the field | Accepted: failing closed with line number and closest valid key prevents silent misconfiguration | closed |
| R-4 | The hint offers Ze's retired-keyword replacement inside an ExaBGP file | A `write ... instead` sentence in a migration refusal | Checked: migration parser uses `exabgp.yang` schema and `TestParseExaBGPConfigRefusesUnknownFieldInNamedBlock` / `TestParseExaBGPConfigRefusesUndeclaredRouteAttribute` assert clean `did you mean` / valid-key hints | mitigated |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze exabgp migrate <file>` with an unknown field in a named `vpls` block | → | `parseFlexValue`, through `ParseExaBGPConfig` | `test/parse/cli-exabgp-migrate-unknown-field-refused.ci` |
| `ze exabgp migrate <file>` with an undeclared attribute on a one-line `route` | → | `parseInlineList`, one-line arm | `TestParseExaBGPConfigRefusesUndeclaredRouteAttribute` |
| `ze exabgp migrate <file>` with a nested block in a freeform node | → | `Parser.Warnings`, through `migrationConfigBytes` | `TestMigrationConfigBytesPrintsParserWarnings` |
| `ze exabgp migrate <file>` with a neighbor using each ExaBGP 4.2/5.0/6.0 option (or omitting `local-address`) | → | `exabgp.yang`, `parseExaBGPBool`, `copySimpleFields`, `needsRIBPlugin`, `migrateNeighborOptions` | `TestMigrateEveryNeighborOption` |
| ExaBGP API script announcing IPv4 `next-hop self` to an IPv6 peer (or mixed IPv4 + IPv6 peers, scoped or unscoped) through `bridgerun` | → | `bridgerun` `session-facts` router-ID cache → `bridge.Translator` partitioning (`Command.Selector`, `dispatchSelector`) → `send bgp <sel> update text nhop <router-id> nlri add ...` + per-partition `request peer <sel> flush` + single `done` | `TestAnnounceSelfToIPv6NeighborSendsRouterID`, `TestBridgerunAnnounceSelfIPv6QueriesRouterID` |
| `ze config validate <file>` with an unknown key in a container | → | `parseContainer` | `test/parse/l2tp-unknown-field.ci` (exists) |
| Daemon load of a set-format file with an unknown key | → | `parseSetConfig` | `TestSetFormatRejectsUnknownFieldFailClosed` (exists) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | An ExaBGP config whose named flex block holds a field the node does not declare (`vpls site5 { endpint 5; base 10732; }`) | `ze exabgp migrate` exits non-zero and prints no converted text. The message names the line, the block, the field and the closest key (`endpoint`). | The same block with every field declared migrates to the text it produces today, because only a name the schema lacks is judged. |
| AC-2 | A one-line inline-list entry with an attribute the node does not declare (`route 10.0.0.0/24 next-hop 192.0.2.1 bogus 5;`) | Refused at parse with the line, the list, the attribute and the closest key (or valid keys) via `KeywordHint`. | Every attribute the node declares, in any order, a flag with no value included, parses as before because the schema declares them. |
| AC-3 | An unknown field in a flex block with no name, and in the block form of an inline-list entry | Both refusals carry `KeywordHint` naming the closest valid key when close, or listing valid keys otherwise. | A name close to no declared key lists valid keys (or no hint if none), matching `docs/architecture/config/syntax.md` for every unknown key. |
| AC-4 | An unknown key written at each place a Ze config is parsed: the root of a file, a container, a list entry, a fragment loaded at an editor context, a set line, a set-meta line | Each is refused with the line and `KeywordHint`, and no tree is answered as the operator's config. | The first-pass parse (`SkipUnknownRoots`), the pre-migration parse (`SetPreMigration`), and the editor's lenient open skip by design because their trees are never loaded, saved, or validated as operator config. |
| AC-5 | A container marked `ze:allow-unknown-fields` holding a key no module declares | Parses, validates and loads, and the arbitrary key is stored in the tree. The same key in a container without `ze:allow-unknown-fields` is refused. | Only a container whose schema node carries `AllowUnknown` (`ze:allow-unknown-fields`) admits undeclared keys. |
| AC-6 | A section two modules contribute to, holding valid keys of both | `ValidateTreeAllModules` reports no finding for a key declared by the other module, and still reports a bad value under either module's key once. | A key some loaded module declares at that position passes the per-module walk; a key no module declares cannot enter the tree (AC-4). |
| AC-7 | A freeform node holding a nested block, in an ExaBGP config | `ze exabgp migrate` prints the parser's warning naming the line and the node, beside the converter's own warnings, on the local command and through the daemon (`migrationConfigBytes`). | A freeform block with no nested block prints no parser warning. |
| AC-8 | The source tree after the change | The block reader (`reader.go`), `Validator.ValidateContainer`, `validateContainerEntry`, and `applyContainerCustomValidators` are gone with their tests, and the scoped tests of `internal/component/config` and `internal/component/config/yang` pass. | Every validator entry point a production caller reaches remains intact. |
| AC-9 | A reader of `walkTree` and of the claim gate's package comment (`internal/le/config/claims/configclaims.go`) | Each comment names the parser as the place an unknown key is refused, and `walkTree`'s explains why the walk skips a key its module does not declare. Neither names a deleted function. | None: no stale reference to `validateContainerEntry` or the deleted reader remains in those comments. |
| AC-10 | `docs/architecture/config/syntax.md` ("Unknown keys"), `docs/exabgp/exabgp-migration.md` ("Config Migration" and "next-hop self for an IPv4 route on an IPv6 neighbor"), `docs/architecture/config/yang-config-design.md`, and `docs/architecture/exabgp-bridge.md` | `syntax.md` states the rule for flex and inline-list nodes; `exabgp-migration.md` states parse-time unknown-field refusal, printed parser warnings, the neighbor option mappings/refusals, and drops the advice to edit scripts for IPv4 `next-hop self`; `yang-config-design.md` drops its config-reader pointer; `exabgp-bridge.md` documents IPv4 `next-hop self` router-ID rewriting for IPv6 peers. | Pages unaffected by these changes stay untouched. |
| AC-11 | An ExaBGP 4.2, 5.0 or 6.0 config using any neighbor option from the AC-11 table in `## Task`, ExaBGP boolean spellings (`enabled`/`disabled`/bare flag), or omitting `local-address` | Options with Ze equivalents migrate to those settings and pass `ze config validate`. Unsupported options and disallowed values (`md5-base64 auto`, `role add-meta enable`, `role otc`, `rate-limit > 0`, `adj-rib-in true`, `source-interface`, `confederation`, `flow-validation enable/relaxed`, `route-target-filter true`, `tcp-ao`) are refused by name with problem, why, and fix, never as unknown fields. No-op values (`rate-limit 0`/`disable`, `outgoing-ttl`/`incoming-ttl` `disable`, `adj-rib-in false`, `flow-validation disable`, `route-target-filter false`) are accepted; `adj-rib-out true` loads `bgp-rib`; missing `local-address` writes `connection { local { ip auto; } }`; `ttl-security` is removed. | A name no ExaBGP 4.2, 5.0, or 6.0 release declares (including removed `ttl-security`) is refused as an unknown field with `KeywordHint`. |
| AC-12 | An ExaBGP script announces an IPv4 route with `next-hop self` to one IPv6 neighbor, to a mixed selector of IPv4 and IPv6 neighbors, or unscoped (`*`) across mixed peers | `bridgerun` lazily populates `PeerRouterIDs` and `WildcardPeers` from `show bgp peer \| session-facts` (invalidating on `create neighbor`/`delete neighbor`). The bridge partitions the announce so each IPv6 target receives traditional IPv4 `nhop <router-id>` (`nlri add` for `ipv4/unicast`, whether or not Extended Next Hop was negotiated) and each IPv4 target receives `nhop self`, every partition selector is netted and flushed, and the script receives exactly one `done` (or `error`) answer for the line. | An IPv6 route with `next-hop self` on an IPv4 session is not rewritten and still returns an error (matching ExaBGP); Ze's own CLI/API `send bgp ... nhop self` keeps its session-address meaning. |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestFlexNamedBlockRefusesUnknownField` (`internal/component/config`) | A named flex block with an undeclared field is an unknown-node refusal naming line, block and field, and adds no warning | PASS (`job-unit-pkg-1401f9a1.log`) |
| `TestInlineListOneLineRefusesUndeclaredAttribute` (`internal/component/config`) | AC-2 on a hand-built schema, and a declared flag attribute still parses | PASS (`job-unit-pkg-1401f9a1.log`) |
| `TestFlexAndInlineRefusalsNameClosestKey` (`internal/component/config`) | AC-3, both block forms, with and without a close key | PASS (`job-unit-pkg-1401f9a1.log`) |
| `TestUnknownKeyRefusedOnEveryParsePath` (`internal/component/config`) | AC-4, one row per parse path. Proof of the guard A-1 rests on | PASS (`job-unit-pkg-1401f9a1.log`) |
| `TestAllowUnknownContainerKeepsArbitraryKey` (`internal/component/config`) | AC-5, both sides | PASS (`job-unit-pkg-1401f9a1.log`) |
| `TestWalkSkipsKeyOfAnotherModuleAndJudgesItsOwn` (`internal/component/config/yang`) | AC-6 | PASS (`job-unit-pkg-5152b46a.log`) |
| `TestParseExaBGPConfigRefusesUnknownFieldInNamedBlock` (`internal/exabgp/migration`) | AC-1 through the migration schema | PASS (`job-unit-pkg-fe85cf62.log`) |
| `TestParseExaBGPConfigRefusesUndeclaredRouteAttribute` (`internal/exabgp/migration`) | AC-2 through the migration schema | PASS (`job-unit-pkg-fe85cf62.log`) |
| `TestMigrateNamedVPLSBlockKeepsEveryField` (`internal/exabgp/migration`) | The survivor of AC-1: each field of the named block of `test/exabgp-compat/etc/conf-l2vpn.conf` is in the migrated text | PASS (`job-unit-pkg-fe85cf62.log`) |
| `TestMigrationConfigBytesPrintsParserWarnings` (`internal/plugins/exabgp`) | AC-7 | PASS (`job-unit-pkg-92796be3.log`) |
| `TestMigrateEveryNeighborOption` (`internal/exabgp/migration`) | AC-11, one row per option of the table in the Task: the migrated setting, or the refusal that names the option | PASS (`job-unit-pkg-fe85cf62.log`) |
| `TestAnnounceSelfToIPv6NeighborSendsRouterID` (`internal/exabgp/bridge`) | AC-12: single IPv6 neighbor, mixed IPv4+IPv6 selector, unscoped `*` via `WildcardPeers`, per-partition `Command.Selector` netting/flushing, single `done` answer, and IPv6 route survivor | PASS (`job-unit-pkg-e0537617.log`) |
| `TestBridgerunAnnounceSelfIPv6QueriesRouterID` (`internal/plugins/exabgp/bridgerun`) | AC-12 wiring: lazy `show bgp peer \| session-facts` query on `next-hop` + `self` batches, caching in `PeerRouterIDs`/`WildcardPeers`, and cache invalidation on `create neighbor`/`delete neighbor` | PASS (`job-unit-pkg-e0537617.log`) |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `cli-exabgp-migrate-unknown-field-refused` | `test/parse/cli-exabgp-migrate-unknown-field-refused.ci` | An operator migrates an ExaBGP file with a misspelled field in a named block, reads which line, which block and which key was meant, corrects it, and the file migrates | PASS (1/1, 2.1s; 80/80 any-failure draft stress run PASS) |

## Subsystems changed
- `internal/component/config` - the named flex block and the one-line inline-list entry refuse an undeclared name; the flex and inline-list refusals carry the closest key; the block reader and its tests are removed.
- `internal/component/config/yang` - the validator entry point only the block reader used is removed; the walk's comment names its guard.
- `internal/exabgp/migration` - the parse answers the parser's warnings; the migration schema gains any node R-1 finds; the migration schema declares every neighbor option of ExaBGP 4.2, 5.0 and 6.0, and the translator converts it or refuses it by name; tests.
- `internal/exabgp/bridge` - an API route with `next-hop self` is sent to an IPv6 neighbor with its `router-id`; tests.
- `internal/plugins/exabgp` - the migration command prints the parser's warnings (`migration_bytes.go`); `bridgerun` lazily populates `Translator.PeerRouterIDs` and `WildcardPeers` from `show bgp peer | session-facts` on `next-hop` + `self` batches and invalidates the cache on `create neighbor` / `delete neighbor`.
- `internal/le/config/claims` - the package comment only.
- `test/parse` - the functional test.

### Integration Checklist
- [x] YANG schema: N-A, no Ze node is added; the migration schema gains AC-11 nodes (`exabgp.yang`). CLI grammar: N-A, no command or flag changes. Runtime dependency and its check: `bridgerun` adds `codeDoctorRouterIDLookupFailed` (`register_doctor_codes.go`) when `show bgp peer | session-facts` lookup fails. Functional test: `cli-exabgp-migrate-unknown-field-refused` (promoted in `4e299a9ff1`, passed 1/1 and 80/80 under stress).

### Documentation Update Checklist
- [x] `docs/architecture/config/syntax.md`, "Unknown keys": add the flex and inline-list forms. `docs/exabgp/exabgp-migration.md`, "Config Migration": the parse refuses an unknown field, and parser warnings are printed. `docs/architecture/config/yang-config-design.md`: the opening note that points at a config reader. All updated in `f8b66d9f3b`.
- [x] `docs/exabgp/exabgp-migration.md`, "next-hop self for an IPv4 route on an IPv6 neighbor": drop the advice to edit the script. `docs/architecture/exabgp-bridge.md`, the next-hop table: add the IPv4 route with `self` on an IPv6 session. Updated in `f8b66d9f3b`.

## Design presentation

### What changes
- A misspelled field in a named block or a one-line route of an ExaBGP config is refused by `ze exabgp migrate` with the closest key. Today the named-block field is dropped with no message, and the migrated config is missing it.
- The same two node kinds refuse an undeclared name under any schema, so a plugin's module that uses them gets the rule every other node already has.
- Every ExaBGP 4.2, 5.0, and 6.0 neighbor option (and ExaBGP boolean spellings and omitted `local-address`) is declared in `exabgp.yang` and either migrated to its Ze setting or refused by name with the fix, while the non-existent `ttl-security` leaf is removed.
- An ExaBGP API script announcing an IPv4 route with `next-hop self` to an IPv6 neighbor (or a mixed IPv4 + IPv6 neighbor selection) sends the peer's `router-id` as a traditional IPv4 next hop to the IPv6 neighbor and `self` to the IPv4 neighbor, flushes every partition, and answers the script once.
- The unused second config reader is deleted.

### Before and after
- **Before:** an ExaBGP file holds `vpls site5 { endpint 5; base 10732; }`. `ze exabgp migrate` exits 0 and writes a VPLS route with no endpoint. Nothing is printed about `endpint`.
- **After:** the same command exits non-zero and says, in substance: line 3, unknown field in vpls site5: endpint (did you mean endpoint?). With the word corrected, the output is what it is today.
- **Before:** `route 10.0.0.0/24 next-hop 192.0.2.1 bogus 5;` is parsed and `bogus` is stored.
- **After:** it is refused at that line as an unknown field of `route`.
- **Before:** an ExaBGP config sets `connect 1179; incoming-ttl 255; passive;` or `rate-limit 100;` or omits `local-address`. `ze exabgp migrate` fails with unknown-field errors or produces a peer missing `connection local ip`.
- **After:** `connect`, `listen`, `outgoing-ttl`, `incoming-ttl`, `md5-base64`, `peer-address`, `role`, `adj-rib-out`, and ExaBGP booleans migrate to valid Ze config (with `connection local ip auto` when `local-address` is absent), and unsupported options (`rate-limit > 0`, `adj-rib-in true`, `source-interface`, `confederation`, `flow-validation enable/relaxed`, `route-target-filter true`, `tcp-ao`, `role otc`, `md5-base64 auto`) are refused by name with a fix.
- **Before:** an ExaBGP script writes `neighbor 2001:db8::2 announce route 198.51.100.0/24 next-hop self` (or targets both `192.0.2.2` and `2001:db8::2`). Ze answers an error for the IPv6 neighbor.
- **After:** the bridge queries `show bgp peer | session-facts` once, sends `nhop <router-id>` to `2001:db8::2` and `nhop self` to `192.0.2.2`, flushes both, and answers one `done` to the script.
- **Unchanged:** a container marked `ze:allow-unknown-fields` loads arbitrary keys; a Ze config with a mistyped key is refused as today (`unknown field in bgp: router-idd (did you mean router-id?)`); Ze's own CLI/API `send bgp ... nhop self` keeps its session-address meaning.

### Alternatives set aside
- Refuse in the validation walk, where the skeleton pointed. The walk visits one module at a time, so it would need the union of every contributing module at each level, and it reads only the sections the load walks. It would be a second guard for a tree the parsers cannot produce, and it would never see the flex field, which is dropped before any tree exists.
- Keep the warning and print it from every caller. Three callers print warnings today and two do not; a caller added later would drop it again, and a warning still lets a config load or migrate without what the operator wrote.
- Wire the block reader into the load. It would be a second route from text to validated data beside the provider's, with its own front ends and diff (`ai/rules/no-layering.md`).
- Change `Peer.resolveNextHopIntent` in the BGP engine so `nhop self` resolves to `router-id` on IPv6 peers. Rejected because ExaBGP compatibility belongs strictly in the bridge and migration (`ai/META-DECISIONS-SITUATIONAL.md`, "ExaBGP compatibility"), not in Ze's native API.

### Documents departed from
none

### Choices for Thomas
none

## Implementation Steps

1. **Phase: Parser arms** -- write `TestFlexNamedBlockRefusesUnknownField`, `TestInlineListOneLineRefusesUndeclaredAttribute` and `TestFlexAndInlineRefusalsNameClosestKey` red; make `parseFlexValue` (named block) and `parseInlineList` (one-line arm) refuse unknown names with `KeywordHint`, preserving existing hints on nameless flex and inline-list block arms; green. Write the proof tests of AC-4, AC-5 and AC-6.
2. **Phase: Migration warnings & parser wiring** -- write `TestParseExaBGPConfigRefusesUnknownFieldInNamedBlock`, `TestParseExaBGPConfigRefusesUndeclaredRouteAttribute`, `TestMigrateNamedVPLSBlockKeepsEveryField`, and `TestMigrationConfigBytesPrintsParserWarnings`; return parser warnings from `ParseExaBGPConfig` and print them in `migrationConfigBytes`; run the migration and `exabgp-compat` tests and add to `exabgp.yang` any node R-1 uncovers. Promote `test/parse/cli-exabgp-migrate-unknown-field-refused.ci` through `/ze-test`.
3. **Phase: Dead route and comments** -- have `ze-test-judge` judge the removal of the reader's tests (R-2); delete `reader.go`, `reader_test.go`, `Validator.ValidateContainer`, `validateContainerEntry`, and `applyContainerCustomValidators`; correct the comments in `walkTree` and `configclaims.go`.
4. **Phase: ExaBGP neighbor options & IPv6 `next-hop self` (AC-11, AC-12)** -- write `TestMigrateEveryNeighborOption`, `TestAnnounceSelfToIPv6NeighborSendsRouterID`, and `TestBridgerunAnnounceSelfIPv6QueriesRouterID` red; update `exabgp.yang` (declare all AC-11 options, flex booleans, remove `ttl-security`), implement `parseExaBGPBool`, option translations/refusals, effective `peer-address` override, and absent `local-address` -> `auto` in `internal/exabgp/migration`; add `Translator.PeerRouterIDs`/`WildcardPeers`, `Command.Selector` + `dispatchSelector`, IPv4 `nhop self` partitioning in `internal/exabgp/bridge`, and lazy `session-facts` lookup + cache invalidation in `internal/plugins/exabgp/bridgerun`; update the four docs named in AC-10; green.

## Goal Validation

| Goal | Evidence required |
|------|-------------------|
| Unknown keys refused with hint on every parser arm (AC-1..AC-4) | `TestFlexNamedBlockRefusesUnknownField`, `TestInlineListOneLineRefusesUndeclaredAttribute`, `TestFlexAndInlineRefusalsNameClosestKey`, `TestUnknownKeyRefusedOnEveryParsePath`, `test/parse/cli-exabgp-migrate-unknown-field-refused.ci` |
| Declared exceptions and multi-module walks preserved (AC-5, AC-6) | `TestAllowUnknownContainerKeepsArbitraryKey`, `TestWalkSkipsKeyOfAnotherModuleAndJudgesItsOwn` |
| Migration surfaces parser warnings (AC-7) | `TestMigrationConfigBytesPrintsParserWarnings` (both local and daemon byte producer) |
| Dead reader removed and comments updated (AC-8, AC-9) | Deletion of `reader.go` / `ValidateContainer` / `validateContainerEntry` verified by grep + passing unit tests in `internal/component/config` and `internal/component/config/yang` |
| ExaBGP 4.2/5.0/6.0 neighbor options migrated or refused by name (AC-11) | `TestMigrateEveryNeighborOption` proving every option in the AC-11 table (migrated output passes `ze config validate`; unsupported options refuse by name with problem/why/fix; `ttl-security` refused as unknown) |
| API IPv4 `next-hop self` on IPv6 peer sends `router-id` with one ack (AC-12) | `TestAnnounceSelfToIPv6NeighborSendsRouterID`, `TestBridgerunAnnounceSelfIPv6QueriesRouterID`, and functional/compat verification showing traditional IPv4 `NEXT_HOP = router-id` to IPv6 peer and session local IP to IPv4 peer |

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-12 is implemented and traced to its producing function and test |
| Hint consistency | `parseFlexValue` (named block), `parseInlineList` (one-line and block arms), and `parseFlex` (nameless block) all use `KeywordHint(p.path, fieldName, node)` without dropping existing error prefix text |
| ExaBGP option parity | Every option in the AC-11 table is declared in `exabgp.yang`, consumed or refused by name with problem/why/fix, and `ttl-security` is absent from both `exabgp.yang` and `migrate.go` |
| Partitioned dispatch correctness | Every reader of `Translation.Selector` in `bridge_batch.go` and `bridge_lines.go` (`Net`, `netRun`, `BatchSelectors`, `setText`, `failSelectorLines`) uses `dispatchSelector(line, cmd)` so multi-partition lines net, flush, and attribute failures per partition while emitting exactly one script answer |
| Native API untouched | `Peer.resolveNextHopIntent` and native `send bgp ... nhop self` are not altered by AC-12; IPv6 routes with `next-hop self` are not rewritten |
| Clean cache invalidation | `bridgerun` refreshes `PeerRouterIDs`/`WildcardPeers` lazily only on `next-hop` + `self` batches when needed and invalidates on `create neighbor` / `delete neighbor` |
| Rule: `ai/rules/no-layering.md` | Dead `reader.go` and `ValidateContainer` are deleted cleanly with `ze-test-judge` approval for removed reader tests |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| Parser refusals and hints in `internal/component/config/parser_freeform.go` | `./le test unit pkg path ./internal/component/config/` |
| Dead reader and unused validator entry points removed | `grep -rn "ValidateContainer\|validateContainerEntry\|newReader" internal/component/config/ internal/le/config/claims/` returns zero matches; `./le test unit pkg path ./internal/component/config/yang/` |
| ExaBGP schema, parser warnings, and AC-11 neighbor options | `./le test unit pkg path ./internal/exabgp/migration/` and `./le test unit pkg path ./internal/plugins/exabgp/` |
| AC-12 bridge partitioning and `bridgerun` router-ID caching | `./le test unit pkg path ./internal/exabgp/bridge/` and `./le test unit pkg path ./internal/plugins/exabgp/bridgerun/` |
| Functional test for unknown field refusal in `ze exabgp migrate` | `./le test functional parse` (`test/parse/cli-exabgp-migrate-unknown-field-refused.ci`) |
| Updated architecture and migration docs (AC-10) | `./le doc check all` |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| MD5 secret handling (`md5-base64`) | Base64 decoding enforces `MAX_MD5_PASSWORD_LENGTH` (80 bytes, RFC 2385), refuses non-printable-UTF-8 bytes, and never logs or leaks the password value in refusal or warning text |
| Refusal and warning text | Unknown-field and option refusals name only schema/key/option names and fixes, never secret leaf values |
| Bus scoping on `session-facts` query | `bridgerun`'s `show bgp peer \| session-facts` lookup runs under the endpoint's own bus grant, so an endpoint never learns router-IDs of peers outside its `send > to` scope |
| Fail-closed parsing | Undeclared keys in flex named blocks and one-line inline-list entries fail closed with an error rather than being silently ignored or stored unchecked |

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `guard-added-to-one-half-of-a-pair.md` | 2026-12-18 | the ExaBGP bridge passes `next-hop self` on for an IPv4 route to an IPv6 neighbor; the migration writes the router-id |

## Checklist

- [x] Tests written
- [x] Tests FAIL (red-phase runs performed before fixes across Phases 1–4)
- [x] Tests PASS (`job-unit-pkg-1401f9a1.log`, `job-unit-pkg-5152b46a.log`, `job-unit-pkg-fe85cf62.log`, `job-unit-pkg-92796be3.log`, `job-unit-pkg-e0537617.log`, `cli-exabgp-migrate-unknown-field-refused` 1/1 & 80/80)
- [x] Scoped verification run by main thread: `./le test unit pkg path ./internal/component/config/`, `./le test unit pkg path ./internal/component/config/yang/`, `./le test unit pkg path ./internal/exabgp/migration/`, `./le test unit pkg path ./internal/exabgp/bridge/`, `./le test unit pkg path ./internal/plugins/exabgp/`, `./le test unit pkg path ./internal/plugins/exabgp/bridgerun/`, and `./le test bgp parse --pattern cli-exabgp-migrate-unknown-field-refused`
- [x] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove <spec-path>`)

---

## Implementation Summary

### What Was Implemented
- **`98d5de722b`** (`config: refuse unknown keys in named flex and inline-list`): Updated `parseFlexValue` and `parseInlineList` in `internal/component/config/parser_freeform.go` so undeclared fields in named flex blocks and undeclared attributes in one-line inline-list entries fail with `KeywordHint(p.path, fieldName, node)`. Added unit coverage in `internal/component/config/parser_unknown_key_test.go` and `internal/component/config/yang/validator_walk_test.go`, and updated `docs/architecture/exabgp-bridge.md` Facts.
- **`4e299a9ff1`** (`exabgp/migration: print parser warnings and add 4.2/5.0/6.0 options`): Added `ParseExaBGPConfigWithWarnings` in `internal/exabgp/migration/schema.go`, wired parser warnings alongside converter warnings in `internal/plugins/exabgp/migration_bytes.go` (`migrationConfigBytes`), declared ExaBGP 4.2/5.0/6.0 neighbor options and flex booleans in `internal/exabgp/migration/yang/exabgp.yang`, removed `ttl-security`, implemented `parseExaBGPBool`, `readExaBGPBool`, `resolvePeerAddress`, `applyNeighborOptions`, absent `local-address` -> `connection { local { ip auto; } }`, and `writeOutRouterIDNextHop` across `internal/exabgp/migration/migrate.go`, `migrate_neighbor_options.go`, `migrate_md5_ip.go`, `migrate_receive_policy.go`, and `migrate_serialize.go`. Added unit tests and promoted `test/parse/cli-exabgp-migrate-unknown-field-refused.ci`.
- **`bea8b42fbe`** (`exabgp/bridge: resolve IPv4 next-hop self to router-id on IPv6 peers`): Partitioned IPv4 `next-hop self` announcements in `internal/exabgp/bridge/bridge_command.go` (`Translator`, `partitionIPv4NextHopSelf`, `Command.Selector`, `dispatchSelector`) so IPv6 peers receive `nhop <router-id>` while IPv4 peers receive `nhop self`, propagated `Command.Selector` through `bridge_attribute.go`, `bridge_batch.go`, `bridge_flow.go`, `bridge_lines.go`, and `bridge_route_forms.go`, added lazy `show bgp peer | session-facts` caching + `create neighbor`/`delete neighbor` invalidation + `codeDoctorRouterIDLookupFailed` in `internal/plugins/exabgp/bridgerun/script.go` and `register_doctor_codes.go`, and added unit tests in `bridge_next_hop_self_test.go` and `next_hop_self_test.go`.
- **`143d980d71`** (`config: remove dead block reader and its tests`): Deleted unused `internal/component/config/reader.go` and `reader_test.go` after `ze-test-judge` approval (`Weakening-approved:` trailers), preserving `newTestValidator` in `internal/component/config/validator_helpers_test.go`.
- **`f8b66d9f3b`** (`config/yang: remove ValidateContainer, update comments and docs`): Removed `Validator.ValidateContainer`, `validateContainerEntry`, and `applyContainerCustomValidators` from `internal/component/config/yang/validator.go`; updated comments in `walkTree`, `internal/le/config/claims/configclaims.go`, `internal/component/plugin/all/config_claims_test.go`, and `internal/component/config/isis_net_validate_test.go`; updated `docs/architecture/config/syntax.md`, `docs/architecture/config/yang-config-design.md`, `docs/architecture/exabgp-bridge.md`, and `docs/exabgp/exabgp-migration.md`.

### Bugs Found/Fixed
- Silent drop of undeclared keys in `parseFlexValue` named flex blocks (`TestFlexNamedBlockRefusesUnknownField`, `test/parse/cli-exabgp-migrate-unknown-field-refused.ci`).
- Silent storage of undeclared attributes on one-line inline-list entries in `parseInlineList` (`TestInlineListOneLineRefusesUndeclaredAttribute`).
- Dropped parser warnings during `ze exabgp migrate` (`TestMigrationConfigBytesPrintsParserWarnings`).
- Missing/incorrect ExaBGP 4.2/5.0/6.0 neighbor options and omitted `local-address` in migration (`TestMigrateEveryNeighborOption`).
- ExaBGP bridge passing `nhop self` to IPv6 peers for IPv4 routes instead of resolving `router-id` (`TestAnnounceSelfToIPv6NeighborSendsRouterID`, `TestBridgerunAnnounceSelfIPv6QueriesRouterID`).

### Documentation Updates
- Updated in `f8b66d9f3b`:
  - `docs/architecture/config/syntax.md` (`Unknown keys` covers flex and inline-list forms).
  - `docs/architecture/config/yang-config-design.md` (drops obsolete config-reader note).
  - `docs/exabgp/exabgp-migration.md` (`Config Migration` covers unknown-field refusal, printed parser warnings, AC-11 neighbor options, and removes IPv4-over-IPv6 `next-hop self` script-editing advice).
  - `docs/architecture/exabgp-bridge.md` (adds verified ExaBGP `4.2.25`/`5.0.15`/`6.0` Facts row and documents IPv4 `next-hop self` `router-id` rewriting for IPv6 sessions).
- `./le doc check all`: 0 findings on all files touched by this spec and Commit A.
- `./le doc ste check`: `ste check: OK` on `docs/architecture/exabgp-bridge.md`, `docs/exabgp/exabgp-migration.md`, `docs/architecture/config/syntax.md`, `website/changes/fragments/config-verify-rejects-unknown-keys.md`, `features/configuration.md`, `plan/post-release/engineering/spec-improve-0-umbrella.md`, and `plan/records/release-user-defects-by-impact.md`.
- Public pages checked and recorded in `website/changes/fragments/config-verify-rejects-unknown-keys.md`: `pages: none`, `compare: none` (internal `docs/architecture/` and `docs/exabgp/exabgp-migration.md` updated in `f8b66d9f3b` are outside `docsmanifest.go`); checked `docs/features/exabgp-compatibility.md`, `docs/features/configuration.md`, `docs/guide/configuration.md`, `docs/guide/command-reference.md`, `website/use-cases/exabgp-migration/index.md`, `website/compare/nos/architecture.md`, plus `features/configuration.md` (cleared stale spec citation on `Defect review` line).
- Wiki pages: none needing update (`pages: none`; external CLI surface and `docsmanifest.go` pages unaffected).

### Deviations from Plan
- Split `internal/component/config/parser_freeform.go` tests out into `parser_unknown_key_test.go`, `migration_neighbor_options.go` out of `migrate.go`, and `bridge_next_hop_self_test.go` out of `bridge_command_test.go` to stay clean and single-purpose.
- Kept pre-existing unrelated `docs/DESIGN.md` note on `ttl-security` and historical `PREVENTS:` mention of `Validator.ValidateContainer` in `internal/component/config/rfc7950_validator_yang_test.go` (`TestValidator_MandatoryField`) untouched as out-of-scope historical/unrelated text.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| none | | | | |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Refuse unknown keys in named flex blocks and one-line inline-list entries with `KeywordHint` | Done | `internal/component/config/parser_freeform.go` (`parseFlexValue`, `parseInlineList`) | `parseFlex` and block arm preserve existing hints |
| Return and print ExaBGP parser warnings | Done | `internal/exabgp/migration/schema.go` (`ParseExaBGPConfigWithWarnings`), `internal/plugins/exabgp/migration_bytes.go` (`migrationConfigBytes`) | Preserved on local and daemon routes |
| Declare and migrate/refuse ExaBGP 4.2/5.0/6.0 neighbor options, booleans, omitted `local-address`, remove `ttl-security` | Done | `internal/exabgp/migration/yang/exabgp.yang`, `migrate.go`, `migrate_neighbor_options.go`, `migrate_md5_ip.go`, `migrate_receive_policy.go`, `migrate_serialize.go` | `ttl-security` removed from schema and translator |
| Partition IPv4 `next-hop self` for IPv6 peers to peer `router-id` in ExaBGP bridge + `bridgerun` cache | Done | `internal/exabgp/bridge/bridge_command.go` (`partitionIPv4NextHopSelf`), `bridge_batch.go`, `bridge_lines.go`, `bridge_flow.go`, `bridge_attribute.go`, `bridge_route_forms.go`, `internal/plugins/exabgp/bridgerun/script.go`, `register_doctor_codes.go` | Native `send bgp ... nhop self` and IPv6 routes untouched |
| Remove dead block reader (`reader.go`), `ValidateContainer`, and update comments/docs | Done | Deleted `internal/component/config/reader.go`, `reader_test.go`; updated `validator.go`, `configclaims.go`, `config_claims_test.go`, `isis_net_validate_test.go`, and 4 docs | `ze-test-judge` approved reader test removal |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestParseExaBGPConfigRefusesUnknownFieldInNamedBlock`, `TestMigrateNamedVPLSBlockKeepsEveryField`, `TestFlexNamedBlockRefusesUnknownField`, `test/parse/cli-exabgp-migrate-unknown-field-refused.ci` | Names line, block, misspelled key, `did you mean endpoint?` |
| AC-2 | Done | `TestInlineListOneLineRefusesUndeclaredAttribute`, `TestParseExaBGPConfigRefusesUndeclaredRouteAttribute` | Declared flag attributes continue to parse |
| AC-3 | Done | `TestFlexAndInlineRefusalsNameClosestKey` | Both block forms carry `KeywordHint` |
| AC-4 | Done | `TestUnknownKeyRefusedOnEveryParsePath` | Covers root, container, list entry, `ParseAt`, set, and set-meta |
| AC-5 | Done | `TestAllowUnknownContainerKeepsArbitraryKey` | `ze:allow-unknown-fields` continues accepting arbitrary keys |
| AC-6 | Done | `TestWalkSkipsKeyOfAnotherModuleAndJudgesItsOwn` | Multi-module walk skips foreign keys and validates own |
| AC-7 | Done | `TestMigrationConfigBytesPrintsParserWarnings` | Covers parser warnings beside converter warnings |
| AC-8 | Done | `ls` / `rg` zero hits for `reader.go`, `ValidateContainer`, `validateContainerEntry`, `applyContainerCustomValidators`; unit suites in `config` and `config/yang` PASS | `validator_helpers_test.go` preserves shared `newTestValidator` |
| AC-9 | Done | `walkTree` (`validator.go`), `configclaims.go`, `config_claims_test.go`, `isis_net_validate_test.go` | Comments point to `Parser` / `SetParser` |
| AC-10 | Done | Updated `syntax.md`, `yang-config-design.md`, `exabgp-bridge.md`, `exabgp-migration.md` (`f8b66d9f3b`) | `./le doc ste check` and `./le doc check all` clean |
| AC-11 | Done | `TestMigrateEveryNeighborOption` (`job-unit-pkg-fe85cf62.log`) | Covers all AC-11 options, booleans, absent `local-address`, and removed `ttl-security` |
| AC-12 | Done | `TestAnnounceSelfToIPv6NeighborSendsRouterID`, `TestBridgerunAnnounceSelfIPv6QueriesRouterID` (`job-unit-pkg-e0537617.log`) | Verified IPv6 peer, mixed selector, wildcard `*`, flush, and single ack |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestFlexNamedBlockRefusesUnknownField` | Done | `internal/component/config/parser_unknown_key_test.go` | PASS (`job-unit-pkg-1401f9a1.log`) |
| `TestInlineListOneLineRefusesUndeclaredAttribute` | Done | `internal/component/config/parser_unknown_key_test.go` | PASS (`job-unit-pkg-1401f9a1.log`) |
| `TestFlexAndInlineRefusalsNameClosestKey` | Done | `internal/component/config/parser_unknown_key_test.go` | PASS (`job-unit-pkg-1401f9a1.log`) |
| `TestUnknownKeyRefusedOnEveryParsePath` | Done | `internal/component/config/parser_unknown_key_test.go` | PASS (`job-unit-pkg-1401f9a1.log`) |
| `TestAllowUnknownContainerKeepsArbitraryKey` | Done | `internal/component/config/parser_unknown_key_test.go` | PASS (`job-unit-pkg-1401f9a1.log`) |
| `TestWalkSkipsKeyOfAnotherModuleAndJudgesItsOwn` | Done | `internal/component/config/yang/validator_walk_test.go` | PASS (`job-unit-pkg-5152b46a.log`) |
| `TestParseExaBGPConfigRefusesUnknownFieldInNamedBlock` | Done | `internal/exabgp/migration/migrate_unknown_key_test.go` | PASS (`job-unit-pkg-fe85cf62.log`) |
| `TestParseExaBGPConfigRefusesUndeclaredRouteAttribute` | Done | `internal/exabgp/migration/migrate_unknown_key_test.go` | PASS (`job-unit-pkg-fe85cf62.log`) |
| `TestMigrateNamedVPLSBlockKeepsEveryField` | Done | `internal/exabgp/migration/migrate_unknown_key_test.go` | PASS (`job-unit-pkg-fe85cf62.log`) |
| `TestMigrationConfigBytesPrintsParserWarnings` | Done | `internal/plugins/exabgp/migration_warnings_test.go` | PASS (`job-unit-pkg-92796be3.log`) |
| `TestMigrateEveryNeighborOption` | Done | `internal/exabgp/migration/migrate_neighbor_options_test.go` | PASS (`job-unit-pkg-fe85cf62.log`) |
| `TestAnnounceSelfToIPv6NeighborSendsRouterID` | Done | `internal/exabgp/bridge/bridge_next_hop_self_test.go` | PASS (`job-unit-pkg-e0537617.log`) |
| `TestBridgerunAnnounceSelfIPv6QueriesRouterID` | Done | `internal/plugins/exabgp/bridgerun/next_hop_self_test.go` | PASS (`job-unit-pkg-e0537617.log`) |
| `cli-exabgp-migrate-unknown-field-refused` | Done | `test/parse/cli-exabgp-migrate-unknown-field-refused.ci` | PASS (1/1, 2.1s; 80/80 stress PASS) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/config/parser_freeform.go`, `parser_unknown_key_test.go`, `validator_helpers_test.go` | Done | Modified / added; dead `reader.go` & `reader_test.go` deleted (`143d980d71`) |
| `internal/component/config/isis_net_validate_test.go`, `internal/component/plugin/all/config_claims_test.go` | Done | Updated comments (`f8b66d9f3b`) |
| `internal/component/config/yang/validator.go`, `validator_walk_test.go` | Done | Removed dead container entry points, added AC-6 test |
| `internal/exabgp/migration/{schema.go,migrate.go,migrate_neighbor_options.go,migrate_neighbor_options_test.go,migrate_unknown_key_test.go,migrate_md5_ip.go,migrate_receive_policy.go,migrate_receive_policy_test.go,migrate_serialize.go,yang/exabgp.yang}` | Done | AC-1, AC-2, AC-7, AC-11 complete |
| `internal/exabgp/bridge/{bridge_command.go,bridge_attribute.go,bridge_batch.go,bridge_flow.go,bridge_lines.go,bridge_route_forms.go,bridge_next_hop_self_test.go}` | Done | AC-12 bridge partitioning and tests |
| `internal/plugins/exabgp/{migration_bytes.go,migration_warnings_test.go}`, `bridgerun/{script.go,register_doctor_codes.go,next_hop_self_test.go}` | Done | AC-7 warnings and AC-12 router-ID caching |
| `internal/le/config/claims/configclaims.go` | Done | AC-9 comment update |
| `test/parse/cli-exabgp-migrate-unknown-field-refused.ci` | Done | Promoted and verified under stress |
| `docs/architecture/config/{syntax.md,yang-config-design.md}`, `docs/architecture/exabgp-bridge.md`, `docs/exabgp/exabgp-migration.md` | Done | AC-10 documentation updates |
| `features/configuration.md`, `plan/post-release/engineering/spec-improve-0-umbrella.md`, `plan/records/release-user-defects-by-impact.md`, `plan/journal/guard-added-to-one-half-of-a-pair.md`, `website/changes/fragments/config-verify-rejects-unknown-keys.md` | Done | Closure bookkeeping and news fragment |

### Audit Summary
- **Total items:** 5 requirements, 12 ACs, 14 tests, 5 file groups
- **Done:** All 5 requirements, 12 ACs, 14 tests, 5 file groups
- **Partial:** None
- **Skipped:** None
- **Changed:** None (test and helper splits noted in Deviations)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Unknown keys refused with hint on every parser arm (AC-1..AC-4) | Unit tests + functional `.ci` test | `TestFlexNamedBlockRefusesUnknownField`, `TestInlineListOneLineRefusesUndeclaredAttribute`, `TestFlexAndInlineRefusalsNameClosestKey`, `TestUnknownKeyRefusedOnEveryParsePath` (`job-unit-pkg-1401f9a1.log` PASS); `test/parse/cli-exabgp-migrate-unknown-field-refused.ci` (1/1 PASS, 2.1s, 80/80 stress PASS) |
| Declared exceptions and multi-module walks preserved (AC-5, AC-6) | Unit tests | `TestAllowUnknownContainerKeepsArbitraryKey` (`job-unit-pkg-1401f9a1.log` PASS), `TestWalkSkipsKeyOfAnotherModuleAndJudgesItsOwn` (`job-unit-pkg-5152b46a.log` PASS) |
| Migration surfaces parser warnings (AC-7) | Unit test | `TestMigrationConfigBytesPrintsParserWarnings` (`job-unit-pkg-92796be3.log` PASS) |
| Dead reader removed and comments updated (AC-8, AC-9) | Deletion check + grep + unit tests | `reader.go` / `reader_test.go` absent (`143d980d71`); zero `ValidateContainer`/`validateContainerEntry`/`newReader` references in `internal/`; `internal/component/config` and `internal/component/config/yang` PASS |
| ExaBGP 4.2/5.0/6.0 neighbor options migrated or refused by name (AC-11) | Unit test | `TestMigrateEveryNeighborOption` (`job-unit-pkg-fe85cf62.log` PASS) |
| API IPv4 `next-hop self` on IPv6 peer sends `router-id` with one ack (AC-12) | Unit tests | `TestAnnounceSelfToIPv6NeighborSendsRouterID` and `TestBridgerunAnnounceSelfIPv6QueriesRouterID` (`job-unit-pkg-e0537617.log` PASS) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| | | |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/config-verify-rejects-unknown-keys-7ac6227b-0a8b-4039-926e-a224b10d7773.md` |
| `./le spec review check` | `review_gate: OK (31 code files, clean, hashes match tmp/review/config-verify-rejects-unknown-keys-7ac6227b-0a8b-4039-926e-a224b10d7773.md)` |
| Rounds | 1 |
| Reviewer lenses used | ze-review (logic, security, design decisions, ze-go-style), ze-review-spec (AC-1..AC-12, wiring, docs, test-judge) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|

Note (non-blocking): `note-1` — `lineHasUncachedIPv6Peer` in `internal/plugins/exabgp/bridgerun/script.go` tokenizes by whitespace (`FieldsSeq`), so a space-less bracket selector (`peer [2001:db8::1,2001:db8::2]`) would skip the pre-send uncached refresh if `WildcardPeers` were already cached before an external IPv6 peer creation; `note-2` — pre-existing `docs/DESIGN.md` note on `ttl-security` and historical `PREVENTS:` mention of `Validator.ValidateContainer` in `internal/component/config/rfc7950_validator_yang_test.go` (`TestValidator_MandatoryField`) remain untouched.

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/config/parser_unknown_key_test.go` | Yes | `ls -la` confirms file present (16024 bytes) |
| `internal/component/config/validator_helpers_test.go` | Yes | `ls -la` confirms file present (381 bytes) |
| `internal/exabgp/migration/migrate_neighbor_options.go` | Yes | `ls -la` confirms file present (22591 bytes) |
| `internal/exabgp/migration/migrate_neighbor_options_test.go` | Yes | `ls -la` confirms file present (17514 bytes) |
| `internal/exabgp/migration/migrate_unknown_key_test.go` | Yes | `ls -la` confirms file present (5246 bytes) |
| `internal/exabgp/bridge/bridge_next_hop_self_test.go` | Yes | `ls -la` confirms file present (15527 bytes) |
| `internal/plugins/exabgp/migration_warnings_test.go` | Yes | `ls -la` confirms file present (3080 bytes) |
| `internal/plugins/exabgp/bridgerun/next_hop_self_test.go` | Yes | `ls -la` confirms file present (9733 bytes) |
| `test/parse/cli-exabgp-migrate-unknown-field-refused.ci` | Yes | `ls -la` confirms file present (2560 bytes) |
| `website/changes/fragments/config-verify-rejects-unknown-keys.md` | Yes | `ls -la` confirms file present (2648 bytes) |
| Removed files (`internal/component/config/reader.go`, `reader_test.go`) | Deleted | `ls -1` reports `No such file or directory` (`143d980d71`) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Named flex block unknown field fails migration with hint | `TestParseExaBGPConfigRefusesUnknownFieldInNamedBlock`, `TestFlexNamedBlockRefusesUnknownField`, `cli-exabgp-migrate-unknown-field-refused.ci` PASS |
| AC-2 | One-line inline-list unknown attribute fails at parse with hint | `TestInlineListOneLineRefusesUndeclaredAttribute`, `TestParseExaBGPConfigRefusesUndeclaredRouteAttribute` PASS |
| AC-3 | Flex nameless block and inline-list block arms use `KeywordHint` | `TestFlexAndInlineRefusalsNameClosestKey` PASS |
| AC-4 | Every config parse path refuses unknown keys with `KeywordHint` | `TestUnknownKeyRefusedOnEveryParsePath` PASS |
| AC-5 | `ze:allow-unknown-fields` continues storing arbitrary keys | `TestAllowUnknownContainerKeepsArbitraryKey` PASS |
| AC-6 | Multi-module `ValidateTreeAllModules` skips foreign module keys cleanly | `TestWalkSkipsKeyOfAnotherModuleAndJudgesItsOwn` PASS |
| AC-7 | Migration emits parser warnings on local and daemon routes | `TestMigrationConfigBytesPrintsParserWarnings` (`job-unit-pkg-92796be3.log`) PASS |
| AC-8 | `reader.go`, `ValidateContainer`, `validateContainerEntry`, `applyContainerCustomValidators` removed | `rg -n "ValidateContainer\|validateContainerEntry\|newReader\|applyContainerCustomValidators"` 0 code/doc hits; unit suites PASS |
| AC-9 | `walkTree` and `configclaims.go` comments updated | Read directly in `validator.go`, `configclaims.go`, `config_claims_test.go`, `isis_net_validate_test.go` (`f8b66d9f3b`) |
| AC-10 | Four AC-10 docs updated cleanly | Read directly + `./le doc ste check` OK + `./le doc check all` 0 findings on touched docs |
| AC-11 | ExaBGP 4.2/5.0/6.0 neighbor options migrated or refused by name; `ttl-security` removed | `TestMigrateEveryNeighborOption` (`job-unit-pkg-fe85cf62.log`) PASS |
| AC-12 | API IPv4 `next-hop self` on IPv6 peers rewrites to `router-id`, preserves IPv4 `self`, flushes & emits one `done` | `TestAnnounceSelfToIPv6NeighborSendsRouterID` and `TestBridgerunAnnounceSelfIPv6QueriesRouterID` (`job-unit-pkg-e0537617.log`) PASS |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze exabgp migrate` unknown field refusal + fixed config passing `ze config validate` | `test/parse/cli-exabgp-migrate-unknown-field-refused.ci` | Yes — read `.ci` file directly: creates `exabgp-bad.conf` & `exabgp-good.conf`, checks `exit:code=1`, `stderr:contains=line 11`, `vpls/site5`, `endpint`, `did you mean endpoint?`, empty stdout, then validates `good.migrated` via `ze config validate` (`exit:code=0`); PASS 1/1 & 80/80 stress |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestUnknownKeyRefusedOnEveryParsePath` passes across every Ze parse path |
| A-2 | confirmed | `TestFlexAndInlineRefusalsNameClosestKey` passes for flex and inline-list block forms |
| A-3 | confirmed | Zero non-bracket `ze:syntax` in Ze modules; `config`, `config/yang`, and `parse` suites PASS |
| A-4 | confirmed | `TestInlineListOneLineRefusesUndeclaredAttribute` and `TestParseExaBGPConfigRefusesUndeclaredRouteAttribute` prove parse-time refusal directly |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/architecture/config/syntax.md`, `Unknown keys` | Read `syntax.md` & `parser_freeform.go`; `./le doc ste check` OK | Yes |
| `docs/architecture/config/yang-config-design.md` opening note | Read `f8b66d9f3b` diff; `./le doc check all` clean on touched file | Yes |
| `docs/exabgp/exabgp-migration.md`, `Config Migration` & IPv4 `next-hop self` | Read `exabgp-migration.md`, `migrate_neighbor_options.go`, `bridge_command.go`; `./le doc ste check` OK | Yes |
| `docs/architecture/exabgp-bridge.md`, ExaBGP `Facts` & next-hop table | Read `exabgp-bridge.md` & `bridge_command.go`; `./le doc ste check` OK | Yes |
| `website/changes/fragments/config-verify-rejects-unknown-keys.md` & public `docsmanifest.go` pages | Read `docsmanifest.go`, `newspages.go`, `newsowed.go`, and 6 `checked:` pages; `./le doc ste check` OK | Yes |
