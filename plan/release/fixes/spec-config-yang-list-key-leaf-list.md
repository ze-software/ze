# Spec: Config lists carry a key and leaf-lists carry unique values and every default

| Field | Value |
|-------|-------|
| Status | design |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | Required correctness of shipped configuration, routing or forwarding behavior; existing partial implementations and remaining proof are retained. |
| Scope | config |
| Depends | `plan/release/fixes/spec-validation-walks-every-schema-section.md` (the walk that carries this check reaches every top-level section only once that spec lands; until then `bgp` and every section outside `validatedSections` is a section this check does not see) |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Owner decisions (2026-11-24)

| Requirement | Decision |
|-------------|----------|
| `RFC7950-7.7-1` (duplicate leaf-list values) | Keep in v1.0 release fixes: refuse duplicate leaf-list values at validate and commit. |
| `RFC7950-7.7.2-1` (multi-default leaf-lists) and `RFC7950-7.8.2-1` (keyless config lists) | Move both remaining RFC 7950 loader rows to `plan/post-release/` so this release-fix spec covers leaf-list uniqueness only. |

## Task

A leaf-list in Ze's configuration can hold the same value twice, and no check
refuses it. RFC 7950 Section 7.7 says: "In configuration data, the values in a
leaf-list MUST be unique." Thomas ruled on 2026-11-24 that Ze refuses a
duplicate leaf-list value at validate and at commit, and that this spec covers
that one rule.

Two things are wrong at HEAD.

1. The validator never compares the members of a leaf-list. The leaf-list
   branch of `(*Validator).walkTree` (`internal/component/config/yang/validator.go`)
   checks the count (`checkCardinality`) and each member's type, and nothing
   else. Three tree writers store the members exactly as they are given:
   `Tree.SetSlice`, `Tree.SetLeafListMembers` and `Tree.SetMemberStates`
   (`internal/component/config/tree.go`). The set parser, the set-meta parser,
   the editor and the web editor call them, so a whole-list write that names a
   value twice stores it twice, and the config loads.
2. The file parser hides the duplicate instead of refusing it.
   `storeBracketLeafList` and its value-or-array sibling in
   `internal/component/config/parser_list.go` call `Tree.AppendSlice`, whose
   body `appendMembersLocked` skips a value the leaf-list already holds. A
   file that writes `member [ eth0 eth0 ];` loads as one `eth0` with no
   message, so `ze config validate` accepts a text the owner decision refuses.
   The skip compares the written text, so two spellings of one value
   (`+7` and `7` in an unsigned leaf-list) are both stored.

The fix is one rule in one place: the validator refuses a leaf-list that holds
one value twice, compared in canonical form. The file parser stops dropping
the repeat, so the rule sees it.

A leaf-list marked `ze:ordered` is a sequence, not a set: an AS path prepend
writes one AS several times and an MPLS label stack may repeat a label
(`Tree.AppendSequence`). That is an extension Ze declares in its own extension
module, the operator selects it by using such a leaf-list, and it keeps its
repeats.

Each row below is a MUST of RFC 7950 that `standards/rfc/short/rfc7950.md`
carries as `{gap}` naming this spec.

| Id | RFC text | Producer or absence | Owner |
|----|----------|---------------------|-------|
| RFC7950-7.7-1 | "In configuration data, the values in a leaf-list MUST be unique." (Section 7.7) | `(*Validator).walkTree`, leaf-list branch: no comparison of members | This spec |
| RFC7950-7.7-1 | "The definitions of the default values MUST NOT be marked with an "if-feature" statement." (Section 7.7) | Ze accepts no `if-feature` | `plan/post-release/features/spec-config-yang-if-feature.md` |
| RFC7950-7.7-1 | "Conceptually, the values in the data tree MUST be in the canonical form (see Section 9.1)." (Section 7.7) | The comparison this spec adds uses the canonical form (`canonicalValue`); the stored text is not rewritten | This spec, for the comparison only |
| RFC7950-7.7.2-1 | Default values of a leaf-list (Section 7.7.2) | The leaf-list branch of the schema build reads no default | Moved by the owner decision above; see Work Not Done |
| RFC7950-7.8.2-1 | A configuration list carries a key (Section 7.8.2) | The schema build tolerates a keyless list: `list update` in `internal/component/bgp/yang/ze-bgp-conf.yang` declares no key and labels its entries with a `ze:display-key` leaf | Moved by the owner decision above; see Work Not Done |

