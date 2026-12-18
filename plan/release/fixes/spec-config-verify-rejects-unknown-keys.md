# Spec: config-verify-rejects-unknown-keys

| Field | Value |
|-------|-------|
| Status | design |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | Accepted strict config-fidelity scope must reject unknown keys without rejecting legitimate module contributions. |
| Scope | config |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-18 |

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
4. The block forms of the same two node kinds refuse an unknown field but
   name no closest key, which the rule requires at every level.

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
2026-12-18).** The schema of `ze exabgp migrate`
(`internal/exabgp/migration/yang/exabgp.yang`) must hold every neighbor option
ExaBGP 4.2, 5.0 and 6.0 accept, because a name it lacks is refused as unknown
although ExaBGP runs the file. A review read the option lists in the ExaBGP
sources on 2026-12-18 (4.2 and 5.0 `configuration/neighbor/__init__.py`,
`ParseNeighbor.known`; 6.0 `configuration/grammar/tree/neighbor.py`, `LEAVES`).
These are missing from the schema:

| ExaBGP option | Releases | Ze setting that does the same |
|---|---|---|
| `connect` | all | `connection remote port` |
| `listen` | all | `connection local port`. ExaBGP binds it on `md5-ip` and accepts only on `local-address`, so it works only when the two are one address |
| `outgoing-ttl` | all | `connection ttl set` |
| `incoming-ttl` | all | `connection ttl min`. 5.0 and 6.0 also send TTL 255 when no `outgoing-ttl` is stated, so `ttl set 255` is written with it |
| `md5-base64` | all | none: the migration decodes the key, and refuses one that is not text |
| `peer-address` | all | `connection remote ip`, in place of the name of the block |
| `role` | 6.0 | the `role` container of the peer |
| `rate-limit`, `adj-rib-in`, `adj-rib-out` | all | to be designed: what each does in ExaBGP is read first |
| `source-interface` | 5.0, 6.0 | to be designed |
| `confederation`, `flow-validation`, `route-target-filter` | 6.0 | to be designed |
| `tcp-ao` | 6.0 | none until `plan/post-release/features/spec-tcp-ao-rfc5925.md` |

Three smaller differences of the same kind:

- `ttl-security` is declared and is an option of none of the three releases,
  which spell it `outgoing-ttl` and `incoming-ttl`. It leaves the schema and
  the translator.
- ExaBGP reads `enabled` and `disabled` as booleans, and a bare `passive;` as
  true. The migration refuses both.
- A neighbor with no `local-address` (5.0 and 6.0 read it as `auto`; 4.2
  refuses the file) migrates to a peer with no local ip, which Ze refuses with
  "local ip is required". The migration writes `connection local ip auto`.

**`next-hop self` from an API script on an IPv6 neighbor (added 2026-12-18).**
An ExaBGP script that announces an IPv4 route with `next-hop self` to a
neighbor on an IPv6 session is answered an error, and the route is not sent.
ExaBGP sends the neighbor's `router-id` as the next hop. This was read in the
code of both programs and not run.

| Where | Function | What it does for an IPv4 route |
|-------|----------|--------------------------------|
| ExaBGP 4.2.25 and 5.0.15 | `Neighbor.ip_self`, `bgp/neighbor.py` | Answers `local-address` when it is IPv4, and the `router-id` otherwise |
| ExaBGP 6.0 (its `main` branch) | `Session.ip_self`, `bgp/neighbor/session.py` | Answers `local-address` when it is written and IPv4, and the `router-id` when the peer address is IPv6 and a `router-id` is set |
| Ze, the bridge | `familyNextHop`, `internal/exabgp/bridge/bridge_attribute.go` | Passes the word `self` on |
| Ze, the engine | `Peer.resolveNextHopIntent`, `internal/component/bgp/reactor/peer.go` | Resolves `self` to the address of the session. An IPv6 one is refused, or sent as an IPv6 next hop when the peer negotiated Extended Next Hop |
| Ze, the migration | `writeOutRouterIDNextHop`, `internal/exabgp/migration/migrate_next_hop_self.go` | Writes the `router-id` into each configured route, so only the API half is missing |