## Required Reading

- [ ] `ai/doors/config-yang.md` - the config and YANG boundaries
  → Constraint: `ze config validate`, the daemon load and the editor commit all judge a config through `config.ValidateCustomSections`; a rule that lives only in a parser is not seen by the editor's whole-list writers.
  → Constraint: the walk checks only the sections in `validatedSections` until `spec-validation-walks-every-schema-section` lands ("A `ze:validate` can be declared and never run").
- [ ] `docs/architecture/config/yang-config-design.md` - the validation layers and where a validator runs
  → Decision: schema constraints (type, range, cardinality) are checked by the YANG validator walk, not by each parser.
- [ ] `docs/architecture/config/syntax.md`, `## Design decisions`, row of 2026-12-05
  → Constraint: repeated members of a leaf-list are values and keep a rule of their own, apart from the rule on list entries that share a key. This spec states that rule.
- [ ] `standards/rfc/short/rfc7950.md`, and `standards/rfc/full/rfc7950.txt` at Sections 7.7 and 9.1
  → Constraint: uniqueness binds configuration data; canonical form is the form two values are compared in.
- [ ] `ai/rules/rfc-compliance.md`
  → Constraint: the default path (a leaf-list with no `ze:ordered`) complies; the `ze:ordered` extension stays and is described as an extension.

## Current Behavior

**Source files read:**
- [ ] `internal/component/config/yang/validator.go` - the leaf-list branch of `walkTree` reads the members with `leafListItems`, checks `checkCardinality`, then each member with `validateEntry` and `applyCustomValidators`. No member is compared with another.
- [ ] `internal/component/config/yang/validator_instance.go` - `canonicalValue` answers the form two values of a type are compared in ("+1", "01" and "1" agree for an integer, "1.50" and "1.5" for a decimal64); `sameValue` compares through it. Used today by the leafref and list-key comparisons.
- [ ] `internal/component/config/tree.go` - `appendMembersLocked` skips a value already held when `dedup` is true (`AppendSlice`) and keeps every value when false (`AppendSequence`). `SetSlice` stores a clone of the items it is given. `AddMultiValueMember` returns without writing when the leaf-list already holds the value.
- [ ] `internal/component/config/parser_list.go` - `storeBracketLeafList` and the value-or-array sibling validate the members, normalize them (`normalizeLeafListMembers`), then call `AppendSequence` for an `Ordered` node and `AppendSlice` otherwise. A search of `internal/component/config`, `internal/component/cli` and `internal/component/web` finds no other caller of `AppendSlice`.
- [ ] `internal/component/config/setparser.go` - `storeValueOrArrayMembers` calls `AppendSequence` for an ordered node and otherwise adds each item with `Tree.AddMultiValueMember`; `storeWholeLeafListNop` calls `SetLeafListMembers` for an ordered node.
- [ ] `internal/component/config/validate_sections.go` - `ValidateCustomSections` runs `ValidateTreeAllModules` over each section of `validatedSections`, then the mandatory and reference walks. `refuseInvalidCustomSections` turns the findings into the load's refusal.
- [ ] `internal/component/config/cli/cmd_validate.go` - `ze config validate` calls `config.ValidateCustomSections` and prints each finding.
- [ ] `internal/component/cli/validator.go` - `(*ConfigValidator).sectionErrors`, the editor's commit check, calls `config.ValidateCustomSections`.
- [ ] `internal/component/config/yang_schema.go` - `getOrderedExtension` reads `ze:ordered` from a schema node and documents the sequence leaf-list.
- [ ] `internal/component/bgp/yang/ze-bgp-conf.yang` - `list update` carries no key; its `name` leaf is marked `ze:display-key`. Read only to place RFC7950-7.8.2-1, which this spec does not change.

**Behavior to preserve:**
- A `ze:ordered` leaf-list keeps every repeat, in order, on every path.
- `set <path> <member>` naming a member the leaf-list already holds leaves the leaf-list unchanged and is not an error: it writes a value the data already has.
- Member order, per-member deactivation markers and the mirror value of a leaf-list are untouched.
- Every other check of the leaf-list branch (cardinality, member type, `ze:validate`) reports as it does today.
- The new finding is a section finding like a type or cardinality finding: validate, reload, commit and daemon start each treat it as they treat those today. Nothing about what a start keeps or leaves out changes.

**Behavior to change:**
- A non-ordered leaf-list that holds one value twice is refused by the validator, on every path that validates.
- The file parser no longer drops a repeated member: it stores what the file wrote, and the validator refuses it.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The validator's leaf-list branch | `internal/component/config/yang/validator.go`, `(*Validator).walkTree` | Checks the member count and each member's type and `ze:validate` | Extends: the uniqueness check is one more check of the same branch, reporting through the same error list |
| Canonical comparison | `internal/component/config/yang/validator_instance.go`, `canonicalValue` and `sameValue` | Compares a leafref value and a list key in canonical form | Extends: the leaf-list members are compared with the same function, so `+7` and `7` are one value here as they are for a key |
| The section walk | `internal/component/config/validate_sections.go`, `ValidateCustomSections` | Carries every validator finding to `ze config validate`, the load and the editor commit | Does not change: the new finding travels the route every validator finding takes |
| Set semantics in the file parser | `internal/component/config/tree.go`, `AppendSlice` and `appendMembersLocked` | Skips a value the leaf-list already holds, by text | Replaces: the skip hides the duplicate the owner decision refuses and misses two spellings of one value. The accumulating write keeps what was written; the `dedup` argument and the skip are deleted, not kept beside the new check |
| The sequence leaf-list | `internal/component/config/yang_schema.go`, `getOrderedExtension`; `Tree.AppendSequence` | Keeps repeats where a repeat is data (AS path prepend, label stack) | Does not apply the new check: the extension is the declared exception and stays |
| Member add in the set parser | `internal/component/config/tree.go`, `AddMultiValueMember` | Adds a named member only when the leaf-list does not hold it | Does not change: naming a held member writes nothing, which is the preserved `set` behavior |

## Design documents