To be designed: the bridge translates a line once for every neighbor it
selects, while the session family and the `router-id` belong to each neighbor.
A line that selects an IPv4 and an IPv6 neighbor needs two next hops and one
answer to the script. The change stays in the bridge, so `self` keeps its
meaning in Ze's own API. `docs/architecture/exabgp-bridge.md` sets two limits
on splitting a line:

- A translator with no peers sends to every peer (`send bgp *`), so the bridge
  has no list of neighbors to split the line over ("A line that names no
  neighbor goes to the peers that feed the script").
- A script is owed one answer for each line it wrote, after the flush of every
  selector the line reached ("A route is acked after its flush").

Open: this part (AC-12) has no design yet. The design judge has not judged it
and Thomas has not approved it, so this spec stays in `design`. Its wiring row,
its interop evidence and its implementation step come with the design.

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

- [ ] `ai/doors/config-yang.md` - the config and YANG boundaries
  → Constraint: config text changes through a parsed tree or `set` lines only, so the parsers are the one place a written name meets the schema.
  → Constraint: the schema is spread across components, and several modules may contribute to one top-level section.
- [ ] `ai/rules/config.md`
  → Constraint: "An unknown key MUST fail at every level with the closest valid key suggested, and MUST NOT be ignored."
- [ ] `docs/architecture/config/syntax.md`, "Unknown keys"
  → Decision: every unknown-key refusal names the closest key valid at that position, with the distance `suggest.Command` uses; a retired keyword gets its replacement, and a name close to no key gets no hint.
- [ ] `docs/exabgp/exabgp-migration.md`, "Config Migration"
  → Constraint: a node `ze exabgp migrate` cannot translate is refused, never dropped in silence. The flex named-block arm breaks this today.
- [ ] `ai/META-DECISIONS-SITUATIONAL.md`, "ExaBGP compatibility"
  → Constraint: ExaBGP compatibility lives only in the bridge and the migration. Refusing a field the migration schema does not hold is not Ze being stricter than ExaBGP about a config ExaBGP accepts: it is the migration saying it cannot translate what it read.
- [ ] `ai/rules/no-layering.md`
  → Constraint: the dead reader is deleted, not wired beside the live load.

## Current Behavior

**Source files read:**
- [ ] `internal/component/config/parser.go` - `parseBody` refuses an unknown keyword at the root and at a `ParseAt` context with `KeywordHint`; `parseContainer` refuses an unknown field with a relocated, retired, misplaced or closest-key hint, unless the container is `AllowUnknown` (then `parseUnknownField` stores `key value;`) or the parse is a first pass skipping outside its projection (`SkipUnknownRoots`). `Parser.Warnings` answers the warnings of the last parse.
- [ ] `internal/component/config/parser_list.go` - `parseListFieldBlock` refuses an unknown field of a list entry with the same hints.
- [ ] `internal/component/config/parser_freeform.go` - `parseFlex` (block with no name) and the block arm of `parseInlineList` refuse an unknown field with no hint. `parseFlexValue` (named block) warns and skips. The one-line arm of `parseInlineList` validates an attribute only when the node declares it and stores it either way. `parseFreeform` stores every statement by design and warns when it skips a nested block.
- [ ] `internal/component/config/setparser.go` - `SetParser.unknownField` refuses with `unknownFieldHint`. In pre-migration mode (`SetPreMigration`) an unknown field is skipped and recorded.
- [ ] `internal/component/config/loader.go` - `parseTreeWithYANG` parses the daemon's config with the file parser or `parseSetConfig`. `parseSetConfig` uses the pre-migration parse only after the strict parse refused, to name every unknown field in one refusal, and never returns its tree.
- [ ] `internal/component/config/retired.go` - `UnknownKeywordHint` answers a retired keyword's replacement, else the closest name, else nothing.
- [ ] `internal/component/config/compiled_out_root.go` - `KeywordHint` adds the build tag of a compiled-out plugin's root before falling back to `UnknownKeywordHint`.
- [ ] `internal/component/config/cli/cmd_validate.go` - `ze config validate` parses with `ParseDiagnostics` or `ParseSetDiagnostics` and prints parser warnings only when the parse had no error.
- [ ] `internal/component/config/yang/validator.go` - `walkTree` skips a data key the walked module does not declare, with a comment that says the config reader handles it. `ValidateTreeAllModules` walks each module that declares the section. `ValidateContainer`, `validateContainerEntry` and `applyContainerCustomValidators` are reached only from the dead reader.
- [ ] `internal/component/config/validate_sections.go` - `ValidateCustomSections` is the live walk; it calls `ValidateTreeAllModules`.
- [ ] `internal/component/config/reader.go` - a block reader with its own tokenizer and set-parser front ends, a handler map and a block diff. `newReader` has no production caller.
- [ ] `internal/component/hub/yang/ze-hub-conf.yang` - the two containers marked `ze:allow-unknown-fields` (per-subsystem log levels and syslog facilities).
- [ ] `internal/component/cli/editor_draft.go` - `parseConfigLenient` opens a draft the strict parse refused, with unknown fields skipped, so the editor can show a tree.
- [ ] `internal/exabgp/migration/schema.go` - `ParseExaBGPConfig` parses with the migration schema and answers the tree and the error; the warnings are not read.
- [ ] `internal/exabgp/migration/yang/exabgp.yang` - the only module that uses `ze:syntax` flex, inline-list and freeform. A search of every other `.yang` file in the tree finds only `ze:syntax "bracket"`.
- [ ] `internal/exabgp/migration/migrate_ledger.go` - `consumptionLedger.check` refuses the first node of the parsed tree no translator consumed.
- [ ] `internal/plugins/exabgp/migration_bytes.go` - `migrationConfigBytes` prints the converter's warnings as diagnostic lines, for the local command and the daemon route.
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
| The bridge's next hop of the other address family | `internal/exabgp/bridge/bridge_attribute.go`, `familyNextHop` | Maps an IPv4 next hop of an IPv6 route into IPv6, and passes every other value on, `self` included | Extends: `self` on an IPv4 route to an IPv6 neighbor becomes the neighbor's `router-id`. How is to be designed (AC-12) |
| The migration's `router-id` next hop | `internal/exabgp/migration/migrate_next_hop_self.go`, `writeOutRouterIDNextHop` | Writes the `router-id` as the next hop of a configured IPv4 route with `next-hop self` on an IPv6 neighbor | Does not change: the bridge gives an API route the same next hop |

## Design documents

Four rows say something about this change: the door's rule on messages, the door's rule on how config text changes, the page that states the unknown-key rule, and the page that says the migration never drops a node in silence. The decision rows of the derived pages decide subjects this change does not reach, and each of those rows says in a few words why the change stays clear of what the row forbids.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "**Every message a user sees names the problem, why, and the exact fix**" | agrees | Each new refusal names the line, the node, the unknown name and the closest key (AC-1 to AC-3). |
| `docs/architecture/config/syntax.md` | Unknown keys | the section this design relies on | "the closest key valid at that position" | agrees | The flex and inline-list refusals join the rule the section states for every other refusal; the section is extended to name them (AC-10). |
| `docs/exabgp/exabgp-migration.md` | Config Migration | the section this design relies on | "for is **refused** rather than dropped silently" | agrees | The named flex block is the one place a field is dropped before the ledger sees it; refusing it at the parse makes the sentence true (AC-1). |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "Repeated members of a leaf-list are values, not entries, and keep their own rule" | agrees | No list key and no entry rule is touched. An inline list whose entries differ in `path-information` keeps its entries; only an attribute name the node does not declare is refused. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "The short form at the edge of the tree is a screen display only" | agrees | No printer changes, and the parser accepts both forms as before. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "A list the printer groups into one multi-entry block" | agrees | Grouped lists and their one-line form are not touched; an inline list of the migration schema is not a grouped list of the printer. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "is not shown in the view under that context's path" | agrees | Where a hint is drawn is unchanged; the new refusals are parse errors with a line. |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "use/store the hash of the yang we pre-compiled" | agrees | A YANG input changes only if the migration schema gains a node under R-1, and then through the normal regeneration, so no stale compiled schema is used. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated YANG file is added to Git. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "follow shell key conventions" | agrees | No key binding is touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "The pipe wins" | agrees | No command or pipe is added or changed. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "A pipe operation works on the answer of the command before it" | agrees | No pipe operation is touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "reserve storage for its restart marker before it is needed" | agrees | The restart marker is not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "renders its scalar key-value block above" | agrees | No renderer is touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "are declared command-owned pipe operations" | agrees | No BGP peer view is touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/config` | "no `request interface` command" | agrees | No command is added. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for `internal/component/config` | "Every engine operation names the message it carries" | agrees | No engine operation is added. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for `internal/component/config` | "never drops events on queue overflow" | agrees | Event delivery is not touched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for `internal/component/config` | "is dropped when it fails, and ze starts without it" | agrees | Plugin boot is not touched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for `internal/component/config` | "mints one internal, non-wire boolean grant" | agrees | No grant is touched. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived for `internal/component/config` | "starts each declared external program in query mode" | agrees | Offline validation still joins a declared external plugin's schema first; a flex or inline-list node that schema declares is then parsed by the same rule offline and in the daemon. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "it keeps the line intact and places an inline `# implied: ...` comment" | agrees | The implied display is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "Everything on the bus is a participant named by its configuration path" | agrees | Bus participants are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "replaces the destinations its messages have by registration" | agrees | What a written `send > to` list means is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "limits who may address a participant" | agrees | The meaning of an absent or empty list is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "A send and a receive allow-list of message names" | agrees | The allow-lists are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "compile into one filter per participant" | agrees | Filter compilation is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "The bus does not arbitrate between participants" | agrees | No arbitration is added. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "One display shows every registered default beside what the operator wrote" | agrees | The display is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "Keep allowing plaintext gNMI on loopback" | agrees | Listener TLS rules are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "is controlled on the bus only, never on a BGP peer" | agrees | No RIB distribution setting is added anywhere, and the lines the migration writes for it are unchanged. |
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
| `docs/architecture/config/system-update.md` | Design decisions | derived for `internal/component/config` | "is named by calendar version with a two-digit year" | agrees | Release naming is not touched. |
| `docs/architecture/appliance/self-update.md` | Design decisions | derived for `internal/component/config` | "The automatic update is for Linux only" | agrees | Self-update is not touched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived for `internal/exabgp/migration` | "answers a route refresh the way ExaBGP does" | agrees | Route refresh is not touched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived for `internal/exabgp/migration` | "Use the 5.0 format for API 4 neighbor inspection" | agrees | Neighbor inspection is not touched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived for `internal/exabgp/migration` | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | No config root and no runner is added; the endpoints the migration writes are unchanged. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived for `internal/exabgp/migration` | "The routes of a migrated ExaBGP script skip the RIB" | agrees | The `rib` lines the migration writes are unchanged: the text it produces for a config it accepts is the text it produces today. AC-12 changes the next hop the bridge writes for `self`, not the rail the route takes. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived for `internal/exabgp/migration` | "request `base64` (`plugin.FormatBase64`) UPDATE delivery" | agrees | The wrapper's transport is not touched. |
| `docs/architecture/update-building.md` | Design decisions | derived for `internal/exabgp/migration` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | The opt-in the migration writes is unchanged. |
| `docs/architecture/update-building.md` | Design decisions | derived for `internal/exabgp/migration` | "is a same-session write that carries the stored sent receipt and no replay marker" | agrees | Rebuild and replay are not touched. |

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
| Config text to tree | `Parser.Parse`, `Parser.ParseAt`, `SetParser.Parse` | No |
| ExaBGP text to tree | `ParseExaBGPConfig`, which gains the warnings in its answer | No |
| Tree to validator | `Tree.ToMap` into `ValidateTreeAllModules` | No |

### Integration Points
- `parseFlexValue` and `parseInlineList`: the two arms that gain the refusal.
- `UnknownKeywordHint` over the node's own children: the hint.
- `migrationConfigBytes`: the one production caller of `ParseExaBGPConfig`, which prints the warnings as it prints the converter's.

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | Every writer of an operator's config tree resolves each name through the schema first, so a tree that parsed holds no undeclared key outside an `AllowUnknown` container and a freeform node | The file, set and set-meta parsers were read; the editor's and the web editor's own writers were not | `TestUnknownKeyRefusedOnEveryParsePath`. If a writer stores a name the schema does not hold, the fix is in that writer, under this spec | unvalidated |
| A-2 | A flex node and an inline-list node list their children, so the hint can be computed from the node | `FlexNode` is walked as a child provider by the editor; `InlineListNode` was not checked | `TestFlexAndInlineRefusalsNameClosestKey` | unvalidated |
| A-3 | No module Ze ships uses flex, inline-list or freeform syntax, so no Ze config changes verdict | The search recorded under Current Behavior: every `ze:syntax` outside `exabgp.yang` is `bracket` | The scoped tests of `internal/component/config` and the `parse` suite stay green | unvalidated |
| A-4 | An undeclared attribute of a one-line route is refused today by the consumption ledger after the parse, with no closest key | Inferred from `consumptionLedger.check`; the route translators were not read | Not relied on: the parser refusal holds whatever the ledger does | unvalidated |
| R-1 | An ExaBGP config the repository carries writes, in a named flex block or a one-line route, an attribute `exabgp.yang` does not declare, and migrates today only because nothing asked the schema | A new refusal in the tests of `internal/exabgp/migration` or the `exabgp-compat` suites | The migration schema gains the node, because the fixture is a config ExaBGP accepts, and the translator consumes it or the ledger refuses it by name. The commit body names each node | open |
| R-2 | Deleting the reader's tests removes the only test of a validator behavior | A validator function left with no test | The deletion is a test change `ze-test-judge` judges; a behavior of the live walk those tests alone proved is re-proven through `ValidateTreeAllModules` first | open |
| R-3 | A plugin outside the repository whose module uses a flex or inline-list node ships a config that relied on the drop | A load refusal naming the field | Intended: the field was never delivered to the plugin. The refusal names the line and the closest key | open |
| R-4 | The hint offers Ze's retired-keyword replacement inside an ExaBGP file | A `write ... instead` sentence in a migration refusal | The container arm already gives the same hint under the migration schema; the hint function stays one for every arm, and a wrong sentence found by the tests is fixed in the hint | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze exabgp migrate <file>` with an unknown field in a named `vpls` block | → | `parseFlexValue`, through `ParseExaBGPConfig` | `test/parse/cli-exabgp-migrate-unknown-field-refused.ci` |
| `ze exabgp migrate <file>` with an undeclared attribute on a one-line `route` | → | `parseInlineList`, one-line arm | `TestParseExaBGPConfigRefusesUndeclaredRouteAttribute` |
| `ze exabgp migrate <file>` with a nested block in a freeform node | → | `Parser.Warnings`, through `migrationConfigBytes` | `TestMigrationConfigBytesPrintsParserWarnings` |
| `ze config validate <file>` with an unknown key in a container | → | `parseContainer` | `test/parse/l2tp-unknown-field.ci` (exists) |
| Daemon load of a set-format file with an unknown key | → | `parseSetConfig` | `TestSetFormatRejectsUnknownFieldFailClosed` (exists) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | An ExaBGP config whose named flex block holds a field the node does not declare (`vpls site5 { endpint 5; base 10732; }`) | `ze exabgp migrate` exits non-zero and prints no converted text. The message names the line, the block, the field and the closest key (`endpoint`). Permitted survivor: the same block with every field declared, which migrates to the text it produces today, because only a name the schema lacks is judged. |
| AC-2 | A one-line inline-list entry with an attribute the node does not declare (`route 10.0.0.0/24 next-hop 192.0.2.1 bogus 5;`) | Refused at parse with the line, the list, the attribute and the closest key when one is close. Permitted survivor: every attribute the node declares, in any order, a flag with no value included, because the schema declares them. |
| AC-3 | An unknown field in a flex block with no name, and in the block form of an inline-list entry | The refusal that exists today also names the closest key. Permitted survivor: a name close to no declared key keeps the refusal with no hint, the rule `docs/architecture/config/syntax.md` states for every unknown key. |
| AC-4 | An unknown key written at each place a Ze config is parsed: the root of a file, a container, a list entry, a fragment loaded at an editor context, a set line, a set-meta line | Each is refused with the line and the closest key, and no tree is answered as the operator's config. Permitted survivors: the first-pass parse, the pre-migration parse and the editor's lenient open, which skip by design and whose trees are never loaded, saved or validated. |
| AC-5 | A container marked `ze:allow-unknown-fields` holding a key no module declares (`environment { log { bgp.routes debug; } }`) | Parses, validates and loads, and the key is in the tree. The same key in a container without the mark is refused. Permitted survivor: only a container that carries the mark. |
| AC-6 | A section two modules contribute to, holding valid keys of both | `ValidateTreeAllModules` reports no finding for a key because the other module declares it, and still reports a bad value under either module's key once. Permitted survivor: a key some loaded module declares at that position; a key no module declares cannot be in the tree (AC-4). |
| AC-7 | A freeform node holding a nested block, in an ExaBGP config | `ze exabgp migrate` prints the parser's warning naming the line and the node, beside the converter's own warnings, on the local command and through the daemon. Permitted survivor: a freeform block with no nested block prints no warning. |
| AC-8 | The source tree after the change | The block reader, `Validator.ValidateContainer` and the two functions only it reached are gone with their tests, and the scoped tests of `internal/component/config` and `internal/component/config/yang` pass. Permitted survivor: every validator entry point a production caller reaches. |
| AC-9 | A reader of `walkTree` and of the claim gate's package comment | Each comment names the parser as the place an unknown key is refused, and `walkTree`'s says why the walk skips a key its module does not declare. Neither names a function that no longer exists. |
| AC-10 | `docs/architecture/config/syntax.md`, "Unknown keys"; `docs/exabgp/exabgp-migration.md`, "Config Migration"; `docs/architecture/config/yang-config-design.md` | The first states the rule for flex and inline-list nodes; the second states that an unknown field is refused at the parse and that parser warnings are printed; the third no longer points at a config reader. |
| AC-11 | An ExaBGP 4.2, 5.0 or 6.0 config using a neighbor option from the table in the Task | An option with a Ze setting migrates to that setting, and `ze config validate` accepts the result. An option Ze cannot reproduce is refused by name, saying that ExaBGP has it and Ze does not, and what to do; it is never called an unknown field. A value that asks for nothing (`rate-limit 0`) is accepted. A neighbor with no `local-address` migrates with `connection local ip auto`. Permitted survivor: a name no ExaBGP release has is refused as unknown, with the closest key. |
| AC-12 | An ExaBGP script announces an IPv4 route with `next-hop self`, to one IPv6 neighbor, and in a line that selects an IPv4 and an IPv6 neighbor | The IPv6 neighbor receives the route with the `router-id` as its next hop, whether or not it negotiated Extended Next Hop. The IPv4 neighbor receives it with the session's local address. The script is answered once, with success. Permitted survivors: an IPv6 route with `next-hop self` on an IPv4 session is still answered an error, because ExaBGP answers one; a `next-hop self` in Ze's own API still names the session address. |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestFlexNamedBlockRefusesUnknownField` (`internal/component/config`) | A named flex block with an undeclared field is an unknown-node refusal naming line, block and field, and adds no warning. Red today: the parse succeeds | |
| `TestInlineListOneLineRefusesUndeclaredAttribute` (`internal/component/config`) | AC-2 on a hand-built schema, and a declared flag attribute still parses. Red today | |
| `TestFlexAndInlineRefusalsNameClosestKey` (`internal/component/config`) | AC-3, both block forms, with and without a close key. Red today | |
| `TestUnknownKeyRefusedOnEveryParsePath` (`internal/component/config`) | AC-4, one row per parse path. Proof of the guard A-1 rests on | |
| `TestAllowUnknownContainerKeepsArbitraryKey` (`internal/component/config`) | AC-5, both sides | |
| `TestWalkSkipsKeyOfAnotherModuleAndJudgesItsOwn` (`internal/component/config/yang`) | AC-6 | |
| `TestParseExaBGPConfigRefusesUnknownFieldInNamedBlock` (`internal/exabgp/migration`) | AC-1 through the migration schema | |
| `TestParseExaBGPConfigRefusesUndeclaredRouteAttribute` (`internal/exabgp/migration`) | AC-2 through the migration schema | |
| `TestMigrateNamedVPLSBlockKeepsEveryField` (`internal/exabgp/migration`) | The survivor of AC-1: each field of the named block of `test/exabgp-compat/etc/conf-l2vpn.conf` is in the migrated text | |
| `TestMigrationConfigBytesPrintsParserWarnings` (`internal/plugins/exabgp`) | AC-7. Red today | |
| `TestMigrateEveryNeighborOption` (`internal/exabgp/migration`) | AC-11, one row per option of the table in the Task: the migrated setting, or the refusal that names the option. Red today: each option the schema lacks is called an unknown field | |
| `TestAnnounceSelfToIPv6NeighborSendsRouterID` (`internal/exabgp/bridge`) | AC-12, one row for each neighbor selection it names. Red today: the line reaches the engine with the word `self` | |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `cli-exabgp-migrate-unknown-field-refused` | `test/parse/cli-exabgp-migrate-unknown-field-refused.ci` | An operator migrates an ExaBGP file with a misspelled field in a named block, reads which line, which block and which key was meant, corrects it, and the file migrates | |

## Subsystems changed
- `internal/component/config` - the named flex block and the one-line inline-list entry refuse an undeclared name; the flex and inline-list refusals carry the closest key; the block reader and its tests are removed.
- `internal/component/config/yang` - the validator entry point only the block reader used is removed; the walk's comment names its guard.
- `internal/exabgp/migration` - the parse answers the parser's warnings; the migration schema gains any node R-1 finds; the migration schema declares every neighbor option of ExaBGP 4.2, 5.0 and 6.0, and the translator converts it or refuses it by name; tests.
- `internal/exabgp/bridge` - an API route with `next-hop self` is sent to an IPv6 neighbor with its `router-id`; tests.
- `internal/plugins/exabgp` - the migration command prints the parser's warnings.
- `internal/le/config/claims` - the package comment only.
- `test/parse` - the functional test.

### Integration Checklist
- [ ] YANG schema: N-A, no Ze node is added; the migration schema gains a node only under R-1 and AC-11. CLI grammar: N-A, no command or flag changes. Runtime dependency and its check: N-A, none is added and no new log line; the refusals are parse errors on paths that already report. Functional test: `cli-exabgp-migrate-unknown-field-refused`.

### Documentation Update Checklist
- [ ] `docs/architecture/config/syntax.md`, "Unknown keys": add the flex and inline-list forms. `docs/exabgp/exabgp-migration.md`, "Config Migration": the parse refuses an unknown field, and parser warnings are printed. `docs/architecture/config/yang-config-design.md`: the opening note that points at a config reader. Each in the phase that changes the code. `./le spec citation anchors spec plan/release/fixes/spec-config-verify-rejects-unknown-keys.md` names the anchored claims, the removed reader's included.
- [ ] `docs/exabgp/exabgp-migration.md`, "next-hop self for an IPv4 route on an IPv6 neighbor": drop the advice to edit the script. `docs/architecture/exabgp-bridge.md`, the next-hop table: add the IPv4 route with `self` on an IPv6 session.

## Design presentation

### What changes
- A misspelled field in a named block or a one-line route of an ExaBGP config is refused by `ze exabgp migrate` with the closest key. Today the named-block field is dropped with no message, and the migrated config is missing it.
- The same two node kinds refuse an undeclared name under any schema, so a plugin's module that uses them gets the rule every other node already has.
- The unused second config reader is deleted.

### Before and after
- **Before:** an ExaBGP file holds `vpls site5 { endpint 5; base 10732; }`. `ze exabgp migrate` exits 0 and writes a VPLS route with no endpoint. Nothing is printed about `endpint`.
- **After:** the same command exits non-zero and says, in substance: line 3, unknown field in vpls site5: endpint (did you mean endpoint?). With the word corrected, the output is what it is today.
- **Before:** `route 10.0.0.0/24 next-hop 192.0.2.1 bogus 5;` is parsed and `bogus` is stored.
- **After:** it is refused at that line as an unknown field of `route`.
- **Unchanged:** `environment { log { bgp.routes debug; } }` loads; a Ze config with a mistyped key is refused as today (`unknown field in bgp: router-idd (did you mean router-id?)`).

### Alternatives set aside
- Refuse in the validation walk, where the skeleton pointed. The walk visits one module at a time, so it would need the union of every contributing module at each level, and it reads only the sections the load walks. It would be a second guard for a tree the parsers cannot produce, and it would never see the flex field, which is dropped before any tree exists.
- Keep the warning and print it from every caller. Three callers print warnings today and two do not; a caller added later would drop it again, and a warning still lets a config load or migrate without what the operator wrote.
- Wire the block reader into the load. It would be a second route from text to validated data beside the provider's, with its own front ends and diff (`ai/rules/no-layering.md`).

### Documents departed from
none

### Choices for Thomas
none. AC-12 is open all the same: it is not designed, judged or approved (see the Task, "`next-hop self` from an API script on an IPv6 neighbor").

## Implementation Steps

1. **Phase: Parser arms** -- write `TestFlexNamedBlockRefusesUnknownField`, `TestInlineListOneLineRefusesUndeclaredAttribute` and `TestFlexAndInlineRefusalsNameClosestKey` red; make the two arms refuse and give the four flex and inline-list refusals the hint; green. Write the proof tests of AC-4, AC-5 and AC-6.
2. **Phase: Migration** -- write the three migration tests and `TestMigrationConfigBytesPrintsParserWarnings`; carry the warnings from the parse to the printed diagnostics; run the migration and `exabgp-compat` tests and add to the migration schema each node R-1 names. Promote the functional test through `/ze-test`.
3. **Phase: Dead route and words** -- have `ze-test-judge` judge the removal of the reader's tests (R-2); delete the reader and the validator functions only it reached; correct the two comments; update the three pages.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `guard-added-to-one-half-of-a-pair.md` | 2026-12-18 | the ExaBGP bridge passes `next-hop self` on for an IPv4 route to an IPv6 neighbor; the migration writes the router-id |

## Review Gate

| Run | Scope | Lenses | BLOCKER | ISSUE | NOTE | Verdict |
|-----|-------|--------|---------|-------|------|---------|

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path ./internal/component/config/`, `./le test unit pkg path ./internal/component/config/yang/`, `./le test unit pkg path ./internal/exabgp/migration/`, `./le test unit pkg path ./internal/exabgp/bridge/`, `./le test unit pkg path ./internal/plugins/exabgp/` and the changed-code lint of each
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove <spec-path>`)