Seventy-two decision rows sit on the pages derived for `internal/component/config`, `internal/component/cli` and `test/parse`. Two say something about a leaf-list or about how a refusal is carried; the others decide subjects this change does not reach, and each of those rows says in a few words why the change stays clear of what the row forbids.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "**Every message a user sees names the problem, why, and the exact fix**" | agrees | The refusal names the leaf-list path, the repeated value, the RFC rule and the fix (AC-1). |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "Repeated members of a leaf-list are values, not entries, and keep their own rule" | agrees | This spec is that rule: a repeated member is judged as a value, by uniqueness in canonical form, and no list entry or key is touched. The lists that keep several entries under one key are not leaf-lists and are not judged here. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "The short form at the edge of the tree is a screen display only" | agrees | No printer changes: a leaf-list prints as it does today in every form. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "A list the printer groups into one multi-entry block" | agrees | Grouped lists and their one-line form are not touched; a leaf-list is not a grouped list. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "is not shown in the view under that context's path" | agrees | The finding is reported on the leaf-list's own line through the existing hint route; where a hint is drawn is unchanged. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | Member-at-a-time editing stays: `set` of a new member adds it, `set` of a held member writes nothing, `delete` and `insert` are unchanged. Only a whole-list write that names one value twice is refused at commit. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "The configuration of one service never makes `ze start` exit or refuse to start" | agrees | The new finding is one more section finding. What a start does with a section finding (leave the service out, or hold the boot for an essential one) is decided by the existing start path and is not changed. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "is superseded for the start" | agrees | The data-plane mismatch verdict is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | Which services hold the boot is not touched; a duplicate in an essential service's section is refused as any other invalid value there is. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "ze keeps only the management plane running" | agrees | Plugin boot failure handling is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | The data-plane gate is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "by one verdict that is the same at each" | agrees | The data-plane verdict is not touched. The uniqueness finding is likewise one finding of one walk that validate, load and commit share. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "The VPP firewall verifier, not a YANG annotation" | agrees | No `ze:backend` annotation and no verifier is touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "Every data-plane selector names the plane it programs" | agrees | No selector value is touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No BGP session or filter configuration is touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "exposed in two authoring forms" | agrees | The policy statement and built-in chain references are not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "are BGP engine steps compiled into `policychain.Chain`" | agrees | The export chain's built-in steps are not touched. A filter list that is `ze:ordered` keeps its repeats; one that is not is judged like any leaf-list (R-4). |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "use standard last-write-wins folding" | agrees | Next-hop folding is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Next-hop address support is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | Route origination is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "is published through one queryable implied-filter seam" | agrees | Implied members are shown beside what the operator wrote and are not written into the leaf-list the validator reads. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "reaches the peers without the reactor lock `r.mu`" | agrees | The reactor is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "is reported for the affected peers" | agrees | Peer definition failures are not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Commit-time peer retry is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "flow through `locrib` and `sysrib` in the hybrid router model" | agrees | MPLS route installation is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config` | "use/store the hash of the yang we pre-compiled" | agrees | A YANG input changes only if a node gains `ze:ordered` under R-4, and then through the normal regeneration, so no stale compiled schema is used. |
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
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived for `internal/component/config` and `internal/component/cli` | "starts each declared external program in query mode" | agrees | Offline validation still joins a declared external plugin's schema first; a leaf-list that schema declares is then judged by the same rule. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "it keeps the line intact and places an inline `# implied: ...` comment" | agrees | The `\| implied` display is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "Everything on the bus is a participant named by its configuration path" | agrees | Bus participants are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "replaces the destinations its messages have by registration" | agrees | What a written `send > to` list means is not touched; if that list is a non-ordered leaf-list, naming one destination twice is refused, which changes no destination. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "limits who may address a participant" | agrees | The meaning of an absent or empty list is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "A send and a receive allow-list of message names" | agrees | Absent and empty keep their meanings; the bus still enforces the lists. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "compile into one filter per participant" | agrees | Filter compilation is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "The bus does not arbitrate between participants" | agrees | No arbitration is added. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "One display shows every registered default beside what the operator wrote" | agrees | The display is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "Keep allowing plaintext gNMI on loopback" | agrees | Listener TLS rules are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "is controlled on the bus only, never on a BGP peer" | agrees | No RIB distribution setting is added anywhere. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "refuse to start Looking Glass unless auth-mode" | agrees | Looking-glass authentication is not touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "Login form + session cookie" | agrees | No login surface is touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "Gate the JSON API under the same per-user authentication" | agrees | No API route is touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "Enforce each authenticated user's RBAC profile" | agrees | Authorization is not touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "is sent to the login page and returned to the page it asked for after login" | agrees | No redirect is touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "are both named `secret` on every surface" | agrees | No leaf is renamed. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | Looking-glass transport is not touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | The API's transport rule is not touched. |
| `docs/architecture/storage-backends.md` | Design decisions | derived for `internal/component/config` | "uses the active saved filter records in an existing backup" | agrees | Restore is not touched. A restored config that holds a duplicate is refused by the same walk a load runs. |
| `docs/architecture/storage-backends.md` | Design decisions | derived for `internal/component/config` | "stage the selected configuration with its filter inputs" | agrees | Restore staging is not touched. |
| `docs/architecture/storage-backends.md` | Design decisions | derived for `internal/component/config` | "Keep the BGP graceful-restart marker beside the database" | agrees | The marker is not touched. |
| `docs/architecture/fleet-config.md` | Design decisions | derived for `internal/component/config` | "installs it on the running listener at that reload" | agrees | Managed listener reload is not touched. |
| `docs/architecture/fleet-config.md` | Design decisions | derived for `internal/component/config` | "while it is offline, through the post-release fleet web surface" | agrees | Fleet device editing is not touched. |
| `docs/architecture/testing/interop.md` | Design decisions | derived for `test/parse` | "checks only the kernel capabilities it actually requires" | agrees | No interop suite is touched; the new functional test needs no kernel feature. |
| `docs/architecture/testing/interop.md` | Design decisions | derived for `test/parse` | "End the historical 4.2 api-flow comparison" | agrees | No historical fixture is touched. |
| `docs/architecture/testing/interop.md` | Design decisions | derived for `test/parse` | "Repair the scoped VPN helper startup race in spec #4" | agrees | That repair is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/config` | "The looking glass may serve plain HTTP" | agrees | Listener protocol choice is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/config` | "use the shared `listenerTLSMaterial` precedence" | agrees | Certificate selection is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/config` | "A certificate that cannot be presented never stops ze from starting" | agrees | Certificate handling at start is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/config` | "answers on every listener the operator configures, HTTP or HTTPS, and the people calling it choose which to use" | agrees | The API's transport is not touched. |
| `docs/architecture/route-selection.md` | Design decisions | derived for `internal/component/config` | "resolves next hops against directly connected networks" | agrees | Implied plugin loading is not touched. |
| `docs/architecture/fleet-alarms.md` | Design decisions | derived for `internal/component/config` | "After the configured offline grace period from declaration" | agrees | Fleet alarms are not touched. |
| `docs/architecture/config/system-update.md` | Design decisions | derived for `internal/component/config` | "is named by calendar version with a two-digit year" | agrees | Release naming is not touched. |
| `docs/architecture/appliance/self-update.md` | Design decisions | derived for `internal/component/config` | "The automatic update is for Linux only" | agrees | Self-update is not touched. |

## Data Flow

### Entry Point
- A config file read by `ze config validate`, by the daemon at start and on reload; a `set` line typed in the SSH editor or the web editor; a set or set-meta file replayed.

### Transformation Path
1. The parser of the format stores the leaf-list members in the tree, as written.
2. `ValidateCustomSections` lowers each walked section to a map and hands it to `ValidateTreeAllModules`.
3. `walkTree` reaches the leaf-list, reads its members, and, unless the schema node is `ze:ordered`, compares them in canonical form. A value met a second time adds one error for that value.
4. The caller prints the error (`ze config validate`), refuses the load, or refuses the commit.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Tree to validator | `Tree.ToMap` gives a leaf-list as a string or a string slice (`leafListItems`) | No |
| Validator to operator | `ValidationError` carried as `SectionValidationError` | No |

### Integration Points
- `(*Validator).walkTree` leaf-list branch: the new check sits beside `checkCardinality`.
- `canonicalValue`: the comparison form.
- The schema node's `ze:ordered` marker: the exemption.

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | A repeated `set` of one member stores it once on every set path, not only through `AddMultiValueMember` | `AddMultiValueMember` returns when the value is held (read); the editor's own member writers were not read | `TestSetOfHeldLeafListMemberWritesNothing`. If a writer stores the member twice, the fix is in that writer: a `set` of a held member must write nothing, because the preserve list says so | unvalidated |
| A-2 | The validator can read `ze:ordered` from the schema node it walks | `getOrderedExtension` reads it from the same compiled node | `TestOrderedLeafListKeepsRepeats` | unvalidated |
| A-3 | No path other than the two parser calls relies on `AppendSlice` dropping a repeat | The caller search recorded under Current Behavior | The scoped tests of `internal/component/config`; a merge of two blocks that relied on the skip shows as a new refusal in them | unvalidated |
| R-1 | A shipped config, a `.ci` body or a fixture writes one member twice and loads today | A refusal naming a leaf-list in the `parse`, `plugin`, `reload` or `editor` suites | Each such text is corrected in the same work (`ai/META-DECISIONS.md`, "Ze is pre-release": a change to a refusal converts every user of it) | open |
| R-2 | A merge of two blocks of one container joins two leaf-lists that share a member, and the join now holds it twice | A refusal on a config that writes one container in two blocks | The merge of leaf-list members is a set union by canonical form; AC-5 proves it | open |
| R-3 | The check reaches only the walked sections until the dependency lands | `validatedSections` | `Depends`; AC-6 is proven only after it | open |
| R-4 | A leaf-list whose repeats are data is not marked `ze:ordered` today and only worked because nothing refused it | A refusal on a list such as a filter chain or a prepend list in the scoped suites | The YANG node gains `ze:ordered`, which is what the extension is for, in the same work; the commit body names each node | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze config validate <file>` with a leaf-list written `[ a a ]` | → | `walkTree` leaf-list branch, through `ValidateCustomSections` | `test/parse/leaf-list-duplicate-refused.ci` |
| Editor commit after a whole-list `set` naming one value twice | → | the same branch, through `(*ConfigValidator).sectionErrors` | `TestEditorCommitRefusesDuplicateLeafListValue` |
| Config load of the same file | → | the same branch, through `refuseInvalidCustomSections` | `TestLoadRefusesDuplicateLeafListValue` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | A non-ordered leaf-list holding one value twice, in a walked section | `ze config validate` exits non-zero with one message per repeated value that names the leaf-list path, the value, RFC 7950 Section 7.7, and the fix. The same config with the repeat removed validates. Permitted survivor: a leaf-list whose values all differ, in any order and of any count the schema allows, because uniqueness is the only thing judged. |
| AC-2 | The same leaf-list holding two spellings of one value (`+7` and `7` under an unsigned type) | Refused as AC-1, the message quoting both spellings. Permitted survivor: two values that differ in canonical form (`7` and `70`), because they are two values. |
| AC-3 | A `ze:ordered` leaf-list holding one value several times (an AS path prepend) | Loads, validates, and keeps every repeat in order, in the file form and the set form. Every such list survives: the extension is the declared exception, and its other checks (type, cardinality) still apply. |
| AC-4 | The same duplicate reaching the tree by each writer: a file in the brace form, a set line with a bracket list, a set-meta file, an editor `set` of the whole list, the web editor's member write | Each is refused at validate or commit with the AC-1 message; none drops the repeat in silence. Permitted survivor: `set <path> <member>` naming a member already held, which leaves the leaf-list as it was and commits, because it adds no second value. |
| AC-5 | One container written in two blocks, each giving the same non-ordered leaf-list a member the other also gives | The merged leaf-list holds the member once and validates. Permitted survivor: this union only; a repeat inside one block is still refused. |
| AC-6 | A duplicate in a leaf-list under `bgp`, after `spec-validation-walks-every-schema-section` has landed | Refused as AC-1 at validate, load and editor commit. Permitted survivor: as AC-1 and AC-3. |
| AC-7 | `standards/rfc/short/rfc7950.md`, row RFC7950-7.7-1 | The uniqueness sentence carries a tagged test in both polarities with a discrimination record. The row states what is tested (uniqueness, compared in canonical form) and what is not (the `if-feature` sentence, owned by `plan/post-release/features/spec-config-yang-if-feature.md`), and no longer names a keyless list or defaults. |
| AC-8 | Every config, `.ci` body and fixture the repository carries | Each still loads, or was corrected because it wrote one member twice, or its YANG node gained `ze:ordered` because its repeats are data; the commit body lists each. |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestRFC7950LeafListRefusesDuplicateValue` (`internal/component/config/yang`) | Tagged RFC7950-7.7-1: two equal members are refused with the path and the value; distinct members are accepted | |
| `TestLeafListDuplicateComparedInCanonicalForm` (`internal/component/config/yang`) | `+7` and `7` are one value; `7` and `70` are two | |
| `TestOrderedLeafListKeepsRepeats` (`internal/component/config/yang`) | A `ze:ordered` leaf-list with repeats produces no uniqueness error | |
| `TestBraceParserKeepsRepeatedLeafListMember` (`internal/component/config`) | A file writing `[ a a ]` reaches the tree with both members and `ValidateCustomSections` refuses it | |
| `TestSetOfHeldLeafListMemberWritesNothing` (`internal/component/config`) | A `set` of a held member leaves one member and validates (A-1) | |
| `TestWholeListWritersRefuseDuplicate` (`internal/component/config`) | A bracket set line and a set-meta file that name one value twice are refused at validation | |
| `TestMergedBlocksUniteLeafListMembers` (`internal/component/config`) | AC-5 | |
| `TestLoadRefusesDuplicateLeafListValue` (`internal/component/config`) | The load path refuses | |
| `TestEditorCommitRefusesDuplicateLeafListValue` (`internal/component/cli`) | The editor commit refuses and names the leaf-list | |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `leaf-list-duplicate-refused` | `test/parse/leaf-list-duplicate-refused.ci` | An operator validates a file that writes one member twice and reads which leaf-list, which value and how to fix it; the corrected file validates | |

## Subsystems changed
- `internal/component/config/yang` - the validator's leaf-list branch refuses a repeated value, compared in canonical form, unless the node is `ze:ordered`.
- `internal/component/config` - the file parser stores a repeated member as written; the accumulating leaf-list write loses its skip; the merge of two blocks unites members.
- `internal/component/cli` - a test of the editor commit only.
- `test/parse` - the functional test, and any fixture corrected under AC-8.

### Integration Checklist
- [ ] YANG schema: N-A, no node is added; a node gains `ze:ordered` only under R-4. CLI grammar: N-A. Doctor check: N-A, no runtime dependency; the refusal is a validation message on a path that already reports. RFC summary: `standards/rfc/short/rfc7950.md`, row RFC7950-7.7-1 (AC-7). Docs: the Documentation checklist below.

### Documentation Update Checklist
- [ ] `docs/architecture/config/syntax.md` and `docs/architecture/config/yang-config-design.md`: wherever either says a repeated leaf-list member is dropped or accepted, it states the refusal and the `ze:ordered` exception, in the phase that changes the code. `./le spec citation anchors spec plan/release/fixes/spec-config-yang-list-key-leaf-list.md` names the anchored claims.

## Design presentation

### What changes
- A leaf-list that holds one value twice is refused at validate, at load and at commit, with a message that names it. Today it loads, or the repeat is dropped without a word.

### Before and after
- **Before:** a file holds `member [ eth0 eth0 ];`. `ze config validate` answers that the config is valid, and the running config holds `eth0` once. A set line that writes the whole list as `[ eth0 eth0 ]` stores `eth0` twice and commits.
- **After:** both are refused. The message says, in substance: the leaf-list at this path holds `eth0` twice, a leaf-list holds each value once (RFC 7950 Section 7.7), write it once. `as-path [ 65001 65001 65001 ]` still loads and keeps three entries, because that leaf-list is a sequence.

### Alternatives set aside
- Refuse in each parser, at the line that writes the repeat. It gives a line number, but it is one rule written in four writers (the file parser, the set parser, the set-meta parser, the editor), the web editor's member write would need a fifth, and a writer added later would have none. The validator sees the stored data whatever wrote it.
- Keep the file parser's skip and add the validator check only. A file that writes a value twice would still validate, which the owner decision of 2026-11-24 refuses, and the skip compares text, so it already misses two spellings of one value.
- Deduplicate everywhere, in silence. It makes the data unique without telling the operator the file said something else; the owner decision is to refuse.

### Documents departed from
none

### Choices for Thomas
none

## Implementation Steps

1. **Phase: Validator rule** -- write `TestRFC7950LeafListRefusesDuplicateValue`, `TestLeafListDuplicateComparedInCanonicalForm` and `TestOrderedLeafListKeepsRepeats` red; add the comparison to the leaf-list branch with the RFC 7950 Section 7.7 quote above it; green.
2. **Phase: Writers** -- write the parser, set, merge, load and editor tests red; delete the skip from the accumulating leaf-list write and make the block merge unite members; green. Correct every repository config the new refusal names, or mark the node `ze:ordered` where its repeats are data (AC-8, R-4).
3. **Phase: Proof and summary** -- promote the functional test through `/ze-test`; take the discrimination record of the tagged test; rewrite the RFC7950-7.7-1 row; update the pages of the Documentation checklist.

## Work Not Done

| Item | Destination |
|------|-------------|
| RFC7950-7.7.2-1, the defaults of a leaf-list | `plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md`, by the owner decision of 2026-11-24. That spec does not name the row yet, and `standards/rfc/short/rfc7950.md` still points the row here: both are repointed when that spec is next edited |
| RFC7950-7.8.2-1, the key of a configuration list | The same spec, on the same terms. The one keyless list, the BGP `update` list, is given a key by `plan/release/fixes/spec-update-block-name-is-the-list-key.md` |
| The `if-feature` sentence of RFC7950-7.7-1 | `plan/post-release/features/spec-config-yang-if-feature.md` |

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## RFC Documentation

Add `// RFC 7950 Section 7.7: "In configuration data, the values in a leaf-list MUST be unique."` above the comparison.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 7950 Section 7.7 | A leaf-list with no `ze:ordered`: a value held twice is refused at validate, load and commit | `ze:ordered`: a sequence leaf-list keeps its repeats; this differs from Section 7.7 by declaration and is described as a Ze extension | `TestRFC7950LeafListRefusesDuplicateValue`, `leaf-list-duplicate-refused` | `TestOrderedLeafListKeepsRepeats` |

## Review Gate

| Run | Scope | Lenses | BLOCKER | ISSUE | NOTE | Verdict |
|-----|-------|--------|---------|-------|------|---------|

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path ./internal/component/config/yang/`, `./le test unit pkg path ./internal/component/config/`, `./le test unit pkg path ./internal/component/cli/` and the changed-code lint of each
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove <spec-path>`)
