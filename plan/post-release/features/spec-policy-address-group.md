# Spec: policy-address-group

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | config |
| Priority | P3 |
| Subsystem | config-cli |
| Release reason | Adds a capability absent from the supported release: one named list of addresses and prefixes, defined once under `policy` and referenced as `@name` from every address match. |
| RFC gaps | - |
| Depends | - |
| Phase | 6/6 |
| Handoff | - |
| Updated | 2026-12-14 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Remaining work

None. All six phases (AC-1 through AC-27), Round 1 review fixes, Round 2 independent CLEAN review, and closure documentation are complete.

## Task

### The rulings this design carries

Every ruling is recorded in `plan/records/ruling-policy-address-group-everywhere.md`, and each has a decision row on the page named; the `## Design documents` table gives each row its verdict.

| # | Ruling (Thomas's words are voice-transcribed) | Decision row |
|---|-----------------------------------------------|--------------|
| 1 | `policy { address-group <name> }` is Ze's one named address list, and every config place where an operator writes addresses or prefixes to match accepts `@name`, firewall terms included ("Yes, using a policy statement is a good idea, but it means that we should effectively use it in BGP as well ..."; the reading confirmed) | `yang-config-design.md`, "is Ze's one named list of addresses and prefixes" |
| 2 | A BGP prefix-list entry may name a group; each prefix becomes an entry carrying that entry's `ge` and `le` (relayed, no transcribed words) | `core-design.md`, "A BGP prefix-list entry may name an address group" |
| 3 | A deny, drop or reject rule naming an empty group: "Refuse the commit" | `yang-config-design.md`, "Refuse the commit" |
| 4 | One keyword, `none`, means nobody; an empty list or empty group never means anything on its own and is refused with the fix to write `none`; an absent list means no restriction ("we shoud have an special keyword for the list meaning "nobody" explicitely"; the reading confirmed) | `yang-config-design.md`, "One keyword, `none`" |
| 5 | `firewall domain-group` is replaced by a member source of the group ("Yes, replace it") | `firewall-domain-group.md`, "Replace `firewall domain-group` with an address group" |
| 6 | A blocking rule whose own list is the literal `[ none ]` is accepted and blocks nobody ("Accept it") | `yang-config-design.md`, "whose own address list is the literal `[ none ]`" |
| 7 | A blocking rule naming a group that holds `none` is accepted ("it must be accepted"); only a group holding nothing is refused in a blocking rule | `yang-config-design.md`, the row beginning "The row above that begins "One keyword, `none`" is superseded" |
| 8 | Every named definition referenced by `@name` lives under `policy`, the firewall keeps none, one registry in the policy component holds them, and the firewall chooses the kernel set flags ("we should also move the definition within the firewall block in the policy block ..."; "All types move") | `yang-config-design.md`, "Every named definition a config references by `@name` lives under `policy`" |
| 9 | Member sources are named by the form of their entries: `cidr [ ... ]` and `dns [ ... ]` ("can you use cidr for address and dns for hostname") | `yang-config-design.md`, "names each source of its members by the form of its entries" |
| 10 | A list may name a defined empty group beside other members; a sole empty reference still fails, an unknown name always fails, and explicit `none` still means nobody ("we allow an empty @name with other things .. having it pre-configured allow to only have to edit it when required") | `yang-config-design.md`, "A list may name a defined empty group alongside other members" |

The shape after the rulings (the consumer leaf is the first consumer's, shown for illustration):

| Configuration | Meaning |
|---------------|---------|
| `policy { address-group noc { cidr [ 198.51.100.0/24 192.0.2.7 ]; } }` | A group of two members; `192.0.2.7` is stored as `192.0.2.7/32` |
| `policy { address-group quarantine { cidr [ none ]; } }` | A group that holds nobody on purpose |
| `policy { address-group standby { } }` | A defined empty group, kept ready to be filled later |
| `service dns-resolver { deny-from [ @standby 10.0.0.0/8 ]; }` | Blocks 10.0.0.0/8; once `standby` gains `192.0.2.7`, the same line blocks that host too, with no edit of the line |
| `service dns-resolver { deny-from [ @standby ]; }` | Refused: a sole empty reference means nothing on its own |
| `service dns-resolver { deny-from [ @quarantine ]; }` | Accepted, blocks nobody |

### Goal

The foundation every consumer stands on, so that a consumer gains named groups by using one YANG type and one resolution, and writes no code of its own for `@name`:

| Owned here | What it is |
|------------|------------|
| The group | `policy { address-group <name> { cidr [ <member> ... ]; } }`. `cidr` is a leaf-list of the shared member type, so its members are judged by the reference walk like any other leaf of that type. A group may hold nothing: the definition is never refused for being empty (ruling 10, whose row forbids refusing an empty group before checking its uses). Its members come from `cidr` (`none` included) and from the nodes of registered member sources (`spec-firewall-remote-group.md` registers `dns` and `url`) |
| The member rule | One core leaf, `internal/core/policygroup`, declares what one address member is and builds every refusal of one: a prefix answers its network and whether it had host bits; a bare host answers its /32 or /128; a zone and a non-address are refused. It also declares the one covered-member predicate: whether another member of a list already matches every address of a member's network. The host-bits refusal is built by one builder whose inputs are the leaf, the member, its network and that predicate's answer, so every caller produces the same words and the same fix; the firewall's `networkCovered` is deleted and its parser calls the core predicate |
| The `@name` syntax | A member `@name` names a group; groups do not name groups |
| The keyword `none` | One member that means nobody (ruling 4). It is a branch of the member type, so `none` is never read as a group name or an address. The reference source accepts it only as the one value of its list and refuses it as a list key, because an entry names one address or group. It is accepted at every position, blocking ones included (rulings 6 and 7) |
| Empty groups and empty lists | A defined empty group contributes no address. A list naming it beside a literal, or beside a group that holds a member, is accepted (ruling 10). A list whose every member is an empty group is refused at every position (rulings 3 and 4, and ruling 10's "a sole empty reference still fails"). A present list with no member at a consumer leaf is refused (ruling 4). The tree today drops a leaf-list left with no member (`syncMultiValueToValueLocked`), so `[ ]` and the deletion of the last member would silently read as an absent list, no restriction: for a leaf-list of a type whose reference source answers an empty-list refusal, the tree keeps a present list with no member, written by the parser for `[ ]` and by the write path's member delete for the last member, and the reference walk asks the source for its refusal there, at all four doors and scoped at start like any walk failure. The group's own `cidr` is the exception: the source answers no refusal there, because a group with no `cidr` member is an empty group, which is allowed. Deleting the whole leaf still makes it absent. Every other leaf-list keeps today's behaviour |
| Two shared types | `zt:address` in `ze-types.yang`: a prefix or a bare address, no reference, the literal every address leaf shares and the identity the write path normalises a bare host by. `policy:address-member` in `ze-policy-conf.yang`, its owner's module: a union, in this order, of an enumeration holding `none`, `zt:address` and `policy:member-token`, an unrestricted string, carrying `ze:reference "policy-address-group"`. The token takes every other value, including `""` and quoted spaces, so no member is refused by the type at parse: a non-address, a zone, an out-of-range length, a malformed `@name` all reach the reference source, whose refusal rides the walk the start scopes (the A-26 finding of `spec-service-source-access-lists.md`). The firewall's own `typedef ip-prefix` keeps its strict union, the firewall being an essential service whose refusal ends the start (core-design row 2026-11-29) |
| The typedef-carried reference | A `ze:reference` declared on a typedef reaches every leaf whose type derives from it, through a derived typedef and through a union member, for exactly the values that branch accepts. A leaf in an external plugin's module gains it the same way, with no Go registration (A-1, A-8, A-14) |
| The reference source | `policy-address-group`: completion offers `@<group>` for every defined group, and `none` while the list holds no other value; the commit walk refuses a literal that breaks the member rule, `none` beside another member, `none` as a list key, an `@name` inside a group, an `@name` that names nothing, a list whose every member is an empty group, a sourced group at a leaf that does not declare it reads sourced members (`spec-firewall-remote-group.md`), and an `@name` naming a group this start left out (Start scoping). It is asked by the walk with the root, the leaf's data path and the leaf's context, and needs no answer from the package that owns the leaf |
| The leaf's context | The walk hands the source, beside the root and the leaf's data path: the leaf's own extensions (the reader extension a consumer leaf carries to declare it reads sourced groups, `spec-firewall-remote-group.md`), whether the value is a list key, and the definitions this start left out with their causes. The engine names no feature: it passes what the schema, the tree and the exclusion hold |
| The member-source registry | Built here, in the core leaf: a member source other than `cidr` registers, from its owner's `init()`, its node name under the group and a resolver that answers the source's addresses for one group, or an error when it has nothing stored. A group holding a registered source's node holds a member. Resolution of a group with such a node calls that resolver, and a resolver error is an error of the resolution, never an empty answer. A second registration of one node name is refused at registration. With no member source linked, a group's members are its `cidr` values, which is then the truth. `spec-firewall-remote-group.md` registers `dns` and `url` into it |
| Deletion and rename | A commit that deletes a group a leaf still names is refused at that leaf, by the same refusal as a mistyped name, which carries both fixes. A commit that empties a group a list names alone is refused at that list, by the sole-empty refusal |
| List keys | A list key of the shared type is a value like a leaf's: the walk judges it (a single key kept only as the entry's map key included), and the source is told it is a key. Its sibling values are the keys of the other entries of the same list. Keys are not normalised today: the parser validates a key (`ValidateListKey`) and normalises only child values. Key normalisation is added at the one reader of a typed entry address, `ParseListAddress` (and the parser's own key paths), by the type of the branch that accepts the key, so `when prefix 192.0.2.7` keys its entry `192.0.2.7/32`, and every verb that names an entry by key (`set`, `delete`, `edit`, `deactivate`, `activate`, through the editor and API config sessions) reaches the stored entry by the typed key. A key's host-bits refusal always names the network, because deleting an entry would drop what it holds |
| Start scoping | A refusal the walk raises at start is scoped by the existing service-block exclusion (`config.RegisterServiceBlock`, `excludeInvalidServiceBlocks`): it leaves out the narrowest registered block that holds the failing leaf, reports it, and re-walks. The policy component registers `policy/address-group[*]` as a definition block (a block others name, never a service): a group with a bad member, or a name `@` cannot reference, is left out and reported as left out, with its problem and fix. The exclusion hands the left-out definitions to the next pass; a leaf naming a left-out group then fails with the left-out refusal (it names the group, the group's refusal and the group's fix), never with the unknown-name refusal, and the block holding it is reported carrying the group's problem and fix, never "correct this block as `ze config validate` reports", since validate flags only the group. A failing plugin leaf outside an excludable block retains the existing startup refusal. Never prune essential configuration. AC-22 checks the compiled-in coverage and AC-26 the external declaration path |
| The group name | The policy component's scoped tree validator over `policy/address-group[*]` refuses a group whose name the `@` pattern (`@[a-zA-Z0-9][a-zA-Z0-9_-]*`) cannot reference, naming the group and the fix to rename it, whether the group is empty or not. Registered on the wildcard block, it answers the concrete entries it refuses, so the start leaves out only those |
| Delivery | The daemon reads the tree. A compiled-in plugin reads its `ConfigReads: policy` section in process or forked (AC-15). For external modules the host projects the same answer onto the requested section (AC-26) |
| The one registry of named definitions (ruling 8) | The `policy` section is the one declaration of every named definition, and no consumer declares or keeps names of its own. Two views of it exist, both already present: in the daemon, `policy.Registry` (`BuildRegistry`), which already holds every non-filter list under `policy` as data by list name (`LookupData`, `NamesOf`); in any process, the `policy` section as the tree or the Stage 2 delivery holds it. The core leaf's definition lookup is the one seam over them: it answers a named definition's entry by kind (the list name under `policy`, here `address-group`) and name, as defined, not defined, or not delivered, with two constructors: over a `policy` section, and over a function answering by kind and name (the registry's `LookupData`, reached by the policy chain's compilers through their `InstanceResolver`). The source resolves through it for external modules too, never by reading the section itself. A new group kind needs no change to the lookup |
| Per-family resolution | A list of members (literals, `none` and `@name`) resolves, over a definition lookup, into its IPv4 prefixes and its IPv6 prefixes in written order, and says whether the list is the literal `none`, names every group it expanded that holds `none`, and names every group it expanded that holds nothing. An unknown name, an undelivered section, a member-source resolver error, and a list whose every member is an empty group (which the walk refuses first) are errors. Distinguish explicit `none` and empty complements from missing input |

Not owned here, and why:

| Work | Owner |
|------|-------|
| A service's `allow-from` and `deny-from`, and WireGuard's | `plan/post-release/features/spec-service-source-access-lists.md` (the first consumer; this spec closes with its "Phase: Wiring") |
| Firewall terms, policy routes, containers, WireGuard peers; removing the firewall `table <t> set <name>` list and converting every config, `.ci` test and doc that uses it; building the kernel set per referencing table and choosing its flags; the typed groups that replace the non-address set types (`port`, `interface`, `mark`, `mac`) | `plan/post-release/features/spec-address-group-consumers-1-forwarding.md`, amended (see "Scope split") |
| BGP prefix-list entries (ruling 2), policy conditions, ranges, CoPP, MRT, looking glass | `plan/post-release/features/spec-address-group-consumers-2-bgp-policy.md` |
| Detection, DNS, RSVP-TE, IPsec | `plan/post-release/features/spec-address-group-consumers-3-services-protocols.md` |
| The `dns` and `url` member sources, the removal of `firewall domain-group` | `plan/post-release/features/spec-firewall-remote-group.md` |

### External modules and delivery

The external program supplies schema and asks for its own roots through Stage 1. At declaration join keep the endpoint and originating module for each effective path, including augments and uses. Discover projections by following the typedef references of every possible branch under each requested path in that schema. Index them by endpoint, schema generation and requested section. Rebuild on declaration replacement and discard on removal. A source can register a read dependency and a projection function beside its check. The policy component declares `policy` once and calls the same core resolution with the snapshot's section lookup. No config or server code tests a policy path, type name or plugin name. An external program needs neither Go registration nor its own resolver. Only static members are projected here. Live sources require the reader extension and a refresh contract in the source spec. A packet-fed source needs the later firewall kernel-set reference contract.

Keep inferred reads separate from ownership. They invalidate the requesting endpoint's projection only. Never add them to Stage 1 `wants-config`, `WantsConfigRoots`, `ExternalConfigRoots`, doctor claims, auto-load or writable operation roots. A program's independent explicit request for a root keeps its existing meaning. Never send a dependency's raw data or diff through this mechanism.

Extend `rpc.ConfigSection` and the callback YANG with optional `resolved`, a JSON string alongside the unchanged `root` and `data`. This read-only companion travels only on requested sections with a projection contract. It is never persisted as candidate configuration. Use a deterministic array of records ordered by schema path then instance order. Each record carries source identity, a path of qualified segments with all enclosing canonical list keys in schema key order, and ordered values with original stored token and zero-based position. A scalar has one value. A key's path includes its entry and key leaf, even for a map-only key. Check sibling keys together and return each key’s contribution from that successful list resolution. Never call sole-group resolution per key. A leaf-list has one record with positions for its selected branch values, leaving unrelated union keywords in the original data. For each selected value provide canonical IPv4 and IPv6 arrays in expansion order and a tag (literal, literal none, populated group, group holding none, defined empty group). Thus a scalar or key can expand to many prefixes without changing shape. An absent leaf has no record. An empty array clears old records. A missing required companion or malformed answer fails delivery, never falls back to interpreting `@name` or granting access. For example a section with `from [ @standby 10.0.0.0/8 ]` retains both tokens. Its first answer changes from empty-group to populated with `192.0.2.7/32` on filling standby, ahead of the second answer.

1. Query mode publishes declared schemas before offline validation. Walk and project on the host against the same candidate without running configure or verify callbacks. A module declaring a projected path without requesting its enclosing root fails declaration with the path and the missing root to request. At boot use the held declarations before the full parse. Record a failed external path against its declaring endpoint before block exclusion can drop a shared parent. Keep the original cause for a left-out definition. Preserve both owners' configuration. Never erase a failed restriction to configure a service.
2. Report an invalid external reference or projection with the declaring endpoint, path, group, cause and correction. Use the existing service-block rules. If the failure cannot be isolated in a registered block without pruning a shared parent, refuse startup before delivery. Do not change plugin selection, startup failure handling or reload behavior.
3. Extend the section builders in `config/plugin_verify.go` with endpoint context and the full input snapshot. Use them for `startup.go` (including refresh), `startup_removal.go`, static transitions, `restore_reload.go` and storage CLI restore. A build error stops delivery before configure. A deleted section in a transition gets `{}` and clears its projections. A section absent at initial configure stays absent.
4. At commit and SIGHUP compare old and candidate projections on either requested-root or inferred-read changes, including removals. In `reload_compensation.go` include changed projections even when only the group changed or another owned root changed too. In `reload_tx.go` and `Participant.FilterDiffs` merge one participant-local effective change per affected owned root into ordinary changes before participant selection, decompose and coverage checks. Extend `rpc.ConfigDiffSection` with optional `resolved` holding the full replacement for that root, including `[]` to clear. Preserve raw added, changed and removed fields. Never invent a global root diff. Unchanged projections alone trigger nothing.
5. Verify gets the candidate sections, apply gets the matching effective diff. In `config_tx_bridge.go` build both active and candidate operation sections with their respective projections too. Require operation coverage of projected changes for decomposing owners. Keep both immutable snapshots until acceptance. On failure use the previous projection with the previous data for undo, reverse diffs, compensation and any reconfigure. A failed check or projection refuses the whole commit, reload or restore before applying it. No callback may look up a newer global registry midway through a transaction.

### Nobody, empty and absent

Rulings 3, 4, 6, 7 and 10 decide every case. The producer of each refusal is a walk that runs at the editor commit, reload, start and `ze config validate`, so a start leaves out only the block that holds it. No case depends on whether the rule holding the list admits, narrows or blocks traffic.

| Case | Outcome | Producer |
|------|---------|----------|
| A list absent | No restriction, as today | none |
| A list `[ none ]`, or naming only groups that hold `none`, at any position (an allow list, a permit term, a deny list, a drop or reject term) | Accepted; the rule admits, matches or blocks nobody (rulings 6 and 7) | the resolution says so |
| A group holding `none` named beside other members (`[ @quarantine 10.0.0.0/8 ]`) | Accepted; the group contributes nobody, and the list means its other members. This is a reading of ruling 7, which ruling 10's reason (a group kept ready, edited only when required) supports; it is shown to Thomas (C-2) | the resolution names `quarantine` as holding nobody |
| `none` beside another member in one list | Refused: `none` stands alone; the fix deletes `none` or the other members | `Check`, reading the sibling values at the path |
| A group defined with no member (`standby { }`, or `cidr [ ]`, or its last `cidr` member deleted) | Accepted as a definition, whether named or not (ruling 10) | none |
| A list naming an empty group beside a literal, or beside a group that holds a member (`none` included) | Accepted; the empty group contributes no address; members added to the group later reach the list with no edit of it (ruling 10) | the resolution names the empty group |
| A list whose every member is an empty group (`[ @standby ]`, `[ @standby @spare ]`), at any position | Refused once per list: problem "`<leaf>` names only empty address groups: `@standby`" (every one named); why "an empty address group adds no address, so the list would mean nothing on its own"; fix "`set policy address-group standby cidr <prefix>`, to give it members, or `set policy address-group standby cidr none`, to mean nobody, or add another member to `<leaf>`". The case of two empty groups is a reading of "a sole empty reference", shown to Thomas (C-2) | `Check` at the first empty-group value, reading the sibling values |
| A commit that empties a group a list names alone, or deletes the other members of a list beside an empty group | Refused at that list with the refusal above | the same |
| `@x` naming no group, alone or beside other members | Refused, the unknown-name refusal (ruling 10: an unknown name always fails) | `Check` |
| A present list with no member at a consumer leaf (`[ ]`, or its last member deleted) | Refused: problem "`<leaf>` is an empty list"; why "an empty address list means nothing on its own"; fix "`set <leaf> none`, to admit or match nobody, or `delete <leaf>`, for no restriction" | the walk asks the source's empty-list refusal |

A consumer whose resolved "nobody" would be read as "any" by what it programs (a traffic selector, a kernel match with no member) matches nothing or refuses at verify; it never lowers nobody as an empty match. An explicit `none` and missing members stay distinct to the end: the resolution answer names each, so a consumer can say which one made a list hold nobody.

### Membership sources and inversion

`policy { address-group outside { cidr [ 192.0.2.0/24 ]; invert yes; } }` matches IPv4 addresses outside that prefix.

The policy YANG list owns `invert` (yes or no, default no). Do not count
it as a source. The shared registry counts at most one of `cidr`, `dns`,
`url`, `country` and `dynamic`. Refuse a second source at every gate.
A source-free group is a placeholder. Refuse `invert yes` on a placeholder
or `cidr [ none ]` even if unused. Suggest removing the modifier or
supplying members. Keep inversion out of the four non-address group types.

For `cidr`, complement the union inside each represented address family
before combining the group with other alternatives. A missing family
contributes nothing. First validate each referenced group's family against
a single-family table. A mixed group needs at least one compatible family.
The complement of a complete family is a valid empty result. Track this
explicitly alongside the original families, separately from a placeholder.
Deliver the same exact disjoint prefix cover and empty-result metadata to
compiled and external consumers. For a list like `[ @outside 192.0.2.7 ]`
the literal can add back one host excluded by the group. Preserve the
original lengths of ordinary entries for service longest-prefix decisions.
Apply each consumer's bounds after expansion and refuse overflow.

Live readers apply the same modifier once to validated membership. Retain
source identity and polarity across verify, update, rollback and restore.
A failed fetch never supplies an empty input for inversion. An authoritative
empty result matches nobody. A dynamic target always learns the actual key.
Its reader evaluates polarity against current keys in that table.

### URL-fed and DNS-fed groups

`plan/post-release/features/spec-firewall-remote-group.md` makes a list downloaded from a URL, and under ruling 5 a list fed by DNS names (`dns`, ruling 9, replacing `firewall domain-group`), member sources of `policy address-group`. It registers into two things this spec builds: the member-source registry (its node names, and the resolver that answers a group's stored addresses or an error when none is stored), and the reader extension the source reads from the leaf's context, which lets the source refuse a sourced group at a leaf that reads only the commit. A sourced group whose stored dataset holds no address at run time is that spec's concern: the resolver answers what is stored, and the walk judges only the configuration.

### Scope split

This spec stays the address-group foundation; it does not widen to the typed groups. The typed groups (`port`, `interface`, `mark`, `mac`) have one consumer, the firewall, and exist to replace the firewall's `set` list, whose removal and conversion `spec-address-group-consumers-1-forwarding.md` already owns; they join that spec's scope, an existing spec amended before a new one is written. What they need from here is generic and built here once: the typedef-carried reference (a typed group's member typedef carries its own source), the definition lookup by kind, the definition block at start for `policy/<kind>[*]`, and the policy component's kind-neutral refusals (unknown name, left-out definition, group name, sole empty reference), which each kind's source calls with its own words for its members. A typed group is then declarations (a list under `policy`, its member typedef, its registered source and member rule), with no change to the config engine.

Facts read for this decision, recorded on `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, `## Facts`, and cited in `## Design documents`: each firewall apply deletes and re-adds every Ze table it programs with its sets and elements; a configured element timeout reaches the kernel only with `flags-timeout`, and counts from the last apply rather than from the commit; `flags-dynamic` and `flags-constant` change nothing but the kernel flags, since no rule the firewall lowers fills a set from the packet path; only address, port and interface matches read a named set, so no match reads a `mark` or `ether` set; and the firewall already chooses the flags of the sets it builds (an anonymous constant interval set per multi-prefix address match). The firewall's model `Set`, which the backend programs, stays the kernel-facing value (CoPP and IRR build their sets with it); only the config `list set` goes, in consumers-1.

A static group holds no per-member timeout and no kernel flag (C-1, ruling 11): a group is a definition several consumers read, and a service checking a source address in user space has no timer, so a per-member expiry would hold in the kernel and nowhere else; the configured timeout also restarts at every firewall apply, so it does not say when an element expires. The firewall chooses interval, constant and dynamic from what it builds (consumers-1); `flags-timeout` is chosen by nothing once groups replace sets, and `spec-firewall-dynamic-address-group.md` owns where a set that packets fill lives.

### Sibling scope

Each sibling carries rulings 6 to 10 where applicable.

| Spec | Responsibility |
|------|------|
| `spec-service-source-access-lists.md` | `cidr` for `address`; the core leaf is `internal/core/policygroup`; no position provider (its leaves register none); AC and `.ci` for `deny-from [ @standby 10.0.0.0/8 ]` accepted and `deny-from [ @standby ]` refused (`source-access-empty-group-beside-members.ci`, planned by its Phase: Wiring) |
| `spec-firewall-remote-group.md` | `dns` replaces `domain-names`; its Subsystems bullet no longer builds the member-source registry, it registers into it; its resolver answers through the registry built here |
| `spec-address-group-consumers-1-forwarding.md` | Takes the typed groups and their naming (C-3); removes the firewall `set` list and converts its users; builds the kernel set per referencing table and chooses its flags; drops its local-name provider (no local names remain); applies ruling 10 (a drop term naming only an empty group is refused; beside other members it is accepted) |
| `spec-address-group-consumers-2-bgp-policy.md` | `cidr`; an entry keyed by an empty group beside other entries is accepted, a list whose only entry names an empty group is refused; no position provider |
| `spec-address-group-consumers-3-services-protocols.md` | `cidr`; no position provider |
| `spec-firewall-geoip-set.md` | A GeoIP-fed list becomes a member source of a policy group, registered into the member-source registry, not a firewall set or a plugin of its own kind |
| `spec-firewall-dnssec-membership-validation.md` | It validates the `dns` member source, not `firewall domain-group` |
| `spec-firewall-dynamic-address-group.md` | Packet-fed groups declared under policy and represented by a kernel set in each referencing firewall table |

## Required Reading

<!-- NEVER tick [ ] to [x] -- these checkboxes are template markers, not progress. -->

### Architecture Docs
- [ ] `ai/doors/system.md` - process boundary, registration over enumeration
  → Constraint: forked consumers need delivered configuration, either the compiled-in read section or the host-projected result on the external section
  → Constraint: a central list of the leaves that accept groups is the defect; a leaf gains groups by its type alone, so no per-leaf registration exists, which is also what lets an external module's leaf work
- [ ] `docs/architecture/config/yang-config-design.md` - schema, reference walk, delivery
  → Constraint: reference readers must follow the typedef chain to find inherited reference extensions. Keep `ze:validate` local to the leaf.
  → Constraint: `ze config validate` never calls a live `OnConfigVerify`, and the in-process verifier does not run at daemon start; the member checks therefore ride on the reference walk, which runs at all four doors, and no policy verifier is added
  → Constraint: `ConfigReads` roots never auto-load a plugin and are delivered at commit and SIGHUP (`joinConfigReads`); an external plugin's own YANG is joined at `ze start` and with no daemon through query mode, so the walk sees its leaves
- [ ] `internal/core/README.md` - core leaf placement
  → Constraint: a core leaf imports neither components nor plugins; follow the registry pattern in `internal/core/ipsecinventory`: the member-source registry registers from the owner's `init()` and answers `ErrNotRegistered` for an unknown node rather than an empty answer; the policy registry is reached through a function the caller passes, never an import
- [ ] `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` - the firewall's parser and its kernel-set limits
  → Constraint: the firewall keeps its own limits (128 members, one family per match, no covered member, no member beside a `@set`) and its order of checks; only the classification of one member and the builders of its refusals move
  → Constraint: the firewall table registry is process-local; the kernel set a group becomes is built by the firewall in process (consumers-1), never by the policy component
- [ ] `docs/architecture/plugin/plugin-system.md` - external plugins
  → Constraint: a compiled-in and an external plugin differ only in how they reach the bus; a rule that needs a Go `init()` per leaf cannot serve an external plugin, so the design carries none
  → Constraint: an external plugin's roots arrive by its Stage 1 declaration (`wants-config`), not by `Registration.ConfigReads`
- [ ] `docs/architecture/hub-architecture.md` - the start report
  → Constraint: what `ze config validate` accepts is what boots; a left-out group's report must carry a fix validate confirms
- [ ] `docs/architecture/config/yang-config-design.md`, section 9 "Value Typing", and `## Design decisions`
  → Decision: "Use the shared typedef. Do not re-express the same constraint a second way." `zt:address` is the literal; `policy:address-member` and the firewall's `ip-prefix` both build on it
  → Decision: rulings 1, 3, 4, 6, 7, 8, 9 and 10 are rows of this page
- [ ] `docs/architecture/core-design.md`, section 14b, the literal-prefix paragraph
  → Constraint: the parser refuses host bits with the fix that deletes the member and sets its network; a bare host is stored as its /32 or /128 on every write path
- [ ] `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, `## Facts`
  → Constraint: every apply re-adds the whole table, so a set built from a group is reprogrammed whole at each apply; a per-member timeout would restart there

**Key insights:**
- `ze:help` already travels from a typedef to a leaf: `emitTypedefChain` (`compiler/emit_type.go`) copies it into `model.Typedef.Help`, and `LeafValueFormat` (`yang/format.go`) reads `TypedefChain[0]`. No other extension does: `model.Typedef` holds Name, Origin, Help and Description only, and `GetReferenceExtension` reads `entry.Extensions` only. A reference on a typedef reaches nothing until both change.
- The reference walk asks a leaf's own source about every value before the type (`checkValue`), while the instance rule picks the union branch that accepts the value in RFC 7950 Section 9.12 order (`checkInstance`). A type-carried reference takes the second shape: it is asked only of the values its branch accepts, so a keyword branch beside it is never judged as a group name.
- The write path chooses host normalisation by the top-level union member names (`leafNormalizesHostToPrefix`, `isPrefixTypeName`, a literal list), and the schema keeps a nested union as one member (`unionMembersFromType`). The one leaf that relies on it today is the firewall's `typedef ip-prefix`.
- The policy registry already stores every non-filter `policy` list as data (`Registry.collect`, `AddData`) and answers it by list name and entry name (`LookupData`, `NamesOf`), so it is already the one in-process registry ruling 8 asks for; `address-group` and every later group kind reach the policy chain's compilers with no new seam.
- A value the type refuses at parse ends the start: `loadConfig` returns the error of `parseTreeWithYANG` before `excludeInvalidServiceBlocks` runs. Core-design row 2026-11-26 names "a looking-glass address list that does not parse" as a service that must not stop ze, so the member type accepts every value and the source judges it.
- `[ ]` and the deletion of a leaf-list's last member leave no leaf in the tree (`syncMultiValueToValueLocked` deletes the value), so today an empty list is indistinguishable from an absent one.
- At start, `groupScopedFailures` flattens each section failure to `errors.New(ve.Message())`, and the hub reports every excluded block as `notStarted` plus `blockUnservable`: a group left out would read "the address group noc is not started", and its referrer would get the unknown-name refusal and a fix that validate does not confirm.
- With firewall table sets removed (ruling 8) and `none` accepted at every position (rulings 6 and 7), no answer of the source depends on the package that owns a leaf: the last revision's position provider registry has no question left to answer, and the host can project the shared answer for any external leaf.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/firewall/address_list.go` `ParseAddressList`, `parseAddressEntry`, `refuseMixedAddressFamily`, `refuseAddressHostBits`, `networkCovered`, `refuseCoveredAddress` - per member a prefix is masked and flagged when it had host bits, a bare host becomes its /32 or /128, a zone is refused with the host prefix as fix, a non-address is refused; then, in order, mixed family, host bits (whose fix omits the `set` when another member covers the network) and covered members
- [ ] `internal/component/firewall/model.go` `Set`, `SetFlags`, `SetElement`, `Set.validateFlags`, `Set.validateElements`, `Set.validateCIDRElement` - a set carries a type, four flags and elements with an optional timeout; constant beside dynamic or timeout is refused; an element timeout without the timeout flag is refused; a set element prefix with host bits is refused by words of its own
- [ ] `internal/component/firewall/config.go` `parseSet`, `parseSetElements`, `setTypeFromString`, `DomainGroupSetNames` - the six set types, the four presence flags, each element's timeout; a global domain list materialised per table and per family
- [ ] `internal/component/firewall/validate.go` `validateSetFieldMatch` - an address match reads an ipv4 or ipv6 set, a port match an inet-service set, an interface match an ifname set; nothing else reads a set
- [ ] `internal/component/firewall/explain.go` - the offline evaluator answers a mark or ether set as unevaluated
- [ ] `internal/plugins/firewall/nft/lower_linux.go` `lowerSet`, `lowerAddrListMatch` - every flag is lowered to the kernel set; a multi-prefix address match becomes an anonymous constant interval set
- [ ] `internal/plugins/firewall/nft/backend_linux.go` `Apply`, `shouldDeleteTable`, `applyTable` - each apply deletes every desired Ze table the kernel holds and adds it again, sets and elements included, in one batch
- [ ] `internal/component/firewall/yang/ze-firewall-conf.yang` `typedef ip-prefix`, `list set` - the term address union of `zt:ip-prefix`, `zt:ip-address` and `@name` naming a set of the same table; the set list with its flags and element timeouts
- [ ] `internal/component/config/yang/coreyang/ze-types.yang` `typedef ip-address`, `ipv4-address`, `ipv6-address`, `ip-prefix`, `prefix-ipv4`, `prefix-ipv6` - the `ipv6-address` patterns accept no `%`, so a zone matches no address typedef
- [ ] `internal/component/config/yang/model/type.go` `Type.TypedefChain`, `Typedef` - a compiled typedef keeps Name, Origin, Help and Description, no extension
- [ ] `internal/component/config/yang/compiler/emit_type.go` `emitResolvedType`, `emitTypedefChain` - every type, union members included, gets its typedef chain; the chain carries `ze:help` and the description
- [ ] `internal/component/config/yang/compiler/external.go` `compileExternalAttempt` - an external module is emitted by `emitRaw`, the same `emitSchemaDeclarations` path as a compiled-in one
- [ ] `internal/component/config/yang/format.go` `LeafValueFormat` - reads the nearest typedef's help
- [ ] `internal/component/config/yang/reference_source.go` `ReferenceSource`, `ReferenceAnswer`, `RegisterReferenceSource`, `GetReferenceExtension`, `CheckAllReferenceSourcesRegistered`, `ReferenceSourceValues` - a source is called with the whole root and the leaf's data path and answers `Names` and an optional `Check`; the extension is read from the leaf
- [ ] `internal/component/config/yang/validator_instance.go` `ValidateReferences`, `holdsReference`, `walkLeaf`, `checkValue`, `checkMapKey`, `checkInstance` - every value of a leaf or leaf-list, and a key, is asked of the leaf's source, then the instance rule of the union branch that accepts it
- [ ] `internal/component/config/yang/reference_instances.go` `ReferenceInstances`, `IsReferenceLeaf` - completion offers the leaf's source names
- [ ] `internal/component/config/yang/registration_held.go` `unheldName` - a leaf naming an unregistered source is refused at load
- [ ] `internal/component/config/yang/validator.go` `validateUnion` - "value does not match any type in union"
- [ ] `internal/component/config/leaf_value.go` `validateUnionValue` - at set and parse a value no member accepts gets `UnionRefusal`, naming the member types
- [ ] `internal/component/config/setparser.go` `NormalizeLeafNodeValue`, `NormalizeLeafListMember`, `leafNormalizesHostToPrefix`, `isPrefixTypeName` - a leaf whose top-level union members include a name of the literal list and an address type stores a bare host as its host prefix
- [ ] `internal/component/config/yang_schema.go` `unionMembersFromType`, `PublishExternalModules` - a union member keeps its type name; the compiled externals are joined into the published set
- [ ] `internal/component/config/validate_sections.go` `ValidateCustomSections`, `refuseInvalidCustomSections` - the one walk, reference walk included
- [ ] `internal/component/config/service_blocks.go` `RegisterServiceBlock`, `ExcludedBlock`, `excludeInvalidServiceBlocks`, `groupScopedFailures` - a registered path, wildcard allowed; at start each pass removes the scoped blocks and walks the pruned tree again; a failure in no block returns the first pass's strict error; a section failure's cause is flattened to its message
- [ ] `internal/component/config/loader.go` `loadConfig` - start runs `excludeInvalidServiceBlocks`, reload `refuseInvalidCustomSections`; a parse refusal returns before either
- [ ] `internal/component/config/tree_validators.go` `RegisterScopedTreeValidator` - a scoped tree validator refuses at every strict door and, at start, its failure removes its one fixed `blockPath`
- [ ] `internal/component/config/tree.go` `syncMultiValueToValueLocked` - a leaf-list left with no member is deleted from the tree
- [ ] `internal/component/config/parser_list.go` `parseList`, `storeBracketLeafList` - a key is validated (`ValidateListKey`) and never normalised; each bracket member is judged by the member type and a refusal ends the parse
- [ ] `internal/component/config/parser_record.go` `KeepRefusedValues` - refused values are kept only for the editor's hints; a list key is still refused
- [ ] `internal/component/config/list_key.go` `ParseListAddress` - the one reader of a typed entry address
- [ ] `internal/component/cli/editor_commands.go` - the editor validates an entry key, then reads it with `config.ParseListAddress`
- [ ] `internal/component/cli/completer.go` `referenceCompletions` - a reference leaf completes from `ReferenceInstances` alone
- [ ] `internal/component/cli/validator.go` `ConfigValidator.sectionErrors` - the editor's commit runs `ValidateCustomSections`
- [ ] `internal/component/config/cli/cmd_validate.go` - `ze config validate` runs `ValidateCustomSections`
- [ ] `internal/component/config/yang/validator_mandatory.go` `requireMandatoryChildren` - `min-elements` refuses an absent leaf-list too, with the generic "too few entries" words
- [ ] `cmd/ze/hub/service_not_started.go` `notStarted`, `blockUnservable` - every excluded block is reported as a service not started, with the fix "Correct `<block>` as `ze config validate <file>` reports, then restart ze."
- [ ] `cmd/ze/hub/main.go` - the start reports each `ExcludedBlock` through `notStarted` and `blockUnservable`
- [ ] `internal/component/policy/yang/ze-policy-conf.yang` - the always-on `policy` root, extended by augments; imports `ze-types`
- [ ] `internal/component/policy/registry.go` `Registry`, `BuildRegistry`, `collect`, `AddData`, `LookupData`, `NamesOf` - every non-filter `policy` list stored as data by list name and entry name
- [ ] `internal/component/policy/reference_source.go`, `internal/component/policy/register_reference.go` - the `policy-filter` source, registered from `init()`
- [ ] `internal/component/bgp/plugins/filter_prefix/yang/ze-filter-prefix.yang` - `list prefix-list` under `policy`, `list entry` keyed by `name`, `leaf prefix`, `ge`, `le`
- [ ] `internal/component/plugin/server/startup.go` `joinConfigReads` - a read root is added to the roots delivered at commit and SIGHUP
- [ ] `internal/component/plugin/registry/registry.go` `Registration.ConfigReads`
- [ ] `pkg/plugin/rpc/types.go` `DeclareRegistrationInput.WantsConfig` - the roots an external plugin's Stage 1 declaration asks for
- [ ] `internal/component/plugin/server/startup.go`, `external_roots.go`, `reload_tx.go`, `config_tx_bridge.go`, `reload_compensation.go`, `restore_reload.go` - `registryConfigReads` returns nil for external programs. `recordExternalConfigRoots` records explicit requests and `buildTxInputs` treats requests outside reads as owned. Operations construct their own section pair. Reload filters on changed roots.
- [ ] `internal/component/config/plugin_verify.go`, `internal/component/config/storage/cli/cmd_restore.go`, `internal/core/ipc/yang/ze-plugin-callback.yang` - section builders, restore and callback shape
- [ ] `internal/le/yang/glue/compiled.go` `compilerInputDigests` - the compiled-YANG manifest digests the compiler inputs, so a compiler change regenerates the cache

**Behavior to preserve:**
- Every firewall address refusal keeps its words, its fix and its order of checks (`test/parse/firewall-prefix-host-bits-rejected.ci`, `firewall-address-list-rejected.ci`, `address_list_test.go`, `config_prefix_test.go` stay as written)
- A bare host written in a firewall address leaf is stored as its /32 or /128
- A firewall `@name` in a term names a set of the same table, as today, until `spec-address-group-consumers-1-forwarding.md` removes table sets and moves terms to the shared type
- The firewall set list, its flags and its element refusals (`validateCIDRElement`) are unchanged here; consumers-1 removes them
- `policy prefix-list` is unchanged here
- A leaf's own `ze:reference` answers for every value of that leaf, as for the sources registered today; `ze:help` keeps travelling by the typedef chain

**Behavior to change:**
- `policy address-group` exists; a member that breaks the rule is refused at commit, reload and in `ze config validate`, and at start the group is left out with its report
- A `ze:reference` declared on a typedef reaches every leaf whose type derives from it, for the values its branch accepts, in compiled-in and external modules alike
- The write path normalises a bare host by the type of the branch that accepts it, never by a list of type names, list keys included
- `none` means nobody, at every position; an empty group may be defined and named beside other members; a list of only empty groups, and an empty list at a consumer leaf, are refused
- At start, a left-out group is reported as left out, and a block naming it carries the group's problem and fix

## Existing Mechanisms (MANDATORY)

Searched in the doors, `docs/architecture/` and `plan/learned/DESIGN-HISTORY.md` (named list, named set, reference, typedef extension, host bits, domain group, union, service block, set flags, external module).

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| `policy` root | `internal/component/policy/yang/ze-policy-conf.yang`; `ConfigReads: policy` on twelve registrations | Always-on root of named policy data, augmented by its features, delivered to plugins that read it | Extends: `list address-group` and the `address-member` typedef are added to the policy module itself, since the policy component owns the group and its source |
| Policy registry of named entries | `internal/component/policy/registry.go` `BuildRegistry`, `collect`, `AddData`, `LookupData`, `NamesOf` | Holds every non-filter list under `policy` as data, by list name and entry name | Applies unchanged as the in-process view of the one registry ruling 8 names; `LookupData("address-group", name)` is one constructor of the definition lookup. No second registry is built |
| `ze:reference` sources | `internal/component/config/yang/reference_source.go` `RegisterReferenceSource`, `GetReferenceExtension`; `validator_instance.go` `checkValue` | One source drives completion and the commit refusal of a leaf that carries the extension | Extends twice: one source, `policy-address-group`; and a value's reference read from the leaf, else from the typedef chain of the union branch that accepts the value |
| Typedef chain | `compiler/emit_type.go` `emitTypedefChain`; `model.Typedef`; `format.go` `LeafValueFormat` | Carries each typedef's name, origin, `ze:help` and description to every type that derives from it | Extends: the chain also carries each typedef's own extensions, the way it carries `ze:help` |
| External module compilation and join | `compiler/external.go` `compileExternalAttempt`; `yang_schema.go` `PublishExternalModules` | An external plugin's module is compiled by the same emitter and joined into the published set the validator is built over | Applies unchanged: an external module's leaf of the shared type carries the typedef's reference with no Go registration, and the joined provenance now scopes delivery |
| Union branch selection | `validator_instance.go` `checkInstance`; `leaf_value.go` `validateUnionValue` | Picks the first member that accepts a value, RFC 7950 Section 9.12, for the instance rule and the type check | Extends: the same order picks the branch whose reference is asked and whose type decides host normalisation |
| The one validation walk | `validate_sections.go` `ValidateCustomSections`; callers `loader.go`, `cli/validator.go` `sectionErrors`, `config/cli/cmd_validate.go` | Schema, mandatory and reference walks at start, reload, the editor commit and `ze config validate` | Applies unchanged: the member checks ride on the reference walk, so one verdict reaches all four doors |
| Start exclusion of service blocks | `service_blocks.go` `RegisterServiceBlock`, `excludeInvalidServiceBlocks`, `groupScopedFailures`, `ExcludedBlock` | A failure scoped to a registered service block removes that block with a report; others refuse the start with the first pass's error; a cause is flattened to its message | Extends: a block registers as a service block (today's) or a definition block (a block others name); the exclusion hands the left-out definitions, with their causes kept as operator errors, to the next pass; an `ExcludedBlock` records the definition that caused it. The policy component registers `policy/address-group[*]` as a definition block; each consumer registers the block that scopes its leaves |
| Scoped tree validators | `tree_validators.go` `RegisterScopedTreeValidator` | Refuses at every strict door; at start its failure removes its one fixed block | Extends: a validator registered on a wildcard block answers the concrete entries it refuses, so the start leaves out only those (the group-name check over `policy/address-group[*]`) |
| Leaf-list storage | `tree.go` `syncMultiValueToValueLocked` | A leaf-list with no member is deleted | Extends: a leaf-list whose type's reference source answers an empty-list refusal is kept present with no member when `[ ]` is parsed or its last member deleted; every other leaf-list unchanged |
| `min-elements` on a leaf-list | `validator_mandatory.go` `requireMandatoryChildren` | Refuses an absent or short leaf-list with "too few entries" | Does not apply: it would refuse an absent consumer list (absent means no restriction) and a group fed only by a member source or kept empty (ruling 10), and its words carry no fix |
| Start report of an excluded block | `cmd/ze/hub/service_not_started.go` `notStarted`, `blockUnservable`; `main.go` | Reports every excluded block as a service not started, fix "Correct `<block>` as `ze config validate` reports" | Extends: a definition block is reported as left out with its own problem and fix; a block left out because it names a left-out definition carries that definition's problem and fix |
| Typed entry addresses | `config/list_key.go` `ParseListAddress`; `parser_list.go` key paths; `cli/editor_commands.go` | Validates an entry key, stores it as typed | Extends: the key is normalised by the branch that accepts it, at the one reader every verb reaches |
| Write-path host normalisation | `config/setparser.go` `NormalizeLeafNodeValue`, `NormalizeLeafListMember`, `leafNormalizesHostToPrefix`, `isPrefixTypeName` | Stores a bare host as its host prefix when the top-level union names a prefix type and an address type | Replaces the decision: the branch that accepts the value derives from `zt:address`; the name list and the shape test are deleted, and the firewall typedef, their one user, moves to `zt:address` in the same phase |
| Firewall address parser | `internal/component/firewall/address_list.go` `ParseAddressList` | One member's rule plus the kernel-set limits | Replaces the member half: the classification, the refusal builders and the covered-member predicate come from the core leaf, and `networkCovered` is deleted; the kernel-set limits and their order stay the firewall's |
| Firewall table sets and their flags | `ze-firewall-conf.yang` `list set`; `firewall/model.go` `Set`, `SetFlags`; `firewall/config.go` `parseSet` | Table-local kernel sets of six types, named `@name` in a term, with four operator-written flags and per-element timeouts | Does not apply here: removed, converted and replaced by policy groups in `spec-address-group-consumers-1-forwarding.md` under ruling 8; this spec decides only that a group holds no per-member timeout or flag (C-1) and records the facts |
| Firewall-chosen set flags | `internal/plugins/firewall/nft/lower_linux.go` `lowerAddrListMatch`; `internal/plugins/copp/translate.go`; `internal/component/firewall/plugins/irr/sets.go` | The firewall and its producers already choose the flags of the sets they build | Precedent for ruling 8's "the firewall chooses the kernel set flags", applied in consumers-1 |
| Member sources and stored datasets | `plan/post-release/features/spec-firewall-remote-group.md` (its owner plugin, shared reader and reader extension) | Not built | The member-source registry is built here; that spec registers `dns` and `url` into it and owns the stored datasets and the reader extension |
| Core-leaf registry shape | `internal/core/ipsecinventory` | Registered from `init()`, read by value, no component import, `ErrNotRegistered` rather than an empty answer | Precedent for the member-source registry in `internal/core/policygroup` |
| Firewall domain groups | `ze-firewall-domain-group.yang`; `firewall/config.go` `DomainGroupSetNames` | A global list materialised per table and per family | Replaced under rulings 5 and 9 by `spec-firewall-remote-group.md`: the `dns` member source; this spec removes nothing of it |
| `Validator.ReferenceSourceValues` | `reference_source.go` | Lists the values a source's leaves hold, for an owner asking how the config names its names (authz) | Does not apply: a deleted or emptied group is refused at the leaf that names it by the walk; no list of users is needed |
| `policy prefix-list` | `ze-filter-prefix.yang` | Route match with `ge` and `le`, `ze_bgp` only | Does not apply: a route filter, kept as the route-filter concept by ruling 2; its entries naming a group is `spec-address-group-consumers-2-bgp-policy.md`'s |
| Config delivery of read roots | `startup.go` `joinConfigReads`, `external_roots.go`, `reload_tx.go` `buildTxInputs` | Registry reads are distinct from owned roots only for registered readers. Stage 1 requests become ownership for external programs | Keep compiled-in reads. Add per-source inferred dependency and host projection to owned section, outside ownership and claims (AC-26) |
| Configuration transitions | `plugin_verify.go`, `reload_compensation.go`, `config_tx_bridge.go`, `restore_reload.go` | Existing sections, filters, operation pairs and compensation carry raw configuration | Extend the same callbacks with snapshot-derived answers and participant-local effective diffs, no extra operation or bus request |
| Existing startup handling | `startup_optional.go` and `config/service_blocks.go` | External programs do not qualify as optional dependencies. Unscoped validation failures refuse startup. | Preserve both behaviors and report the failed reference without dropping a shared parent. |
| Compiled-YANG cache manifest | `internal/le/yang/glue/compiled.go` `compilerInputDigests` | Regenerates the cache when a source or a compiler input changes | Applies unchanged: the compiler change regenerates every module |
| Core-leaf libraries | `internal/core/authlimit`, `internal/core/ipsecinventory` | Shared, always-on, no component import | Placement precedent for `internal/core/policygroup` |

## Design documents

The derived pages and their decision rows are checked against the affected directories below. The firewall Facts rows support the scope split.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/meta/role.md` | Design decisions | `internal/component/plugin/server` | "Follow the RFC, BIRD and FRR for a private-ASN" | agrees | No OTC processing changes |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/component/plugin/server` | "The RIB owes no order between different prefixes it" | agrees | Member order applies to configuration only |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin/server` | "`ze init` claims every discovered device by default, including" | agrees | No device discovery changes |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin/server` | "`ze init --confirm` takes only an explicit answer: `yes`," | agrees | No init prompts |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin/server` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP" | agrees | No imperative interface mutation |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin/server` | "A peer with `rib from disable` answers a route" | agrees | No route refresh change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin/server` | "Use the 5.0 format for API 4 neighbor inspection." | agrees | No neighbor inspection changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin/server` | "An ExaBGP script is an ordinary bus endpoint that" | agrees | A reference does not create another endpoint |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin/server` | "The routes of a migrated ExaBGP script skip the" | agrees | No route injection or switch changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin/server` | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE delivery at" | agrees | Configuration sections do not alter UPDATE transport |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/plugin/server` | "The token-position rule for operational commands stays unchanged. BGP" | agrees | No operational token changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/plugin/server` | "The BGP Egress Peer Engineering and link-state exporter configuration" | agrees | No config paths moved |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `internal/component/plugin/server` | "Record the exact count, latest reason and time for" | agrees | Config failures never count as peer or route refusals |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "is Ze's one named list of addresses and prefixes" | agrees | This spec is that list: one definition under `policy`, one shared type (`policy:address-member`) that carries the reference on the typedef itself, one source; the host supplies external programs with the shared answer, so no consumer resolves `@name` with code of its own, and no leaf carries a second declaration of the reference, in a compiled-in module or an external one. URL-fed and DNS-fed members are member sources of the same group, not lists of their own kind |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`, `mark-group` with `mark` and `mac-group` with `mac` under `policy`" | agrees | The shared address type and forwarding group types retain the selected names. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "A nonempty group with no address of the table’s family is refused even beside usable literals or groups" | agrees | Forwarding checks each group against the table before merging alternatives. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "The longest matching prefix wins across service `allow-from` and `deny-from`" | agrees | Service lookup preserves the original prefix lengths until it selects the winner. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "Equal-length matches on both service lists deny access" | agrees | The same service decision resolves equal matches for sockets and WireGuard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "A management access change that would lock out the committing session requires a confirmed commit with automatic rollback" | agrees | The management commit guard checks its own source before publication. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "Protect the entire `policy` root against data-plane pruning at startup" | agrees | The policy owner holds boot for its full root. Definition errors retain their narrower scope. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "Investigate chained set lookups and XFRM marks before setting any expansion limit on local IPsec bypass or discard policies" | agrees | The protocol consumer must compare enforcement paths before proposing a local bound. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | The source registry enforces exclusivity. Consumers union list members and intersect distinct conditions. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "An address group `url` accepts HTTP and HTTPS without a scheme warning" | agrees | The URL worker accepts both schemes silently and verifies HTTPS. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "Use the group-level `invert yes` modifier for the complement of membership" | agrees | The policy definition owns a single modifier applied after the source union. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | The shared check rejects inverted placeholders and nobody. Live sources guard empty results before complementing. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | A list whose every member is an empty group is refused at commit, reload and validate, at every position and so at every blocking one, with the fix; scoped at start. The later row of 2026-12-12 qualifies it: an empty group beside other members is accepted, so the refusal applies when the empty group stands alone, which is the case the row was decided on (AC-14) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | `none` is a branch of the member type; the source accepts it only alone and refuses it as a list key; an empty list present at a consumer leaf is refused with the fix to write `none` (AC-20); an absent list keeps its meaning. The clause refusing a blocking rule naming a group that holds `none` is superseded by the 2026-12-11 row below and is not carried; the empty-group clause is qualified by the 2026-12-12 row and is carried for a sole empty reference (AC-14) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "whose own address list is the literal `[ none ]` is accepted and blocks nobody" | agrees | `[ none ]` is accepted at every leaf; the source asks nothing about the rule that holds it (AC-21) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "a deny, drop or reject rule that names an address group holding `none` is accepted and blocks nobody" | agrees | A group holding `none` is accepted at every leaf, and the resolution names it as holding nobody (AC-10, AC-21); only a list of groups holding nothing is refused |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "Every named definition a config references by `@name` lives under `policy`" | agrees | The `policy` section is the one declaration; `policy.Registry` (in process) and the delivered section (any process) are its two views, and the core definition lookup, keyed by kind and name, is the one seam used directly or by the host for an external endpoint; no consumer keeps names of its own. The firewall's table sets and the typed groups that replace them are `spec-address-group-consumers-1-forwarding.md`'s, built on the generic machinery here (Scope split); the firewall chooses the kernel flags there |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "An address group names each source of its members by the form of its entries" | agrees | The group's literal leaf is `cidr`; `dns` is `spec-firewall-remote-group.md`'s member source; no member source is named `address`, `member`, `domain-names` or `hostname` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "A list may name a defined empty group alongside other members" | agrees | A group is never refused for being empty; a list naming it beside a literal or a group holding a member is accepted and resolves to the other members; adding members to the group reaches the list with no edit of it; a sole empty reference is refused; an unknown name is refused alone or beside members; `none` stays distinct from an empty group in the walk and in the resolution answer (AC-10, AC-14) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "The client module MUST NOT define X's settings itself" | agrees | The group and its member type are defined by the policy module, their owner. A consumer leaf uses the owner's type and names a group; it defines nothing of the group's |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "it is not a firewall, it is when there is a UDP/TCP connection to look at the source IP of the packet and use it against the list" | agrees | Different subject (where a service enforces its lists); the groups it names are this spec's |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "wireguard should allow this rule and merge it with the firewall if the firewall is compiled, if the firewall is not present, then it should not be provided" | agrees | Different subject (WireGuard lists) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "we should use/store the hash of the yang we pre-compiled" | agrees | The compiler change alters the output of unchanged YANG; the manifest digests the compiler inputs (`compilerInputDigests`), so the cache is regenerated and never used stale |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "A fresh download generates the built-in YANG cache on its first build" | agrees | The new typedef field and the new modules are generated into the cache, never checked in |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "The interactive CLI and config editor follow shell key conventions" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "Standardize all BFD clients on the BGP form" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "The adoption offer is by identity (account and origin)" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "the one typing the same changes needs" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "The config editor's session verbs are verb first" | agrees | Different subject; no editor verb is added |
| `docs/architecture/config/yang-config-design.md` | 9. Value Typing | `internal/component/config/yang` | "Use the shared typedef. Do not re-express the same constraint a second way." | agrees | `zt:address` states the literal once; `policy:address-member` and the firewall's `ip-prefix` both build on it; the section gains its rows |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "Stagger eligible routing protocol starts by one second" | agrees | Policy groups resolve before routing starts and do not depend on protocol timing. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "Start configured SSH without waiting for VPP firewall programming" | agrees | The SSH source list resolves from policy independently of VPP. An invalid reference blocks the affected service. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "Start eligible routing protocols in ascending order" | agrees | Group resolution precedes routing and has no dependency on which protocol starts first. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "The three ordering decisions of 2026-12-13 govern configuration apply order" | agrees | Resolve references before applying the affected configuration. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "Start interfaces first, then configured SSH independently of BGP" | agrees | Group resolution uses the validated configuration and needs no routing session before SSH starts. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "Keep existing plugin failure handling" | agrees | A bad external reference cannot silently remove restrictions or a shared root (AC-26). |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "Each plugin registers its own implied entry" | agrees | The 2026-12-14 decision supersedes this proposal. No registration change is required for startup failure handling. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "A BGP prefix-list entry may name an address group" | agrees | The per-family resolution owned here yields the prefixes an entry expands to, through the policy registry's `LookupData`; the entry's bounds, and the expansion, are `spec-address-group-consumers-2-bgp-policy.md`'s. The group keeps no length bounds, so it stays a list of addresses and prefixes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "This was chosen over comma text such as the port leaves use" | agrees | A group's `cidr` is a leaf-list, edited one member at a time |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "may name them with no definition" | agrees | Like the authorization profiles, the group names reach the config engine only through a registered reference source, never as names the engine holds |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Different subject: a group programs nothing |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "by one verdict that is the same at each" | agrees | Different subject (a data-plane mismatch). The group's refusals come from one walk, `ValidateCustomSections`, which the editor commit, reload, start and `ze config validate` each run; at start its scoped failures follow the 2026-11-26 rows |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "Every data-plane selector names the plane it programs" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "are BGP engine steps compiled into" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "use standard last-write-wins folding" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "Explicit next-hop addresses in" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "Every automatic filter-chain member Ze inserts" | agrees | Different subject; nothing implied is inserted |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "Ze always starts. The configuration of one service never makes" | agrees | No member is refused at parse: the member type takes every value and the source judges it, so a member that is not an address ("a looking-glass address list that does not parse") fails in the walk the start scopes. A group with a bad member or an unreferenceable name is left out (`policy/address-group[*]` is a definition block) and reported as left out, with its problem and fix, in the log under `doctor-service-not-started` and by `ze doctor`; an empty group is never left out, since it is valid. A leaf naming a left-out group fails on the next pass with the left-out refusal, so the block holding it is left out with a report that names the group and carries the group's fix. A commit and a reload refuse both, whole |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "is superseded for the start: ze starts, that feature stays off" | agrees | Different subject (data-plane mismatch at start) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "The essential services, which are the interfaces, the firewall, the FIB" | agrees | The firewall's parser keeps every refusal and limit it has, its own strict `typedef ip-prefix` included; nothing here prunes or drops firewall configuration. The firewall registers no service block, so a firewall term naming a group that was left out at start (once consumers-1 lands) is a failure in no block, and startup exits 1 with the first pass's refusal, the group member's own problem and fix |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "ze keeps only the management plane running" | agrees | The 2026-12-14 decision supersedes this proposal. Existing startup failures retain their current effect. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "reaches the peers without the reactor lock" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "An incomplete BGP peer definition, an undecodable peer family" | agrees | A BGP leaf that names a group must fail per peer, not as an engine boot failure: the consumer registers the peer or peer group as the block that scopes it (`spec-address-group-consumers-2-bgp-policy.md`), so a bad reference leaves that peer out with its report and BGP runs |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "An accepted configuration commit retries every BGP neighbour" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "Table-0 MPLS ingress pushes flow through" | agrees | Different subject |
| `docs/architecture/core-design.md` | 14b. Firewall and Traffic Control | `internal/component/firewall` | "The firewall configuration parser refuses a literal `source-address` or" | agrees | The rule stays as stated, words and order; its classification and its refusal builders move to the core leaf and the paragraph names them there |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/firewall` | "Refresh the shared expiry of a learned address on each successful insertion" | agrees | Only a dynamic source refreshes a learned address. Static group members have no expiry. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/firewall` | "All firewall tables referencing a dynamic policy group share its learned addresses" | agrees | The policy registry supplies one named definition. The dynamic source owns runtime membership across firewall readers. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/firewall` | "Static policy groups hold values without per-entry expiry." | agrees | The shared static member type carries a value only. Every consumer sees the same membership. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | - | "At each apply the nftables backend deletes every Ze table it is about to program that the kernel already holds, and adds it again in the same batch with its sets and their elements, so every named set is programmed whole from the configuration at every firewall apply." | agrees | A kernel set built from a group is reprogrammed whole at each apply, so a group needs no runtime element edit; it is one reason a group holds no per-member timeout (C-1) |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | - | "A named set element's configured `timeout` reaches the kernel as that element's timeout only when its set carries `flags-timeout`; on a `flags-interval` address set it rides the interval's start element." | agrees | The timeout is a kernel-only property of a set element, which a group read by user-space consumers cannot honour (C-1) |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | - | "Because each apply adds a set's elements again, a configured element timeout counts from the last firewall apply rather than from the commit that wrote it, and an element the kernel expired is programmed again at the next apply." | agrees | The reload experiment confirms that a firewall timeout runs from the last apply. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | - | "`flags-dynamic` and `flags-constant` are lowered to the kernel set's dynamic and constant flags and change nothing else in Ze: no rule the firewall lowers adds or updates a set element from the packet path, so the elements of a dynamic set come only from the configuration, and Ze never changes a constant set's elements after creation because it adds the whole table again at each apply." | agrees | Neither flag expresses anything a group holds, so the firewall chooses them (consumers-1) and a group carries none |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | - | "Only three match fields read a named set: an address match reads an `ipv4` or `ipv6` set, a port match an `inet-service` set, and an interface match an `ifname` set. No match reads a `mark` or `ether` set." | agrees | Only the address kind has consumers outside the firewall; the typed groups go with their one consumer to consumers-1 (Scope split), where `mark` and `mac` groups have no match yet |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | - | "The firewall already chooses the kernel set flags itself for the sets it builds: an address match holding more than one prefix is lowered to an anonymous set with the constant and interval flags, and the CoPP neighbor sets and the IRR sets carry the interval flag." | agrees | Ruling 8's flag choice extends a mechanism the firewall already has; nothing of it lives in the group |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "limits who may address a participant" | agrees | Different subject (bus `from` lists) |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "it keeps the line intact and places an inline" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "Everything on the bus is a participant named by its configuration path" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "replaces the destinations its messages have by registration" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "A send and a receive allow-list of message names" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "compile into one filter per participant" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "The bus does not arbitrate between participants" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "One display shows every registered default beside what the operator wrote" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "Keep allowing plaintext gNMI on loopback" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "goes to a destination peer on the direct rail" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "The dissemination role graph is compiled once per input generation" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "The pipe wins: a command path names the subject and stops" | agrees | No command is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "Every pipe operation has a generic implementation that works on any answer" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "reserve storage for its restart marker before it is needed" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "continues to confine" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "are declarative through configuration editing and" | agrees | Different subject; groups are configuration too |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "they change the machine's state directly, in place of the Unix commands" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "Each operational subject owns one rich, logically nested data tree" | agrees | No operational subject is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "are standard pipe commands across subjects" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "fits the terminal horizontally" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "Identity-keyed maps no longer exist" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "Carry both fields with distinct meanings on all five commands" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "Uniform route payload shape and pipe lookup" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "declares one default selector" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "names a view that command registers" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "is refused by the dispatcher with a problem, a why and a fix" | agrees | Different subject; this spec's refusals carry a problem, a why and a fix too |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "the type of the key's value, and has its default key" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "is a registered BGP address-family name only" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "A command may not register a view" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "A configured object whose name is the word of a child command" | agrees | Different subject; a group name is reached by `@name` in configuration, by no command |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "is an IP form and only an IP form" | agrees | Different subject (the word after `show bgp rib`) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "is pre-processing: it narrows the command's own data" | agrees | Different subject (`\| limit` and `\| where`) |
| `docs/architecture/firewall/firewall-domain-group.md` | Design decisions | `internal/component/firewall` | "Replace `firewall domain-group` with an address group" | agrees | This spec builds the member-source registry and the resolution of a sourced group that the `dns` source (ruling 9) registers into; it adds no DNS-fed list of its own, and `spec-firewall-remote-group.md` removes `firewall domain-group` and converts its users |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "The proposed alarm defaults apply together" | agrees | Different subject |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "Thomas chose the following rule for Resource high at reconnect" | agrees | Different subject |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "When a critical alarm becomes visible again after its cause clears" | agrees | Different subject |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "For Force complete on a staged rollout" | agrees | Different subject |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "Add the device Alarms tab" | agrees | Different subject |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "Do not build the fleet interface in ze by default" | agrees | Different subject; the hub's report change links nothing of the fleet interface |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/config/yang` | "Every engine operation names the message it carries or" | agrees | No engine operation is added; groups reach a plugin as a config section |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/config/yang` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Different subject |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/config/yang` | "a plugin that only an optional dependency edge loads" | agrees | Different subject; reading `policy` loads no plugin |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/config/yang` | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Different subject |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/config/yang` | "starts each declared external program in query mode, never its run loop" | agrees | Offline validation of a group and of every reference to it runs in the reference walk of `ValidateCustomSections`; only declaration query runs externally. An external program's own `address-member` leaves are judged offline once its declaration is joined into the module set the validator is built over (A-1, A-8), with no Go registration of its own (AC-26) |
| `docs/architecture/cli/command-completion.md` | Design decisions | `internal/component/config/yang` | "completes its value from that declaration" | agrees | Different subject (pipe keys); `@name` completion comes from the reference source, never from a list in the completer |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config/yang` | "The short form at the edge of the tree is a screen display only" | agrees | Different subject; `address-group` prints by the same rules |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config/yang` | "A list the printer groups into one multi-entry block" | agrees | Different subject |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config/yang` | "A validation hint whose line is the line that opens a context" | agrees | Different subject |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config/yang` | "A deactivated list entry never shares its key with another entry of the same list" | agrees | `address-group` is an ordinary keyed list and follows that rule |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config/yang` | "refuses a config name the folder's store holds as a stored config" | agrees | Different subject |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "No default: refuse to start Looking Glass unless auth-mode" | agrees | Different subject |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "Login form + session cookie (matching the web UI)" | agrees | Different subject |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "Gate the JSON API under the same per-user authentication as HTML pages" | agrees | Different subject |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "Enforce each authenticated user's RBAC profile" | agrees | Different subject |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "is sent to the login page and returned to the page it asked for after login" | agrees | Different subject |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "The shared-secret authentication mode, and the leaf that holds its value" | agrees | Different subject |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | Different subject |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | Different subject |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Configuration restore uses the active saved filter records in an existing backup" | agrees | Different subject |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "During a live configuration restore, stage the selected configuration with its filter inputs" | agrees | Different subject; a restored config is judged by the same walk, groups included |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Keep the BGP graceful-restart marker beside the database" | agrees | Different subject |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/config` | "installs it on the running listener at that reload" | agrees | Different subject |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/config` | "An authorized operator can commit the first or a later version" | agrees | Different subject |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/config` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | Different subject; this spec adds no interop scenario |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/config` | "End the historical 4.2 api-flow comparison" | agrees | Different subject |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/config` | "Repair the scoped VPN helper startup race in spec #4" | agrees | Different subject |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | Different subject |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "The approved Fleet reload design shares" | agrees | Different subject |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "A certificate that cannot be presented never stops ze from starting" | agrees | Different subject; the start exclusion it relies on is the one a group reference in a service block takes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "A looking glass protected by a password" | agrees | Different subject |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/config` | "The BGP RIB resolves next hops against directly connected networks" | agrees | Different subject |
| `docs/architecture/fleet-alarms.md` | Design decisions | `internal/component/config` | "For a declared device that has never connected" | agrees | Different subject |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/component/config` | "A Ze release is named YY.WW.DR" | agrees | Different subject |
| `docs/architecture/appliance/self-update.md` | Design decisions | `internal/component/config` | "The automatic update is for Linux only" | agrees | Different subject |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Config: `policy address-group <name> cidr <member>` in a file, the editor or an API config session; a consumer leaf whose type derives from `policy:address-member`, holding a literal, `none` or `@<name>`, in a compiled-in module or an external plugin's module

### Transformation Path
1. Schema build. The compiler emits, into each entry of a type's typedef chain, that typedef's own extensions, as it emits its `ze:help`; union members carry their own chains already; an external module takes the same emitter. A value's reference is then: the leaf's own `ze:reference`, which answers for every value as today; else the nearest `ze:reference` on the typedef chain of the outermost type, on the path from the leaf's type down the union branches that accept the value in RFC 7950 Section 9.12 order, that carries one. A leaf whose own reference differs from one its type carries at any depth is refused at schema build, naming the leaf and both sources. The readers move to this rule in one change. Those that judge a value take the per-value rule: the walk's `checkValue` (and `checkMapKey`, which calls it for a key), completion's `ReferenceInstances` (which offers the names of every source the leaf's branches carry, beside the other branches' values, since the editor completes a reference leaf through `referenceCompletions` from that answer alone, which AC-12 tests) and `ReferenceSourceValues`. Those that judge a leaf with no value ask for every reference the leaf or any branch of its type carries: `holdsReference`, `IsReferenceLeaf`, `CheckAllReferenceSourcesRegistered` and `unheldName`.
2. Write path. A value is stored with a bare host as its host prefix when the union branch that accepts it, chosen in the same order at any nesting depth, derives from `zt:address` (read from the compiled typedef chain, which the schema builder records on each union member); the host prefix is the core classification's. `@name`, `none` and the values of other branches are stored as typed. `isPrefixTypeName` and the shape test are deleted; the firewall's `typedef ip-prefix` takes `zt:address` for its literal branches in the same phase, so it accepts and stores exactly what it did. A list key goes through the same normalisation at `ParseListAddress` and the parser's key paths (A-9). For a leaf-list of a type whose source answers an empty-list refusal, `[ ]` and the deletion of its last member leave the leaf present with no member; deleting the leaf makes it absent.
3. Validation, one walk at four doors. `ValidateCustomSections` runs the reference walk at the editor commit, at reload, at start and in `ze config validate`. For each value of an `address-member` leaf the walk calls the `policy-address-group` source with the root, the leaf's data path and the leaf's context (its own extensions, whether the value is a key, the definitions this start left out):
   - A literal is classified by the core leaf, whatever branch accepted it: a non-address, a zone and an out-of-range length get the core refusal, the words `ParseAddressList` gives today, naming the leaf. Host bits are refused by the core builder, whose "covered" input is the core covered-member predicate over the other values of the same leaf-list at that path; for a list key the input is always false, so the fix renames the entry to its network.
   - `none` is accepted only as the one value at its path and refused as a list key; it is accepted at every position.
   - A present list with no value: at a consumer leaf the walk asks the source's empty-list refusal; at the group's own `cidr` the source answers none, the group being empty.
   - Under `policy address-group`, an `@name` is refused: groups do not name groups. The source offers no `@name` there, so completion never offers what its `Check` refuses (the `ReferenceAnswer` contract). The source knows this leaf as its owner's own data path, `policy/address-group/<name>/cidr`.
   - Elsewhere, `@x` is accepted when `x` names a group of the root's `policy` section that holds a member (a `cidr` value, `none` included, or a registered member source's node). When `x` names an empty group, the source reads the sibling values at the path (for a key, the other entries' keys): it accepts when one of them is a literal or names a group that holds a member, and otherwise refuses once, at the first empty-group value, with the sole-empty refusal naming every empty group of the list. When `x` is a group this start left out, the left-out refusal names the leaf, `@x`, the group's own refusal and the group's fix. When `x` names nothing, one refusal names the leaf and `x`, says no address group of that name is defined, and gives both fixes: define the group, or delete the reference; a deleted group and a mistyped name reach the same refusal. A sourced group at a leaf whose context carries no reader extension is refused as `spec-firewall-remote-group.md` states.
   - The policy component's scoped tree validator over `policy/address-group[*]` refuses a group whose name `@` cannot reference, its failure naming that entry.
   At start, `excludeInvalidServiceBlocks` scopes each failure to the narrowest registered block that holds its path, removes it and walks again, up to its pass limit, handing each pass the definitions already left out with their causes. The policy component registers `policy/address-group[*]` as a definition block, so a group with a bad member or name is left out and reported as left out; a leaf that named it fails on the next pass with the left-out refusal, and its block is left out with a record naming the definition, whose report carries the group's problem and fix. Keep the startup refusal for failures outside an excludable block. Never prune essential configuration.
4. Delivery. The daemon's consumers read the tree; a compiled-in plugin that declares `ConfigReads: policy` is delivered the `policy` section at Stage 2 and at every commit or SIGHUP that changes it, in process and forked alike. External endpoints receive the host projection with their own sections (AC-26).
5. Resolution, in the host for external declarations and locally for compiled-in consumers. The core leaf takes a list of members and a definition lookup and answers the IPv4 prefixes, the IPv6 prefixes in written order, a group expanded in place, whether the list is the literal `none`, the groups expanded that hold `none`, and the groups expanded that hold nothing. An unknown name, a lookup over a section that was not delivered ("the `policy` section was not delivered to this process: declare `policy` among the roots it reads"), a member-source resolver error, and a list whose every member is an empty group are errors, never an empty answer. The definition lookup is the one seam: its constructor over a `policy` section serves the daemon's tree and a plugin's Stage 2 delivery alike, and its constructor over a kind-and-name function serves the policy chain's compilers through `policy.Registry.LookupData` and their `InstanceResolver`.
6. Start report. The hub reports each `ExcludedBlock`. When entering service, a definition block is reported as left out: effect "the address group <name> is left out; ze and its other services keep running", problem and why the group's own refusal, fix the group's fix followed by ", then restart ze". A block whose record names the definition that caused it keeps today's effect for its service ("the <service> is not started; ze and its other services keep running"), and its problem names the block, the `@name` and that this start left the group out, its why is the group's refusal, and its fix the group's fix followed by ", then restart ze". If service is held, report the actual boot outcome instead of claiming other services keep running. External endpoint failures use the separate plugin report above. Every other block keeps today's words. All are logged under `doctor-service-not-started` and found by `ze doctor` under the same code.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config start exclusion ↔ hub report | `ExcludedBlock` names the definition that caused it; the hub builds the words | Yes (`main.go`, `service_not_started.go` read) |
| Resolution ↔ member sources | the member-source registry of the core leaf, built here, filled by `spec-firewall-remote-group.md`'s owner from `init()` | Shape read (`internal/core/README.md`, `ipsecinventory`); registry is new |
| Config engine ↔ policy component | one registered reference source; the engine names no group | Yes (`RegisterReferenceSource` read) |
| Engine ↔ compiled-in forked consumer | the `policy` section over the plugin protocol (`ConfigReads`) | Yes (`joinConfigReads` read) |
| Engine ↔ external plugin | Joined schema and host answers on the owned section and diff | Producers traced, new transport exercised by AC-26 |
| Compiled-in tiers ↔ the member rule | a core leaf import | Placement only (`internal/core/README.md`) |

### Changed-Wire Census

**Search evidence:** `git grep -I "address-group"` over `internal`, `cmd`, `pkg`, `test`, `docs/architecture`, `docs/guide` (2026-12-11): no code node exists. `git grep -l "has host bits set"` over `internal` and `test` (2026-12-11), positive control `internal/component/firewall/address_list.go`: also `internal/component/bgp/policychain/external_intents.go`, `internal/plugins/container/network/verify.go`, `internal/component/firewall/model.go`, `internal/plugins/firewall/nft/lower_linux.go`, `internal/le/interoplab/rsvpte/zenode.go`; each moves to the core classification in the consumer spec whose census lists it. `git grep TypedefChain` over `internal` and `cmd` (2026-12-11): writer `compiler/emit_type.go`, reader `yang/format.go` only. `git grep "GetReferenceExtension("` (2026-12-11): readers in `reference_instances.go`, `reference_source.go`, `registration_held.go`, `validator_instance.go`. `git grep -A4 "type union"` over `*.yang` for an address member (2026-12-11): the only union of a prefix type and an address type is the firewall's `typedef ip-prefix`. `git grep -l "flags-timeout\|flags-dynamic\|flags-constant"` (2026-12-12): the firewall YANG, `test/firewall/firewall-set-flags-validate.ci`, `test/firewall/firewall-set-element-timeout.ci`, `docs/guide/firewall.md`, `docs/architecture/doctor-and-health-checks.md` and two site fixtures; none changes here (consumers-1's census). `rg -l "ConfigSection\\{|BuildPluginConfigSections|reloadConfigSections|registryConfigReads"` over `internal/component/config` and `internal/component/plugin/server` (2026-12-12) identified the builders and adapters below.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Config node `policy address-group` (`cidr`) | writer | the operator's configuration; the new `test/parse/address-group-*.ci` files | this design | New |
| Config node `policy address-group` (`cidr`) | reader | `internal/component/policy` (reference source, scoped tree validator, `Registry.collect` and `LookupData`); the core leaf's resolution in each consumer | `registry.go` read | New |
| Compiled typedef chain entry | writer | `compiler/emit_type.go` `emitTypedefChain`, through the generated compiled declarations and the external module emitter | read | Extended by the typedef's extensions; the cache manifest regenerates it |
| Compiled typedef chain entry | reader | `format.go` `LeafValueFormat`; the reference readers of step 1; the schema builder's union member record | grep hits | `LeafValueFormat` preserved; the others new readers |
| Refusal text of one address member (host bits, zone, not an address) | writer | the core leaf's builders, called by `internal/component/firewall/address_list.go` `parseAddressEntry`, `refuseAddressHostBits` and by the `policy-address-group` source | read | Preserve the words, the fix and the order |
| Refusal text of one address member (host bits, zone, not an address) | reader | `internal/component/firewall/address_list_test.go` `TestParseAddressListRefusals`; `config_prefix_test.go` `TestParseAddressMatchRejectsHostBits`; `test/parse/firewall-prefix-host-bits-rejected.ci`, `test/parse/firewall-address-list-rejected.ci`; the operator | grep hits | Preserve: these stay as written and green |
| Stored form of a bare host member | writer | `internal/component/config/setparser.go` `NormalizeLeafNodeValue`, `NormalizeLeafListMember` | read | Preserve for the firewall typedef; the decision moves to the branch's type |
| Stored form of a bare host member | reader | the firewall parser; the editor's member verbs (`cli/editor_commands.go`) | grep hits | Preserve |
| Union type refusal of a firewall address value no branch accepts | writer | `internal/component/config/leaf_value.go` `validateUnionValue` (`UnionRefusal`), naming the member types of the firewall's `typedef ip-prefix` | read | Changed: it names `address` where it named `ip-prefix` and `ip-address`; the address refusals of `ParseAddressList` are untouched |
| Union type refusal of a firewall address value no branch accepts | reader | the operator; `git grep` of `test/`, the firewall `_test.go` files and `docs/` for `ip-prefix\|ip-address` in a refusal (2026-12-11) found no assertion | grep, no hit | No test or page to convert |
| Stored member `none` | writer | the write path (`setparser.go`, `parser_list.go`), stored as typed | this design | New |
| Stored member `none` | reader | the `policy-address-group` source; the core leaf's resolution; each consumer through the resolution answer | this design | New |
| Leaf-list present with no member | writer | `parser_list.go` `storeBracketLeafList` for `[ ]`; the write path's member delete of the last member; `tree.go` keeping it | `tree.go`, `parser_list.go` read | New, only for a leaf-list whose type's source answers an empty-list refusal (the group's own `cidr` included, where it means an empty group) |
| Leaf-list present with no member | reader | the reference walk (`validator_instance.go`), the serializer that writes it back as `[ ]`, `Tree.ToMap` and `Tree.ToPluginMap`; the policy registry and the resolution, which read a group's present empty `cidr` as no member | grep hits | New; at a consumer leaf such a config never commits; at a group it is delivered and resolves as an empty group |
| Member-source registration (node name, resolver) | writer | a member source's owner from its `init()` (`spec-firewall-remote-group.md`); a test source here | this design | New |
| Member-source registration (node name, resolver) | reader | the source's holds-a-member test; the core leaf's resolution | this design | New |
| Definition lookup answer "not delivered" | writer | the core leaf's section constructor, over an absent `policy` section | this design | New |
| Definition lookup answer "not delivered" | reader | each consumer's resolution error path; the operator through the consumer's verify refusal | this design | New |
| Start report of an excluded block (effect, problem, why, fix) | writer | `cmd/ze/hub/service_not_started.go` `notStarted`, `blockUnservable`, called from `main.go` for each `ExcludedBlock` | read | Changed for a definition block and for a block a left-out definition caused; unchanged for every other block |
| Start report of an excluded block (effect, problem, why, fix) | reader | the operator's terminal and log; `ze doctor` (`checkServicesNotStarted`); `cmd/ze/hub/service_not_started_test.go`, `service_bng_unserved_test.go`; `test/ui/start-serves-around-undefined-certificate.ci`, `start-serves-around-unservable-listeners.ci`, `start-serves-around-unreadable-listen.ci`; `test/plugin/mgmt-guard-mcp-bind-remote-none-refused.ci` | `git grep` of `test/`, `cmd`, `internal` for "cannot be served as written" and "is not started; ze and its other services" (2026-12-11) | Preserve: none of these names an address group, so each keeps its words |
| Exclusion record of a left-out block | writer | `service_blocks.go` `excludeInvalidServiceBlocks` (`ExcludedBlock`, now naming the definition that caused it, its cause kept as an operator error) | read | Extended |
| Exclusion record of a left-out block | reader | `cmd/ze/hub/main.go` (the report and `excludedBlocks`), `startArchiveGeneration` | read; grep | Extended field read by the report; the others read `Path` as before |
| Stage 2 delivery of the `policy` section | writer | `internal/component/plugin/server/startup.go` `joinConfigReads` and the delivery that walks `WantsConfigRoots` | read | Preserve: format unchanged |
| Stage 2 delivery of the `policy` section | reader | each consumer that declares `ConfigReads: policy` (none in this spec; the first is `spec-service-source-access-lists.md`) | `registry.Registration.ConfigReads`, `rpc.DeclareRegistrationInput.WantsConfig` | Preserve |
| Section and diff optional `resolved` JSON | writer | `config/plugin_verify.go`, server `startup.go`, `startup_removal.go`, `reload.go`, `reload_compensation.go`, `reload_tx.go`, `config_tx_bridge.go`, `restore_reload.go`, storage CLI `cmd_restore.go` | search above | Same host projection in configure, verify, apply, operation pairs and compensation |
| Section and diff optional `resolved` JSON | reader | `pkg/plugin/rpc/types.go`, callback schema, SDK and external configure, verify, apply, undo and operation handlers | RPC structs read | Extend codecs and docs together. Unrelated sections omit it |
| Inferred read and projected root change | writer | declared schema join and source discovery, transaction input builder | new | Private to endpoint |
| Inferred read and projected root change | reader | reload selection, participant filtering, decompose and coverage | new | Never passed to external ownership or doctor claims |

### Integration Points
- `yang.RegisterReferenceSource` - the `policy-address-group` source, from the policy component's `init()`
- `ze-types.yang` - `typedef address`; `ze-policy-conf.yang` - `typedef address-member` carrying `ze:reference "policy-address-group"`, `typedef member-token`, and `list address-group` with its `cidr` leaf-list
- The typedef chain - carries a typedef's extensions; the reference readers consult it per value
- The core leaf - the member rule, the covered predicate, the refusal builders, the definition lookup and its two constructors, the resolution, the member-source registry
- `config.RegisterServiceBlock` beside a definition-block registration; `ExcludedBlock` naming the definition that caused it; the hub's report; the wildcard-scoped tree validator
- `ConfigReads` for compiled-in roots and the joined schema projection for external modules

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers | Yes | A group reaches a consumer only as configuration |
| No unintended coupling | Yes | Compiled-in consumers import one core leaf; the engine imports nothing of the policy component; the core types module names no component's source; the core leaf reaches the policy registry only through a function the caller passes |
| No duplicated functionality | Yes | The classification and each refusal are built once; the firewall parser, the source and the write path call them; one registry (the `policy` section and its in-process index) and one lookup seam |
| Zero-copy preserved where applicable | Yes | Resolution builds two prefix slices once per commit; no per-packet work is defined here |
| Registration over hardcoding, outbound | Yes | Group names reach the engine through a registered source; member sources reach the resolution through a registry |
| Registration over hardcoding, inbound | Yes | No list of consumer leaves, no per-leaf registration and no list of type names: a leaf gains groups by its type, and normalisation follows the branch's type |
| Works in another process | Yes | The forked compiled-in reader gets policy. An external program gets the same host-produced answer through its own sections |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | An external plugin's module joined at start is compiled through the same `emitTypedefChain`, so its `address-member` leaves carry the reference | `CompileExternal` -> `compileExternalAttempt` -> `emitRaw` -> `emitSchemaDeclarations` (`compiler/external.go`, `emit.go` read 2026-12-11), and `emitType` in `emit_type.go` is the only non-recursive caller of `emitResolvedType` | An external leaf would carry no reference and accept any `@name` | read; the external fixture of AC-26 keeps it | confirmed |
| A-2 | The reference walk runs at the editor commit, reload, start and `ze config validate` | `ValidateCustomSections` callers read: `cli/validator.go` `sectionErrors`, `config/cli/cmd_validate.go`, `loader.go` via `refuseInvalidCustomSections` and `excludeInvalidServiceBlocks` | - | read | confirmed |
| A-3 | No registered service block holds `policy` today, so `policy/address-group[*]` is the only block over a group, and the exclusion's re-walk fails a referrer of a left-out group on the next pass | `git grep RegisterServiceBlock` (2026-12-11): `service/*`, `environment/*`, `bgp/rpki/cache-server`, `bus/hub`, `isis/key-chains`, `system/*`, `vpn/ipsec`; `excludeInvalidServiceBlocks` re-walks up to `maxPrunePasses` | A parent block over `policy` would leave out more than the group | the grep; `service_blocks.go` read | confirmed |
| A-4 | The source sees the whole root and the leaf's data path, so it reads the groups and the leaf's sibling values, the other entries' keys included | `ReferenceSource` signature (`root`, `at`) read | - | read | confirmed |
| A-5 | A leaf-list keeps one copy of each member, so a group never holds an exact duplicate | `core-design.md` 14b ("A set leaf-list keeps one copy of each member") | Resolution drops exact duplicates itself | `TestParserLeafListRepeatedStatements` and `TestParserOrderedLeafListPreservesDuplicates` | confirmed |
| A-6 | No member of the shared type is refused at parse: the token branch accepts every value the tokenizer yields, including `""` and a quoted space, so a zone or a non-address reaches the source | `parser_list.go` `storeBracketLeafList` judges each member by the member type and a refusal ends `loadConfig` before the scoped walk (read 2026-12-12); an unrestricted string including the quoted empty value accepts every token | A value the token branch refuses would end the start | AC-13, AC-24 at start | confirmed by TestStartLeavesOutSeveralDefinitions and the startup fixture |
| A-7 | The schema builder can record, per union member, whether its typedef chain holds `zt:address` | `unionMembersFromType` holds each member's compiled `model.Type`, whose `TypedefChain` the compiler fills for union members | - | read | confirmed |
| A-8 | The validator `ValidateCustomSections` builds holds every compiled-in module and every joined external module, so the walk sees their `address-member` leaves | `PublishExternalModules` (`yang_schema.go`) joins the compiled externals into the resolved set and publishes it (read 2026-12-12); `YANGValidator` builds its validator once per module set, over that joined set (read 2026-12-11) | - | read | confirmed |
| A-9 | List keys are not normalised today | `parser_list.go` `parseList` and the inline block validate a key with `ValidateListKey` and store it as written; `NormalizeLeafNodeValue` is called for child values only (read 2026-12-11) | - | read; AC-17, AC-23 test the added normalisation | confirmed |
| A-10 | Editor entry verbs use the typed key reader | `Editor.WalkPath` and `walkSchemaNode` for edit and activation, `DeleteByPath` and `WalkListEntryPath` for deletion, all through `ListPathStep` to `ParseListAddress` | File parsing still needs separate coverage | Traced the four verbs. AC-23 must prove canonical lookup. | confirmed |
| A-11 | A tree-only fix can preserve the last member deletion on every path | `Editor.deleteLeafListValue` can also call `rewriteWholeLeaf` | A whole-list draft loses the written list | Read `editor_leaflist.go` and both API delete paths | broken |
| A-12 | An inferred read must stay separate from Stage 1 ownership | `registryConfigReads`, `recordExternalConfigRoots` and `buildTxInputs` read 2026-12-12. External requests lack registry reads | An implicit policy request would claim the root | AC-26 ownership and transaction checks | confirmed |
| A-13 | The walk can tell the source that a value is a list key | `checkMapKey` calls `checkValue` for a key kept only as the entry's map key (read 2026-12-12); a key also stored as data is walked as a leaf | The source could not refuse `none` as a key or read the other entries' keys; the context then gains the flag at both call sites | AC-17 | confirmed by TestNoneRefusedAsKey and TestEmptyGroupCompositeKeys |
| A-14 | External compilation follows imports and includes from the base | `compileExternalAttempt` and `loadExternalClosure` read, `./le test unit pkg path ./internal/component/config/yang/compiler/ run '^TestCompileExternalUsesImportAndIncludeClosure$'` passed 2026-12-12 | An external leaf could not use the shared type | Import closure proven. AC-26 must still prove this new typedef, join and delivery | confirmed |

### Mistake Log

#### Wrong Assumptions

| ID | Finding | Correction |
|----|---------|------------|
| A-11 | An editor member deletion on a whole-list draft reaches `Editor.rewriteWholeLeaf`. With no members left it writes a whole-leaf deletion, so the tree alone cannot preserve presence. | Cover the CLI draft and replay paths in phase 6 with the service spec's editor scope, along with ordinary member deletion and explicit removal of the list. |
| A-6 | A single empty token can become a scalar empty string. `leafListItems` interprets it as no values. | Preserve an empty token separately from a written empty list through conversion and validation in AC-24. |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The firewall's refusals change words or order when the member half moves | `TestParseAddressListRefusals` or a firewall parse `.ci` red | The parser calls the classification per member and the builders in its own order, with the core predicate as the builder's input; those tests stay as written (AC-8) |
| R-2 | A typedef-carried reference changes a leaf that already carries its own reference | a leaf with two sources | The schema build refuses a leaf whose own reference differs from its type's, naming both (AC-7) |
| R-4 | A consumer reads an unknown, undelivered or empty group as an empty list | an open service or an empty match | Unknown and undelivered are errors; a list of only empty groups is refused by the walk and is an error of the resolution; explicit nobody and empty complements retain provenance; a consumer that would read nobody as "any" matches nothing or refuses (AC-10, AC-14) |
| R-5 | The foundation lands with no consumer, so `@name` reaches no user | a merged foundation with no `.ci` that resolves `@name` from a real leaf | Closure waits for `spec-service-source-access-lists.md` "Phase: Wiring", whose `.ci` files prove `@name` end to end (Implementation Steps) |
| R-6 | A large group slows every commit | verify time | The source indexes the groups once per parent node (the walk caches its answer); resolution is linear in the members |
| R-7 | A compiled-in consumer omits its policy read or an external one misses a group-only update | stale restriction | AC-15 checks registrations and AC-26 checks inferred reads and rollback |
| R-8 | An earlier union branch accepts an address before the `zt:address` branch | a bare host stored unnormalised in such a leaf | RFC 7950 Section 9.12 order decides: the value belongs to the earlier branch; AC-12 fixes the order the shared type is used in |
| R-9 | The compiler change ships with a stale cache | a leaf of the type with no reference in a build | The manifest digests the compiler inputs and regenerates the cache |
| R-10 | The token branch makes a mistyped member reach the source instead of the type, so its refusal must be as good as a type refusal | a refusal with no fix for `banana` | The core leaf's non-address refusal names the leaf, the value, the accepted forms (a prefix, an address, `@group`, `none`) and the fix (AC-24) |
| R-11 | Keeping a present leaf-list with no member changes what `[ ]` means for other leaves | a red test of another leaf-list | Only leaf-lists of a type whose source answers an empty-list refusal keep it; every other leaf-list keeps today's behaviour (AC-20's survivors) |
| R-13 | A start leaves a group out and a referrer reports a fix validate does not confirm | an operator told to correct a block that is correct | The left-out refusal and the definition-caused report carry the group's fix (AC-18) |
| R-14 | An empty group is not checked for its name, since no member's check runs for it | a group `-x { }` accepted | The group name is judged by the scoped tree validator over every entry, empty or not (AC-11) |
| R-15 | An operator empties a group that a rule names alone and is surprised that the commit is refused at the rule, not at the group | a refusal at a leaf the commit did not touch | The sole-empty refusal names the leaf, the group, and three fixes, the group's own first (AC-14); the refusal is the third ruling's |
| R-16 | Two empty groups in one list are read as "a sole empty reference" when Thomas meant only one reference | a list of two empty groups refused against his intent | Shown to him as a reading (C-2); the rule is one predicate in the source, so either answer is one change |
| R-17 | Invalid external references under a shared root cause the whole root to be dropped | Another owner loses configuration | Preserve the shared root, attribute the error and verify the existing startup refusal (AC-26) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A firewall refusal text, the stored form of a firewall bare host, a leaf that names an unknown or only-empty group accepted, or a leaf's own reference changed |
| How is it reverted? | Each phase is its own commit |
| Who else touches this path? | The specs under "Sibling scope" |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze config validate` on a config with `policy address-group noc cidr 10.0.0.1/24` | → | the typedef-carried reference, the `policy-address-group` source, the core builder | `test/parse/address-group-host-bits.ci` |
| A config file holding `policy address-group noc cidr 192.0.2.7`, read back | → | the write path's normalisation by the `zt:address` branch | `test/parse/address-group-bare-host.ci` |
| `ze config validate` on `policy address-group a cidr @b` | → | the source's own-leaf rule | `test/parse/address-group-nested-refused.ci` |
| `ze config validate` on `policy address-group noc cidr fe80::1%eth0` | → | the token branch, the source, the core zone refusal | `test/parse/address-group-zone-refused.ci` |
| `ze config validate` on a group `standby { }`, a group `[ none ]`, a group `[ none 10.0.0.0/8 ]` and a group named `-x` | → | the empty group accepted, the source's `none` rule, the scoped tree validator | `test/parse/address-group-none-and-empty.ci` |
| `ze start` on a config whose group holds `10.0.0.1/24` | → | the definition block, the exclusion, the hub report | `test/ui/start-leaves-out-bad-address-group.ci` |
| A config whose consumer leaf names `@nco` through `ze config validate` | → | the typedef-carried reference on a real consumer leaf | `test/parse/source-access-unknown-group.ci` (planned by `spec-service-source-access-lists.md` "Phase: Wiring") |
| A config whose consumer leaf holds `[ @standby 10.0.0.0/8 ]`, then `[ @standby ]`, through `ze config validate` | → | the sole-empty rule on a real consumer leaf | `test/parse/source-access-empty-group-beside-members.ci` (owed by `spec-service-source-access-lists.md`'s revision, "Phase: Wiring") |
| A firewall term with a host-bits member through `ze config validate` | → | `ParseAddressList` calling the core builder | `test/parse/firewall-prefix-host-bits-rejected.ci` (existing, unchanged) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `policy { address-group noc { cidr [ 198.51.100.0/24 2001:db8:100::/48 192.0.2.7 ]; } }` committed | Accepted; the stored config holds `192.0.2.7/32`; the group resolves to IPv4 198.51.100.0/24 then 192.0.2.7/32, and IPv6 2001:db8:100::/48 | Every member, in its family: a group may mix families |
| AC-2 | A group member `10.0.0.1/24`; then `[ 10.0.0.0/8 10.0.0.1/24 ]` | Refused at the editor commit, at reload and in `ze config validate`, each with the same refusal, and at start the group is left out with a report carrying the same words (AC-18): the problem names `policy address-group noc cidr "10.0.0.1/24" has host bits set`, the fix reads `delete policy address-group noc cidr 10.0.0.1/24, then set policy address-group noc cidr 10.0.0.0/24`; for the second list the fix is the delete alone, because `10.0.0.0/8` covers the network | `10.0.0.0/24` and the bare host `10.0.0.1`, which are accepted |
| AC-3 | A group member `@other` | Refused at commit, reload and `ze config validate` (left out at start, AC-18): groups do not name groups; the fix names copying `other`'s members, or naming both groups where the group is used. Tab in a group's `cidr` offers no `@name` | Literal members of the same group |
| AC-4 | A fixture consumer leaf of the shared type holds `@noc` while `noc` holds a member; another holds `@nco` | `@noc` is accepted; `@nco` is refused at commit and in `ze config validate`: the problem names the leaf and `nco`, the why says no address group of that name is defined, the fix reads `set policy address-group nco cidr <prefix>, or delete <leaf> @nco`; Tab after `@` in that leaf offers `@noc` | Every defined group, offered and accepted |
| AC-5 | A fixture consumer leaf of the shared type holds `10.0.0.1/24`, then `10.0.0.1` | The first is refused with the AC-2 refusal naming that leaf; the second is stored as `10.0.0.1/32` | Canonical prefixes and bare hosts |
| AC-6 | A commit deletes `noc` while a leaf names `@noc`; another commit deletes an unreferenced group; a config file read at start whose fixture service block names a missing group | The first is refused with the AC-4 refusal at the leaf that still names `@noc`; the second is accepted; at start that service block is left out with its report naming the refusal, and ze starts with its other services. A rename is a new group, the references moved, then the old deleted | An unreferenced group is deleted freely; the other services start |
| AC-7 | A fixture leaf whose type derives from `address-member` through a typedef of its own and carries no `ze:reference`; a fixture leaf that carries a different `ze:reference` of its own beside that type | The first is completed and checked by `policy-address-group`, as when the type is used directly or as a union member; the schema build refuses the second, naming the leaf and both sources | Leaves of other types keep their own references unchanged; `ze:help` of a typedef reaches its leaves as before |
| AC-8 | The firewall parser after the work | `TestParseAddressListRefusals`, `TestParseAddressListRefusesNoMember`, `TestParseAddressListEntryCap`, `TestParseAddressMatchRejectsHostBits`, `TestParseAddressMatchNormalizesBareHost`, `firewall-prefix-host-bits-rejected.ci` and `firewall-address-list-rejected.ci` pass as written; a term accepted before is accepted with the same prefixes and stored with the same form | Every limit of the kernel set (no member, 128 members, one family, no covered member, no `@set` beside members) and their order stay the firewall's |
| AC-9 | A table-driven list of member lists (`[10.0.0.0/24]`, `[192.0.2.7]`, `[2001:db8::1]`, `[10.0.0.1/24]`, `[10.0.0.0/8 10.0.0.1/24]`, `[fe80::1%eth0]`, `[not-an-address]`) | The core leaf, the `policy-address-group` source (for a group's `cidr` and for a consumer leaf, given the same list) and `ParseAddressList` answer each list with the same prefixes or the same refusal words; for `[10.0.0.0/8 10.0.0.1/24]` all three give the delete-only fix from the one core covered-member predicate, and the firewall package declares no covered-member predicate of its own | None: one declaration answers every caller |
| AC-10 | Resolution of `[ @noc 192.0.2.0/24 ]`; of `[ @missing ]`; of `[ @quarantine ]` where `quarantine` holds `none`; of `[ none ]`; of `[ @standby 10.0.0.0/8 ]` where `standby` holds nothing; of `[ @standby ]`; of `[ @noc ]` over a lookup built on an absent `policy` section | The first answers IPv4 198.51.100.0/24, 192.0.2.7/32, 192.0.2.0/24 and IPv6 2001:db8:100::/48, identical over a delivered section decoded from its JSON form as a forked plugin receives it and over the policy registry's `LookupData`; the second answers an error naming `missing`; the third answers two empty families and names `quarantine` as holding nobody; the fourth answers two empty families and says the list is the literal `none`; the fifth answers IPv4 10.0.0.0/8 and names `standby` as holding nothing; the sixth answers an error naming `standby` as an empty group with no other member; for a compiled-in plugin the seventh answers an error saying the `policy` section was not delivered, with the fix to declare it | A group holding nobody, and the list `none`: both exist by the operator's word, and the answer says which; an empty group beside other members, named in the answer |
| AC-11 | A group named `noc-1_a`; a group `-x` holding `none`; a group `-y { }` holding nothing; a group `-z` holding only a test member source's node | The first is accepted and referenced as `@noc-1_a`; the others are refused at commit, reload and `ze config validate`, once each, by the scoped tree validator, naming the group and that `@` cannot name it, with the fix to rename it; at start each is left out with that report and the others start | Names that the `@` pattern can reference |
| AC-12 | A fixture leaf whose type is a union of an enumeration `any` and `address-member`, holding `any`, `192.0.2.7`, `@noc`, `@nco` | `any` is stored as typed and accepted without the source being asked; `192.0.2.7` is stored as `192.0.2.7/32`; `@noc` is accepted; `@nco` is refused with the AC-4 refusal; Tab in the empty leaf offers `any`, `none` and `@noc`, which needs `ReferenceInstances` to carry the other branch's `any` beside the source's names | Values of the other branch: the reference covers only the values its branch accepts |
| AC-13 | `set policy address-group noc cidr fe80::1%eth0` in the editor; the same line in a file through `ze config validate`; the same file read at start | The editor `set` accepts the value; the commit and `ze config validate` refuse it with the core leaf's zone refusal, the words `ParseAddressList` gives a zone today, naming `policy address-group noc cidr`, with the host prefix as the fix; at start `noc` is left out with that report and ze starts | Every address, `none` and `@name` the source accepts |
| AC-14 | `policy { address-group standby { } address-group spare { } address-group noc { cidr [ 198.51.100.0/24 ]; } }` with fixture consumer leaves holding, each in its own commit: `[ @standby 10.0.0.0/8 ]`; `[ @standby @noc ]`; `[ @standby ]`; `[ @standby @spare ]`; `[ @standby @nope 10.0.0.0/8 ]`; a fixture keyed list whose only entry is keyed `@standby`, then the same list with a second entry `10.0.0.0/8`. Then, with `[ @standby 10.0.0.0/8 ]` committed, `set policy address-group standby cidr 192.0.2.7` alone; then, with a leaf holding only `[ @noc ]`, `delete policy address-group noc cidr 198.51.100.0/24` | `standby` and `spare` are accepted as definitions, named or not. `[ @standby 10.0.0.0/8 ]` and `[ @standby @noc ]` are accepted and resolve to 10.0.0.0/8 and to 198.51.100.0/24, naming `standby` as holding nothing. `[ @standby ]` and `[ @standby @spare ]` are refused at commit, reload and `ze config validate`, once per list: problem "`<leaf>` names only empty address groups: `@standby`" (with `@spare` in the second), why "an empty address group adds no address, so the list would mean nothing on its own", fix "`set policy address-group standby cidr <prefix>`, to give it members, or `set policy address-group standby cidr none`, to mean nobody, or add another member to `<leaf>`"; at start the block holding such a leaf is left out with that report. `[ @standby @nope 10.0.0.0/8 ]` is refused with the AC-4 refusal for `nope`. The keyed list with one entry is refused the same way; with its second entry it is accepted. The `set` on `standby` alone is accepted and the unchanged leaf then resolves to 192.0.2.7/32 then 10.0.0.0/8. The `delete` on `noc` is refused at the leaf holding `[ @noc ]` with the sole-empty refusal naming `noc`, and `noc` itself is not refused | An empty group beside a literal or a group that holds a member; a group that is empty and named nowhere |
| AC-15 | The registrations linked in a full build; a fixture registration whose module holds an `address-member` leaf and declares no `policy` read | Every linked registration whose module holds such a leaf declares `policy` in `ConfigReads` or `ConfigRoots`; the fixture is refused by the pairing test naming the registration and the leaf | Registrations whose modules hold no such leaf; external plugins, which use host projection (AC-26) |
| AC-16 | A firewall term `source-address 192.0.2.7` after the write path changes | Stored as `192.0.2.7/32`, as before; a fixture leaf whose union holds a prefix type and an address type that do not derive from `zt:address` stores `192.0.2.7` as typed | The firewall typedef, which takes `zt:address`; the census found no other union of the two |
| AC-17 | A fixture list keyed by one leaf of the shared type, with entries `192.0.2.7`, `10.0.0.1/24`, `@noc`, `@nco` and `none`, each holding a child leaf, written in a file and by `set` | `192.0.2.7` is stored as the key `192.0.2.7/32` on both paths; `10.0.0.1/24` is refused with the fix renaming the entry to `10.0.0.0/24` (never the delete alone, even when another key covers it); `@noc` is accepted; `@nco` is refused with the AC-4 refusal; `none` is refused as a key, the fix being to delete the entry | Every key the type and the rule accept |
| AC-18 | A config file read at start whose group `bad` holds `10.0.0.1/24`, named as `@bad` by a fixture leaf inside the registered service block `fixture svc` of the service "fixture service", beside a group `good` named by another fixture service; separately, the same group named by a fixture plugin leaf in no block | First case: ze starts and the service naming `@good` runs. `bad` is reported with effect "the address group bad is left out; ze and its other services keep running", problem `policy address-group bad cidr "10.0.0.1/24" has host bits set`, why "This prefix matches network 10.0.0.0/24; write its network address explicitly.", fix "delete policy address-group bad cidr 10.0.0.1/24, then set policy address-group bad cidr 10.0.0.0/24, then restart ze". `fixture svc` is reported with effect "the fixture service is not started; ze and its other services keep running", problem "The fixture service cannot start: `fixture svc` names @bad, the address group this start left out.", the same why and the same fix as `bad`; neither report says "no address group bad is defined" nor "as `ze config validate` reports". Both lines are logged under `doctor-service-not-started` and found by `ze doctor`. Second case: ze exits 1 with `bad`'s refusal, problem, why and fix as above. The same config at commit and reload is refused whole | Everything not holding or naming the bad group; every other excluded block keeps today's report words |
| AC-19 | `policy address-group quarantine { cidr [ none ]; }`; a fixture consumer leaf `[ none ]`; a group `[ none 10.0.0.0/8 ]` and a consumer leaf `[ none 10.0.0.0/8 ]`; Tab in an empty leaf and in a leaf holding `10.0.0.0/8` | The group and the leaf holding `none` are accepted and resolve to nobody (AC-10); both lists `[ none 10.0.0.0/8 ]` are refused naming the leaf, that `none` stands alone, and the fix to delete `none` or the other members; Tab offers `none` in the empty leaf and not beside `10.0.0.0/8` | A list holding only `none` |
| AC-20 | A fixture consumer leaf written `[ ]`; the last member of that leaf deleted in the editor; then `delete` of the whole leaf; a group `g { cidr [ ]; }`; the last `cidr` member of a group `h` deleted in the editor | `[ ]` and the deleted last member are both refused with problem "`<leaf>` is an empty list", why "an empty address list means nothing on its own", fix "`set <leaf> none`, to admit or match nobody, or `delete <leaf>`, for no restriction"; after deleting the whole leaf the commit is accepted and the leaf is absent; `g` and `h` are accepted as empty groups, and resolve as AC-14's `standby` does | An absent list, which means no restriction; a group's own empty `cidr`; every leaf-list of another type, whose `[ ]` keeps today's meaning |
| AC-21 | Two fixture consumer leaves, one standing for an allow list and one for a deny list, each holding `@quarantine` (holds `none`), then `[ none ]`, then `[ @quarantine 10.0.0.0/8 ]` | All three are accepted at both leaves at commit, reload and `ze config validate`, with identical answers at both; the third resolves to IPv4 10.0.0.0/8 and names `quarantine` as holding nobody. No package that owns either leaf is asked anything | Every position: the walk has no notion of a blocking rule |
| AC-22 | The registrations linked in a full build; a fixture leaf of the shared type in no registered block and under no root of a boot-holding registration | Every linked leaf of the shared type sits under a registered service or definition block or under a root of a registration that holds the boot; the fixture is refused by the pairing test naming the leaf | Leaves of other types; leaves of external modules, which no in-tree test links |
| AC-23 | The AC-17 fixture list holding the entry stored as `192.0.2.7/32`; the editor runs `delete`, `edit`, `deactivate` and `activate`, each naming the entry as `192.0.2.7` | Each verb reaches the entry `192.0.2.7/32`: delete removes it, edit enters it, deactivate and activate toggle it; none creates a second entry | Verbs naming the entry by its stored key |
| AC-24 | A config file read at start whose group `typo` holds `banana`, whose group `long` holds `10.0.0.0/33`, and whose group `sp` holds the quoted value `"10.0.0.0 /8"`, and group `blank` holding `[ "" ]` (one malformed token retained through parsing, distinct from `[ ]`), each named by a fixture service | ze starts; each group is left out with the core leaf's non-address refusal naming the leaf and the value, the accepted forms (a prefix, an address, `@group`, `none`) and the fix; each naming service is reported as in AC-18; at commit and `ze config validate` the same members are refused | Every member the source accepts |
| AC-25 | A test member source registered from a fixture `init()` with node `fixture-src` and a resolver; a group `r` holding only that node; a second registration of `fixture-src`; the resolver answering 203.0.113.0/24, then an error "nothing stored" | `r` holds a member: `[ @r ]` at a consumer leaf is accepted and not refused as empty; the second registration is refused naming the node; resolution of `[ @r ]` answers IPv4 203.0.113.0/24, then an error naming `r` and the resolver's error, never an empty answer | Groups whose members come from `cidr` alone, when no member source is linked |
| AC-26 | A fixture external module, compiled through `CompileExternal` and joined, that imports `ze-policy-conf` and declares a leaf of type `policy:address-member`, with no Go code registered for it; it holds `@noc`, then `@nco`, then `192.0.2.7` | `@noc` is accepted and offered on Tab; `@nco` is refused with the AC-4 refusal naming the external leaf; `192.0.2.7` is stored as `192.0.2.7/32`; the same in `ze config validate` with the module published by query mode. Omitting the owning root fails declaration with the path and required root. Stage 1 requests only its own root for the remaining cases. Assert configure receives original data and matching host answers for a scalar, mixed-union list, multi-key augment and sole map key, IPv4 and IPv6, absent, literal none, group none and empty beside a member. No policy ownership, claim, raw section, diff or auto-load. Unknown and sole-empty fail offline before any run loop. For commit, SIGHUP and restore change only the referenced group, then both it and owned data, then an unrelated group, then remove the leaf. Verify and apply exactly once per effective change, clear on removal, no callback for unrelated changes. Check active and candidate operation pairs, forced verify failure, apply rollback and late compensation restore old results. At boot inject an unknown and a left-out group under a shared root. With no isolating service block, assert startup refusal before delivery, the declaring endpoint, path, cause and correction, and no removal of either owner's configuration. Correct the reference and verify both owners receive their data | Unrelated union branches and compiled-in delivery stay unchanged |
| AC-27 | Invert two IPv4 prefixes, add back a literal and compare the compiled and external views. Repeat with a full family, a missing family, an empty definition, explicit nobody and two source kinds. | Both readers get the same exact membership. Full coverage inverts to nobody. A missing family stays absent. Refuse the last three invalid definitions at every gate. | Uninverted groups keep their original lengths. |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Defines the NOC prefixes once | config → write path → reference walk → stored group | `test/parse/address-group-bare-host.ci` |
| 2 | Mistypes a member with host bits | reference walk → `policy-address-group` → core builder → refusal with the fix | `test/parse/address-group-host-bits.ci` |
| 3 | Names the group from a service and mistypes its name | reference walk → refusal with both fixes | `test/parse/source-access-unknown-group.ci` (first consumer) |
| 4 | Keeps an empty group ready in a deny list beside a prefix, then fills it without touching the list | reference walk accepts; resolution adds the new member | `test/parse/source-access-empty-group-beside-members.ci` (first consumer) |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestClassifyMember` (`internal/core/policygroup`), table-driven | AC-5, AC-9: network, host-bits flag, host prefix, zone and non-address refusals | |
| `TestHostBitsRefusalCovered` (`internal/core/policygroup`) | AC-2: the fix with and without the covered input | |
| `TestCoveredPredicateShared` (`internal/core/policygroup`) | AC-9: the one covered-member predicate; `networkCovered` no longer exists in the firewall package | |
| `TestResolvePerFamily`, `TestResolveUnknownNameIsError`, `TestResolveFromDecodedSection`, `TestResolveFromLookupData` (`internal/core/policygroup`) | AC-1, AC-10 | |
| `TestResolveNone`, `TestResolveNamesNobodyGroup`, `TestResolveNamesEmptyGroup`, `TestResolveOnlyEmptyIsError`, `TestResolveAbsentSectionIsError` (`internal/core/policygroup`) | AC-10 | |
| `TestMemberSourceRegistry`, `TestMemberSourceDuplicateRefused`, `TestMemberSourceErrorIsResolutionError` (`internal/core/policygroup`) | AC-25 | |
| `TestNoneStandsAlone`, `TestNoneRefusedAsKey`, `TestNoneOfferedOnlyInEmptyList` (`internal/component/policy`) | AC-17, AC-19 | |
| `TestNoneAcceptedAtEveryLeaf` (`internal/component/policy`) | AC-21 | |
| `TestEmptyGroupBesideMembers`, `TestSoleEmptyReferenceRefused`, `TestEmptyGroupsOnlyRefusedOnce`, `TestEmptyGroupKeyedList`, `TestEmptyingReferencedGroupRefusedAtLeaf` (`internal/component/policy`) | AC-14 | |
| `TestGroupOwnEmptyListAccepted` (`internal/component/policy`) | AC-20: a group's own empty `cidr` is an empty group | |
| `TestEmptyListKeptAndRefused`, `TestDeleteLastMemberKeepsEmptyList`, `TestOtherLeafListEmptyUnchanged` (`internal/component/config`) | AC-20 | |
| `TestAddressGroupReferenceSource` (`internal/component/policy`) | AC-2 to AC-4, AC-6: own-leaf rule, groups, both fixes | |
| `TestAddressGroupNamePattern` (`internal/component/policy`, scoped tree validator) | AC-11: empty and non-empty groups alike | |
| `TestScopedValidatorLeavesOutOneEntry` (`internal/component/config`) | AC-11: a wildcard-scoped tree validator removes only the entry it names | |
| `TestEveryAddressMemberLeafHasBlock` (an external test package linking every registration) | AC-22 | |
| `TestAddressMemberLeavesReadPolicy` (an external test package of `internal/component/policy`, linking every registration) | AC-15 | |
| `TestListKeyVerbsReachNormalisedEntry` (`internal/component/cli`) | AC-23 | |
| `TestLeftOutDefinitionRefusal`, `TestReferrerRecordNamesDefinition` (`internal/component/config`) | AC-18 | |
| `TestDefinitionBlockReport`, `TestDefinitionCausedBlockReport` (`cmd/ze/hub`) | AC-18: the exact effect, problem, why and fix | |
| `TestAddressGroupKeyedList` (`internal/component/config/yang`, fixture module) | AC-17 | |
| `TestStartLeavesOutBadGroup` (`internal/component/config`, fixture service block) | AC-18, AC-24 | |
| `TestTypedefChainCarriesExtensions` (`internal/component/config/yang/compiler`) | AC-7: a typedef's `ze:reference` and `ze:help` reach the chain of a derived typedef and of a union member | |
| `TestTypedefReferenceReachesLeaf`, `TestTypedefReferenceScopedToBranch`, `TestLeafWithTwoReferencesRefused` (`internal/component/config/yang`), over a fixture module | AC-7, AC-12 | |
| `TestExternalModuleLeafNeedsNoRegistration` (`internal/component/config/yang`, an external fixture module through `CompileExternal`) | AC-26 | |
| `TestAddressGroupInversion`, `TestExternalGroupInversion` | AC-27, polarity-only reload and rollback | |
| `TestExternalProjectionTransition`, `TestProjectionOperationCoverage`, `TestProjectionCompensation`, `TestExternalOwnerBootScope` (`internal/component/plugin/server`) | AC-26 | |
| `TestNormalizeHostByBranchType` (`internal/component/config`) | AC-5, AC-12, AC-16 | |
| `TestParseAddressListAgreesWithCoreRule` (`internal/component/firewall`) | AC-9; the existing `TestParseAddressList*` and `TestParseAddressMatch*` stay as written (AC-8) | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| IPv4 prefix length of a member | 0-32 | 32 | N/A | 33 |
| IPv6 prefix length of a member | 0-128 | 128 | N/A | 129 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `address-group-host-bits` | `test/parse/address-group-host-bits.ci` | AC-2 | |
| `address-group-bare-host` | `test/parse/address-group-bare-host.ci` | AC-1 | |
| `address-group-nested-refused` | `test/parse/address-group-nested-refused.ci` | AC-3 | |
| `address-group-zone-refused` | `test/parse/address-group-zone-refused.ci` | AC-13 | |
| `address-group-none-and-empty` | `test/parse/address-group-none-and-empty.ci` | AC-11, AC-19, and AC-14's accepted empty definitions | |
| `start-leaves-out-bad-address-group` | `test/ui/start-leaves-out-bad-address-group.ci` | AC-18's group report and AC-24: ze starts, the group is left out with its exact report, and `ze doctor` finds it; the referrer half of AC-18 needs a real consumer leaf, so it is proven by `TestDefinitionCausedBlockReport` here and end to end by the first consumer's start `.ci` (`spec-service-source-access-lists.md`) | |
| `firewall-prefix-host-bits-rejected`, `firewall-address-list-rejected` | `test/parse/` (existing, unchanged) | AC-8 | |
| `source-access-unknown-group`, `source-access-group-in-use`, `source-access-empty-group-beside-members` | `test/parse/` (planned by `spec-service-source-access-lists.md` "Phase: Wiring") | AC-4, AC-6, AC-14 end to end | |
| `external-address-group-projection`, `external-address-group-start` | `test/plugin/external-address-group-projection.ci`, `test/plugin/external-address-group-start.ci` using an external declaration and callback fixture | AC-26 query, runtime, reload, restore and boot outcomes | |

## Subsystems changed
- `internal/core/policygroup` - new core leaf: the classification of one address member, the one builder of each member refusal (host bits, zone, not an address), the one covered-member predicate, the definition lookup by kind and name with its two constructors (over a `policy` section, and over a kind-and-name function), the resolution of a list of members into per-family prefixes (`none`, groups holding it, and empty groups named in the answer; unknown, undelivered, resolver error and only-empty as errors), and the member-source registry
- `internal/component/policy` - the `address-member` typedef (`none`, `zt:address`, `member-token`) carrying `ze:reference "policy-address-group"`, the `address-group` list with its `cidr` leaf-list under `policy`, the `policy-address-group` reference source (member rule, `none`, own-leaf rule, group names, empty groups and the sole-empty refusal, left-out groups, the empty-list refusal at consumer leaves), the kind-neutral refusals a later group kind's source reuses, the scoped tree validator refusing a group name `@` cannot reference, and the `policy/address-group[*]` definition block and source projection with read dependency
- `internal/component/config` - the write path: a value or a list key is stored with a bare host as its host prefix when the union branch that accepts it derives from the core `address` typedef, replacing the type-name test (`isPrefixTypeName`, `leafNormalizesHostToPrefix`), the key at `ParseListAddress` and the parser's key paths; a leaf-list of a type whose source answers an empty-list refusal kept present with no member; definition blocks beside service blocks, the left-out definitions handed to the next pass, and an `ExcludedBlock` naming the definition that caused it; a wildcard-scoped tree validator answering the entries it refuses, declaration provenance, snapshot projections, transition builders and participant filtering
- `internal/component/config/yang` - the core `address` typedef in `ze-types.yang`; the reference of a value read from the leaf, else from the union branch of its type that accepts it; completion, the walk, the held-source check and the source-value collection read it; a leaf carrying a reference while its type carries another is refused at schema build; the source is handed the leaf's context (its own extensions, whether the value is a key, the left-out definitions) and asked for its empty-list refusal at a present list with no value
- `internal/component/config/yang/model` - a compiled typedef keeps its own extensions
- `internal/component/config/yang/compiler` - the typedef chain carries each typedef's extensions, as it carries `ze:help`, for compiled-in and external modules alike
- `internal/component/firewall` - the address-list parser takes the classification, the refusal builder and the covered-member predicate from the core leaf and keeps its kernel-set limits and its order of checks; the literal branches of `typedef ip-prefix` become the core `address` typedef
- `cmd/ze/hub` - the start report of a left-out block: a definition block (an address group) is reported as left out, never as a service not started, and a block left out because it names a left-out definition carries that definition's problem and fix and failed declaration attribution
- `internal/component/plugin/server` - endpoint delivery, dependency selection, transaction sections and recovery
- `pkg/plugin/rpc` - optional resolved section and diff payloads
- `internal/core/ipc/yang` - configure section projection in callback YANG, with verify and diff shapes in the RPC types

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `list address-group` with `cidr`, and `typedef address-member` (with `member-token` and the `none` enumeration) in `ze-policy-conf.yang`; `typedef address` in `ze-types.yang`; the firewall typedef's literal branches and callback section projections |
| YANG validation constraints | Yes | The member typedefs and the typedef-carried `ze:reference` |
| YANG custom validators | No | The reference source carries the member rule; the group name is a scoped tree validator, not a `ze:validate` |
| CLI commands/flags | No | No command |
| CLI grammar (keyword before value) | N-A | No command |
| Editor autocomplete | Yes | `@name` and `none` from the reference source, through `ReferenceInstances` |
| Functional test for new RPC/API | Yes | Existing callbacks extended, AC-26 external fixture |
| Pipe completeness | N-A | No command |
| Env var registration | No | Configuration only |
| Doctor check for runtime dependencies | N-A | No runtime dependency: a group is configuration |
| Doctor code per problem class | Yes | Each problem class is a walk refusal with a problem, a why and a fix, and none produces a log line or a report-bus event while running. At the editor commit, reload and `ze config validate` each is refused before it applies, so no doctor check is owed: a host-bits, zone or non-address member; `none` beside a member or as a key; `@name` inside a group; an unknown name; a list of only empty groups; an empty consumer list; a group name `@` cannot reference; a sourced group at a leaf without the reader extension. At start excluded blocks use `doctor-service-not-started` (AC-18). An unscoped external failure uses the startup error with its endpoint and correction (AC-26) |
| Prometheus counters/metrics | No | Nothing runs per packet here |
| BGP family surface | N-A | No BGP family work |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature? | Yes | a `features/` entry for address groups, its level read from `./le feature report`, in phase 4 |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`: `policy address-group` with `cidr`, `none`, an empty group kept ready beside other members, and the sole-empty refusal (phase 4); `docs/architecture/config/yang-config-design.md` section 9 (`zt:address` and `policy:address-member`) and section 4 (a reference on a typedef, scoped to its branch, reaching external modules too) (phase 2) |
| 3 | CLI command added/changed? | No | - |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/process-protocol.md` section and diff field, phase 5 |
| 5 | Plugin added/changed? | Yes | `docs/architecture/plugin/plugin-system.md` delivery and failure attribution, phase 5 |
| 6 | Has a user guide page? | Yes | `docs/guide/route-policy.md` (the `policy` root gains groups, phase 4); `docs/guide/firewall.md` (the member rule's home, phase 1) |
| 7 | Wire format changed? | Yes | `docs/architecture/config/transaction-protocol.md` projected changes and undo, phase 5 |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/plugin-development/schema.md` (phase 5) external import, own roots only, projection JSON by instance, group-only updates, rollback and static reader limits |
| 9 | RFC behavior changed? | No | - |
| 10 | Test infrastructure changed? | No | - |
| 11 | Affects daemon comparison? | Yes | `docs/guide/migrating-from-vyos.md`: a VyOS `address-group` or `network-group` gains `policy address-group` as its target once the firewall consumer lands (consumers-1's phase; named here so the page is not missed) |
| 12 | Internal architecture changed? | Yes | `docs/architecture/core-design.md` 14b (the classification and refusal builders move to the core leaf, phase 1); `internal/component/config/README.md` guidance on typedef extensions, true now only of `ze:validate` (phase 2); `internal/core/README.md` names `internal/core/policygroup` beside `ipsecinventory` as a core-leaf registry (phase 1); `docs/architecture/config/yang-config-design.md` section 4 gains the definition block and the left-out definitions at start (phase 5) |
| 13 | Route metadata keys? | No | - |
| 14 | Prometheus counters? | No | - |
| 15 | Registered inventory changed? | Yes | one reference source and one scoped tree validator; the generated inventories refreshed |
| 16 | Changed source referenced by doc anchors? | Yes | found per phase with `./le doc check all` |
| 17 | Existing docs show examples for this area? | Yes | the firewall guide's host-bits example keeps its words |

## Design presentation

### What changes

An operator can name a list of addresses and prefixes once, under `policy`, writing its members as `cidr [ ... ]`, and refer to it as `@name`. This spec builds the list, its rules and the plumbing every user of it shares; it adds no user of it. A member is a prefix or a single address, written as today in a firewall term: a single address stands for its /32 or /128, and a prefix with host bits is refused with the exact command that fixes it. That rule now lives in one place, and the firewall's parser uses it from there with its words unchanged. Any config leaf whose type is the shared member type accepts `@name`, offers the defined groups on Tab, and refuses an unknown name or the deletion of a group still in use, by one walk at commit, reload and `ze config validate`, with no code in the feature that owns the leaf, and with no registration at all for a leaf an external plugin declares. External programs receive the resolved addresses alongside their own configuration. An invalid service can stay off at boot. An error outside an excludable block refuses startup. The word `none` means nobody, stands alone, and is accepted in any rule. A group may be defined empty and named beside other members, so it can be filled later without touching the rules that name it; a list that names only empty groups, or an empty list, is refused with the fix.

### Before and after

1. Before: no named address list outside a firewall table. After: `policy { address-group noc { cidr [ 198.51.100.0/24 2001:db8:100::/48 192.0.2.7 ]; } }` is accepted and stored with `192.0.2.7/32`.
2. Before: the firewall alone refused `10.0.0.1/24`. After: the same refusal, the same words, for a group member: `policy address-group noc cidr "10.0.0.1/24" has host bits set` ... `Fix: delete policy address-group noc cidr 10.0.0.1/24, then set policy address-group noc cidr 10.0.0.0/24`.
3. After, in a consumer leaf (the first is a service's `allow-from`): `@nco` at commit is refused with "no address group nco is defined ... Fix: set policy address-group nco cidr <prefix>, or delete service dns-resolver allow-from @nco"; Tab after `@` offers `@noc`.
4. After: `delete policy address-group noc` while a service names `@noc` is refused with the same refusal, at that service's leaf.
5. After: `policy address-group standby { }` is accepted. `deny-from [ @standby 10.0.0.0/8 ]` is accepted and blocks 10.0.0.0/8; `set policy address-group standby cidr 192.0.2.7` then makes the same line block that host too. `deny-from [ @standby ]` is refused: "service dns-resolver deny-from names only empty address groups: @standby ... Fix: set policy address-group standby cidr <prefix>, to give it members, or set policy address-group standby cidr none, to mean nobody, or add another member to service dns-resolver deny-from".
6. After: `policy address-group quarantine { cidr [ none ]; }` holds nobody; `allow-from [ none ]` admits nobody; `deny-from [ @quarantine ]` and `deny-from [ none ]` are accepted and block nobody; `[ none 10.0.0.0/8 ]` is refused because `none` stands alone; `allow-from [ ]` is refused with "write `none` if nobody is intended"; an absent `allow-from` still means no restriction.
7. After, at start: a config file whose `service geodns` names a missing group starts ze without GeoDNS and reports why; one whose group holds `10.0.0.1/24` starts ze without that group and without every service that names it, each reported with the member and its fix. A firewall term naming that group (once consumers-1 lands) refuses the start, as any firewall configuration that fails at boot does.
8. Before: a left-out block read "the <service> is not started ... Correct `<block>` as `ze config validate` reports". After, for the group: "error: the address group bad is left out; ze and its other services keep running: policy address-group bad cidr "10.0.0.1/24" has host bits set ... Fix: delete policy address-group bad cidr 10.0.0.1/24, then set policy address-group bad cidr 10.0.0.0/24, then restart ze"; for a service naming it: "The geodns service cannot start: `service geodns` names @bad, the address group this start left out." with the same fix.
9. After: `set policy address-group noc cidr banana` is accepted by the editor's `set` and refused at commit with the non-address refusal and its fix; in a file read at start, `noc` alone is left out and ze starts.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Groups under `firewall`, beside `domain-group` | Ruling 1 places the one named list under `policy`, which every build carries and every plugin can read; ruling 8 moves every named definition there |
| A second registry of named definitions, or one per consumer | Ruling 8's row forbids a consumer keeping its own registry; `policy.Registry` already holds every non-filter list under `policy`, and the delivered section is the same declaration for a forked process |
| Widening this spec to the typed groups (`port`, `interface`, `mark`, `mac`) | Their only consumer is the firewall, whose `set` list consumers-1 already removes and converts; carried with it, they land with the code that reads them, and the generic machinery they need is built here (Scope split) |
| A position provider registry, each leaf's owner registering from Go `init()` the local names and whether its rule blocks traffic (the last revision) | Its two answers went with rulings 6, 7 and 8 (no local names, no blocking distinction), and a Go registration per leaf cannot serve an external plugin's leaf, which would have been refused for every value |
| A static answer declared on each consumer leaf in YANG | Nothing is left for it to declare once the provider's answers are gone; the only per-leaf fact the source reads, the reader extension, is already a YANG extension on the leaf |
| Refusing an empty group at its definition (rulings 3 and 4 as first applied) | Ruling 10's row forbids rejecting an empty group before checking its uses; the refusal moves to a list that names only empty groups |
| Reading an empty group as `none` | Ruling 10 keeps explicit `none` distinct; an empty group beside members contributes nothing, but alone it means nothing, not nobody |
| A per-member timeout or kernel flag on a group's members | C-1: a group is read by user-space consumers that have no timer, and the configured timeout restarts at each firewall apply; the firewall chooses the flags of what it builds (ruling 8) |
| Each consumer leaf carrying both the member type and `ze:reference`, a schema check pairing them | Two declarations per leaf for one fact, and the 2026-12-11 row has a leaf gain groups "by using one shared YANG type that carries the group reference" |
| `address-member` in the core types module `ze-types.yang` | The core module would name a source only the policy component registers, which is config code naming a feature; the typedef lives with its owner. The literal `zt:address`, which names no source, stays in core |
| A policy `InProcessConfigVerifier` judging group members | It runs in `ze config validate` but neither at start nor in the editor commit walk, so two doors would disagree; the reference walk runs at all four |
| A reference asked of every value of a leaf whose union holds the shared type | A keyword branch (`any`) would be judged as a group name and refused; the branch order of RFC 7950 Section 9.12 already picks the instance rule |
| Keeping `isPrefixTypeName` and descending nested unions | A literal list of type names decides the behaviour of a type nobody listed; the branch's typedef identity answers for every type |
| The member type's union refusing a non-address at parse | A parse refusal ends the start before any scoping (`loadConfig`), against core-design row 2026-11-26 |
| A token pattern refusing white space | A quoted value may hold a space, and a refusal by the type at parse would end the start; the source refuses it as a non-address with its fix (AC-24) |
| `min-elements 1` on the group's `cidr` | Refuses an empty group, which ruling 10 allows, and a group fed only by a member source, and its "too few entries" carries no fix |
| Reading `[ ]` as nobody | A second spelling for nobody, which ruling 4 forbids, and indistinguishable today from an absent list, so it would silently change meaning on a round trip |
| Host normalisation declared as a `ze:` extension on the typedef | Two declarations of one fact on the same typedef: its identity already says what it holds; it stays the alternative if a second normalisation needs the same mechanism |
| Rewriting a referrer's unknown-name refusal in the start exclusion | The engine would have to know that `@x` names `policy/address-group[x]`, a feature fact in config code; handing the left-out definitions to the source keeps that knowledge with its owner |
| A scoped tree validator per group name | Registration is static and a group's name is data; the wildcard-scoped validator answers the entries it refuses instead |
| Refusing the whole start for a bad group member | A group named only by an optional service would stop ze from starting, against core-design row 2026-11-26 |
| A scoping mechanism of its own for group failures at start | The service-block exclusion already scopes any walk failure by path and re-walks after each removal |
| Deriving `ConfigReads: policy` from the type | Delivery is declared per registration for every reference source today; deriving it changes every source's registration and the delivery join, a design of its own. Here the declarations are compared by a test, and a missing read fails loud at resolution |
| Groups that name groups | Cycle detection and an order of expansion for no use asked for; a consumer may name several groups |
| The member rule kept in the firewall and imported by others | A component import from every tier, and a core leaf cannot import it |
| A group carrying `ge` and `le` | Ruling 2: the bounds are the prefix-list entry's, and a group stays a list of addresses and prefixes |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Per-entry expiry in static policy groups | Values only. Keep timeout support in the kernel model and reject timed entries during migration. | Decided 2026-12-12, ruling 11 |
| C-2 | Three readings of rulings 7 and 10, shown so Thomas can correct them: `[ @quarantine 10.0.0.0/8 ]` (a group holding `none` beside a prefix) blocks 10.0.0.0/8; `[ @standby @spare ]` (two empty groups and nothing else) is refused as "a sole empty reference"; `[ @standby @quarantine ]` (an empty group beside a group holding `none`) is accepted and means nobody, by `quarantine`'s word | Each reading as stated (recommended), or its opposite; each is one predicate in the source | reading, shown at the presentation |
| C-3 | Typed lists and leaves | `port-group port`, `interface-group interface`, `mark-group mark`, `mac-group mac` | Decided 2026-12-12, decision 2 |

Decided, no longer a choice: what a deny, drop or reject rule does when it names an empty group (Thomas chose "Refuse the commit", ruling 3, now qualified by ruling 10); a blocking rule whose own list is the literal `[ none ]` (the last revision's C-3, decided by ruling 6: accepted). Moot: the last revision's C-1, what `@x` means when it names both a firewall set and a group, since firewall sets no longer exist (ruling 8).

## Implementation Steps

1. **Phase: core leaf** - `internal/core/policygroup`: classification, refusal builders, the covered-member predicate, the definition lookup and its two constructors, resolution (`none`, nobody groups, empty groups, errors), the member-source registry, with their unit tests; `ParseAddressList` calls them in its own order and `networkCovered` is deleted (AC-8, AC-9, AC-10, AC-25).
2. **Phase: typedef reference** - `model.Typedef` keeps its extensions, `emitTypedefChain` emits them, the reference readers take the per-value rule, the two-references refusal; fixture modules, an external one included (AC-7, AC-12, AC-26).
3. **Phase: write path** - `typedef address` in `ze-types.yang`; the firewall typedef's literal branches move to it; normalisation by the accepting branch's type; `isPrefixTypeName` and `leafNormalizesHostToPrefix` deleted (AC-5, AC-16).
4. **Phase: group** - `typedef address-member` (`none`, `zt:address`, `member-token`), `list address-group` with `cidr`, the `policy-address-group` source with the leaf's context, the empty-group rule and the sole-empty refusal, the empty-list refusal and the kept present-empty leaf-list, the group-name scoped tree validator and its wildcard entries, key normalisation at `ParseListAddress`, the pairing tests (AC-1 to AC-4, AC-6, AC-11, AC-13 to AC-15, AC-17, AC-19 to AC-24).
5. **Phase: start** - definition blocks, the left-out definitions handed to the next pass, `ExcludedBlock` naming its cause, the `policy/address-group[*]` definition block, the hub's two report forms (AC-18, AC-24 at start). Include external source projection, SDK and callback schema, section builders, transactions and external reference diagnostics (AC-26).
6. **Phase: first consumer** - this spec closes with `spec-service-source-access-lists.md` "Phase: Wiring", whose `.ci` files prove `@name`, and an empty group beside members, from a real leaf, through `ze config validate`, in process and forked (R-5).

Each phase edits the pages its change makes wrong before the next phase starts.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| One rule | No classification of an address member and no member refusal built outside the core leaf in the changed subsystems, except the firewall set element (`validateCIDRElement`), which consumers-1 removes with the set list |
| One reference rule | Every reader of a reference goes through the per-value rule; no reader still reads only `entry.Extensions` |
| No per-leaf registration | No code path asks the package that owns a leaf of the shared type for anything; an external module's leaf works with none (AC-26) |
| No name list | Host normalisation names no type other than `zt:address` |
| Empty and nobody stay distinct | The walk and the resolution answer name an empty group and a `none` separately; no path turns one into the other |
| Exact refusal | Every refusal is an `opererr` error naming the leaf, why, and the fix |
| Preservation | The firewall tests of AC-8 unchanged |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| The core leaf | its unit tests |
| `policy address-group` | the `test/parse/address-group-*.ci` files |
| The typedef reference | `TestTypedefReferenceReachesLeaf`, `TestTypedefReferenceScopedToBranch`, `TestExternalModuleLeafNeedsNoRegistration` and the first consumer's `.ci` |
| Empty groups beside members | AC-14's unit tests and `source-access-empty-group-beside-members.ci` |
| The firewall unchanged | AC-8's tests |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Fail-open | An unknown name, an undelivered section and a member-source error answer an error, never an empty list; explicit nobody and empty complements retain provenance; a list of only empty groups and an empty consumer list are refused; an empty group beside members contributes exactly nothing and is named in the answer; a missing `policy` read is refused by the pairing test for compiled-in registrations |
| Input validation | Host bits, zone, non-address, nested `@name`, `none` beside members or as a key, the name pattern |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| A-1, A-8 or A-14 broken | Back to DESIGN with the judge: the join or the validator must carry the type's reference to an external leaf, never a per-leaf copy or registration |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The rule for one member is a fact about addresses, not about the firewall; it belongs in core where every parser can reach it, and its refusal is built once with the caller's context as input.
- A group is useful only if a leaf gains it by its type. Putting the reference on the type, scoped to the values its branch accepts, is what keeps "every address match accepts `@name`" true for a leaf nobody has written yet, keyword or not, in this repository or outside it.
- An empty group is a definition, and its emptiness matters only where it is used: judging it at the list that names it is what lets an operator keep a group ready and fill it later.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| `policy address-group` with a `cidr` leaf-list | firewall root; a root of its own; `address` | Rulings 1 and 9 |
| `@name` as the reference spelling | a separate group leaf | The spelling the firewall taught; one leaf-list holds literals and names |
| The reference rides on the member typedef, per branch | per-leaf extension; every value of the leaf | One declaration per fact; keywords stay keywords; external leaves work |
| No per-leaf registration of any kind | position provider registry; a YANG answer per leaf | Rulings 6, 7 and 8 left it no question; external plugins |
| Member checks on the reference walk | a policy verifier | One walk at four doors |
| No nesting | nested groups | Simplicity; no use asked for |
| Resolution answers an error for an unknown or undelivered name, and an empty answer only for `none`, which it names | an empty answer | A silently wrong value must not be reachable |
| URL-fed and DNS-fed members are member sources registered in the core leaf's registry, built here | a firewall set or domain group of its own kind | Rulings 1, 5 and 9: one named list |
| `none` is a type branch, accepted at every position | refused in blocking rules | Rulings 4, 6 and 7 |
| An empty group is valid; a list of only empty groups and an empty consumer list are refused | empty group refused; empty means nobody | Rulings 3, 4 and 10 |
| The one registry is the `policy` section with its in-process index, reached by one lookup keyed by kind | a second registry; a per-consumer resolver | Ruling 8 |
| Typed groups go with the firewall's set removal to consumers-1 | widen this spec | Their one consumer is there; the machinery is generic and built here |
| A static group holds no per-member timeout or kernel flag | members with timeouts | C-1, ruling 11; the firewall chooses flags (ruling 8) |
| Member refusals ride the walk; the type accepts every value | strict union at parse | Core-design row 2026-11-26: a start never ends over one list |
| A left-out group is a definition block, and its referrers carry its fix | the unknown-name refusal at the referrer | The report's fix must be one the operator can act on |

## Known Limitations
- A URL-fed or DNS-fed group needs the remote-group spec's member sources before any consumer can name it.
- Every other leaf and list key of every module is still refused at parse, which ends the start; this spec moves only the shared member type's refusals into the walk (A-26 of `spec-service-source-access-lists.md` names the general case).
- Until `spec-address-group-consumers-1-forwarding.md` lands, a firewall term's `@name` still names only a table set, and the typed groups do not exist.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] No code snippets
- [ ] Subsystems changed names directories, not files
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] The scoped package tests of each changed package, and `./le test functional parse` and `./le test functional ui` for the `.ci` files this spec adds, run by the main thread
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A: configuration only, no protocol peer)

### Closure
- [x] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [x] `/ze-review` gate clean
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only

---

## Implementation Summary

### What Was Implemented
- **Core leaf (`internal/core/policygroup`):** Single address-member classifier (`Classify`), shared refusal builders (`HostBitsError`, `EmptyListError`, `NoneBesideMembersError`, `UnknownGroupError`, `NestedGroupError`, `OnlyEmptyError`), shared covered-member predicates (`Covered`, `Redundant`), kind-neutral definition lookup (`FromSection`, `FromLookup`), per-family resolution (`Resolve`, `ResolveStatic`) preserving explicit `none` (`LiteralNone`, `NobodyGroups`), empty placeholders (`EmptyGroups`), and family inversion (`invert yes` complement via `complementFamily` / `EmptyComplements`), and the member-source registry (`RegisterMemberSource`, `Source`, `ValidName`). `internal/component/firewall/address_list.go` (`ParseAddressList`) now delegates member classification, host-bits refusal building, and covered-member detection to `policygroup`; `networkCovered` was deleted.
- **Typedef-carried `ze:reference` (`internal/component/config/yang`, `model`, `compiler`):** `model.Typedef` keeps `Extensions`; `emitTypedefChain` emits them for both built-in and external modules. Reference readers (`ReferenceForValue`, `ReferenceSources`, `ValidateReferences`, `ReferenceInstances`, `ReferenceSourceValues`, `CheckAllReferenceSourcesRegistered`, `unheldName`) follow typedef chains per accepting union branch in RFC 7950 Section 9.12 order and refuse conflicting references at schema build (`TestTypedefReferenceConflict`). `ReferenceContext` supplies `Leaf`, `IsKey`, `FirstKey`, `LeafListSize`, `SiblingCount`, `Values`, `Completion`, and `LeftOut`.
- **Write path and shared types (`ze-types.yang`, `ze-firewall-conf.yang`, `internal/component/config`):** Added `zt:address` in `ze-types.yang` and moved firewall `typedef ip-prefix` literal branches onto it. Replaced `isPrefixTypeName` and `leafNormalizesHostToPrefix` with branch-type normalization (`zt:address`) on leaf values, leaf-lists, and list keys (`ParseListAddress`, `parser_list.go`, `setparser.go`, `cli/editor_commands.go`). Added explicit empty leaf-list preservation (`EmptyLeafList`, `KeepEmptyList`, `mirrorKeepEmpty`) solely for types whose reference source returns an `EmptyList` refusal.
- **Policy address groups (`internal/component/policy`):** Added `typedef member-token`, `typedef address-member` (`none`, `zt:address`, `member-token` with `ze:reference "policy-address-group"`), and `list address-group` (`cidr`, `invert`) in `ze-policy-conf.yang`. Registered `policy-address-group` context reference source (`addressGroupReference`), entry tree validator (`validateAddressGroup` checking name pattern, single source, and `invert yes` preconditions), wildcard definition block `policy/address-group[*]`, and host projection source (`projectAddressGroup`). Added pairing and boot-hold tests (`TestAddressMemberLeavesReadPolicy`, `TestEveryAddressMemberLeafHasBlock`, `TestPolicyRegistrationHoldsBoot`).
- **Start scoping and hub reporting (`internal/component/config`, `cmd/ze/hub`):** Extended `service_blocks.go` with definition blocks (`RegisterDefinitionBlock`), `ExcludedBlock.Definition`/`Key`/`LeftOut`, `LeftOutBlock`, `soleLeftOutDefinition`, and `externalStartupRefusal` so external plugin reference failures under a shared root refuse startup with endpoint, path, group, cause, and fix without pruning another owner's service block. Updated `cmd/ze/hub/service_not_started.go` (`excludedBlockReport`, `serviceBlockRefusal`) to report excluded definitions as left out, report single-definition referrers carrying the definition's fix, and preserve and deduplicate multiple/sibling causes.
- **External module projection and delivery (`internal/component/config/yang`, `internal/component/config`, `internal/component/plugin/server`, `pkg/plugin/rpc`, `internal/core/ipc/yang`):** Added `ProjectionPlan` (`NewProjectionPlan`, `matchProjectionRoot`, `addressableNodes`, `CheckRoots`, `Reads`, `Project`), optional `resolved` JSON on `rpc.ConfigSection` and `rpc.ConfigDiffSection`, inferred-read tracking separate from ownership, participant-local effective diffs, operation coverage, rollback/compensation restoration, and offline query-mode projection validation.

### Bugs Found/Fixed
- **Round 1 B-1 (`internal/component/config/service_blocks.go`):** `groupScopedFailures` previously allowed an external plugin leaf augmenting a registered compiled-in service block to exclude that compiled-in service block, and pass-2 external left-out failures fell back to pass-1's definition error. Fixed via `ve.Err.ExternalEndpoint != ""` guard in `groupScopedFailures`, `externalStartupRefusal`, and `SectionValidationError.Message`; covered by `TestExternalPluginUnknownGroupUnderRegisteredServiceBlock`, `TestExternalPluginLeftOutGroupUnderSharedRoot`, `TestExternalEndpointNotScopedAndSoleLeftOut`, and `TestExternalPluginFailurePreservesSimultaneousBlockingFailures`.
- **Round 1 I-1 (`internal/component/config/service_blocks.go`, `cmd/ze/hub/service_not_started.go`):** `ExcludedBlock.LeftOut` was previously set whenever any joined cause was a left-out definition, hiding sibling failures or a second left-out definition. Fixed via `soleLeftOutDefinition`, `pureLeftOutCauses`, `leftOutCauseParts`, and `seenLeftOut` deduplication; covered by `TestExcludedBlockMultipleLeftOutDefinitionsClearsLeftOut`, `TestExcludedBlockReportKeepsLeftOutAndSiblingFailures`, and `TestExcludedBlockReportDeduplicatesRepeatedLeftOut`.
- **Round 1 I-2 (`internal/component/config/yang/projection.go`):** `NewProjectionPlan` previously attached every projected leaf only to its top-level root name, rejecting valid sub-root (`service/acme-monitor`) or wildcard (`*`) requests and failing to reject sub-roots below YANG lists. Fixed via `matchProjectionRoot`, `rootMatchSpecificity`, `addressableNodes`, and `neededProjectionRoot`; covered by `TestProjectionPlanSubRootAugment`, `TestProjectionPlanWildcardRoot`, `TestProjectionPlanMissingRootRefusal`, and `TestProjectionPlanRejectsSubRootBelowList`.
- **Round 1 I-3 (`internal/component/policy/address_group.go`, `register_projection.go`, `reference_context.go`, `projection_walk.go`):** Mixed-union lists or keyed lists holding another union branch beside empty groups (e.g. `[ any @standby ]`) failed sole-empty checks, and repeated first empty tokens emitted duplicate refusals. Fixed via `ReferenceContext.SiblingCount`, `emptyChecked` guard, deduplicated `names` in `checkEmptyGroups`, and `emptyGroupProjectionAnswers`; covered by `TestDuplicateEmptyGroupsRefusedOnce`, `TestEmptyGroupBesideOtherUnionBranch`, `TestEmptyGroupKeyedListBesideOtherUnionBranch`, `TestSiblingCountForMixedUnionKeyAndLeafList`, `TestAddressProjectionEmptyGroupBesideOtherUnionBranch`, and `TestAddressProjectionKeyedListEmptyGroupBesideOtherUnionBranch`.
- **Round 1 I-4 (`internal/component/policy/address_pairing_test.go`, `address_holds_boot_test.go`):** Pairing tests carried an overly broad build tag (`ze_bgp && ze_ssh && ze_lg && ze_policyroute && ze_vpp`), skipping them in untagged builds. Removed the tag from `address_pairing_test.go` and split `TestPolicyRegistrationHoldsBoot` into `address_holds_boot_test.go` (`ze_policyroute && ze_vpp`).
- **Round 1 I-5 (`internal/component/firewall/address_list_test.go`):** Added `TestParseAddressListAgreesWithCoreRule` proving AC-9 parity between `firewall.ParseAddressList` and `policygroup.ResolveStatic`.
- **Closure Step 4 doc gap (`docs/architecture/core-design.md`):** Section 14b did not yet cite `internal/core/policygroup` as the shared home of `ParseAddressList`'s member classification and refusal builders; updated with source anchor `internal/core/policygroup/member.go -- Classify, HostBitsError, Covered, Redundant`.

### Documentation Updates
- `features/policy-address-group.md`: created feature declaration (`Level: experimental`, `Scope: partial`, verified via `./le feature report feature policy-address-group`) with source anchors on `ze-policy-conf.yang`, `resolve.go`, `address_group.go`, and `projection.go`.
- `docs/architecture/config/yang-config-design.md`: documented typedef-carried `ze:reference`, `ReferenceContext` (including `SiblingCount`), `KeepEmptyList`, address group membership, definition blocks, external reference projections, and pairing tests (source anchors verified).
- `docs/architecture/plugin/plugin-system.md`: documented external reference projection, inferred read isolation, and external startup failure attribution (source anchors verified).
- `docs/plugin-development/schema.md`: added `## Using Policy Address Groups` covering external import, `WantsConfig` rules, resolved projection JSON schema, group-only reloads, rollback, and static limits (source anchors verified).
- `docs/architecture/core-design.md`: updated Section 14b to note `ParseAddressList` delegates member classification, host-bits refusal building, and covered-member detection to `internal/core/policygroup` (`<!-- source: internal/core/policygroup/member.go -- Classify, HostBitsError, Covered, Redundant -->`).
- `docs/guide/configuration.md`, `docs/guide/route-policy.md`, `docs/architecture/api/process-protocol.md`, `docs/architecture/config/transaction-protocol.md`, `docs/architecture/config/syntax.md`, `docs/architecture/hub-architecture.md`, `docs/architecture/storage-backends.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/guide/plugins.md`, `docs/plugin-development/README.md`, `docs/plugin-development/handlers.md`, `docs/plugin-development/protocol.md`, `docs/functional-tests.md`, `internal/core/README.md`, `ai/doors/config-yang.md`, `ai/INDEX.md`: updated across phases 1–5 with verified source anchors.
- `website/changes/fragments/policy-address-group.md`: added operator-facing news fragment (`topic: Config`, `feature: policy-address-group`).
- `./le doc check all` (run 2026-12-14): Source anchors (`checked 6797 code paths, 969 packages -- all references valid`), Discovery indexes (`checked 16281 code paths, 1144 packages -- all references valid`), Documentation hierarchy (`complete`), Documentation coverage (`passed`), Digest anchors (`checked 3186 anchors across 23 digests, all resolve`). The single reported failure in `./le doc check all` is unrelated to this spec (`internal/le/cli/catalog/catalog.go` wiki catalog drift on `request commit`). `./le doc check links` reported zero broken references on any file touched by this spec.

### Deviations from Plan
- **Test naming in TDD Plan:** `reference_typedef_test.go` uses `TestTypedefReferenceWalk`, `TestTypedefReferenceConflict`, `TestTypedefReferenceRegistration`, `TestTypedefReferenceExternal`, `TestTypedefReferenceContext`, and `TestTypedefReferenceEquivalentBranches` instead of the draft names `TestTypedefReferenceReachesLeaf`, `TestTypedefReferenceScopedToBranch`, and `TestLeafWithTwoReferencesRefused`, covering every assertion planned for AC-7, AC-12, and AC-26. External boot-scope coverage planned as `TestExternalOwnerBootScope` is split into `TestDeclaredProjectionSharedOwner`, `TestExternalPluginUnknownGroupUnderRegisteredServiceBlock`, `TestExternalPluginLeftOutGroupUnderSharedRoot`, `TestExternalEndpointNotScopedAndSoleLeftOut`, and `TestExternalPluginFailurePreservesSimultaneousBlockingFailures`.
- **Sibling spec citation clearing deferred to post-Commit-B closed-citation repair:** The pre-write hook (`internal/le/hookruntime/specrelocation.go`) admits path-to-closed-citation rewrites (`spec-policy-address-group` closed in `<commit-b-sha>`) via `specstatus.Relocated` only after Commit B lands and records the closing SHA in HEAD; before Commit B, editing the 7 citing sibling specs triggers full design-evidence and door reads across unrelated consumer subsystems. Commit B is not blocked by sibling citations, so the sibling citations are repointed cleanly immediately after Commit B using `specpath.ClosedCitation`.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | A-11 assumed a tree-only fix preserves last-member deletion on every path | `Editor.deleteLeafListValue` reaches `Editor.rewriteWholeLeaf`, which wrote a whole-leaf deletion when zero members remained | Phase 4 editor audit and `editor_empty_leaflist_test.go` | Fixed `rewriteWholeLeaf` / draft serialization (`EmptyLeafList = "[ ]"`) and covered with `TestEmptyListDraft`, `TestSessionDeleteLastCIDR`, and `TestDeleteLastMemberKeepsEmptyList` |
| assumption | A-6 assumed a single empty quoted token (`[ "" ]`) stays distinct automatically | `leafListItems` interpreted a scalar empty string as zero values | Phase 4/5 validation testing | Preserved `[ "" ]` as a single malformed token distinct from `[ ]`; covered by `TestEmptyListBlankDraftValue` and `test/ui/start-leaves-out-bad-address-group.ci` |
| approach | `docs/architecture/core-design.md` Section 14b was not updated in Phase 1 to cite `internal/core/policygroup` | Documentation Update Checklist item 12 required updating 14b when member classification and refusal builders moved to the core leaf | Closure Step 4 documentation review | Updated `docs/architecture/core-design.md` Section 14b with `<!-- source: internal/core/policygroup/member.go -- Classify, HostBitsError, Covered, Redundant -->` in Commit A |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| `policy { address-group <name> { cidr [ ... ]; invert ...; } }` | Done | `internal/component/policy/yang/ze-policy-conf.yang` (`list address-group`, `typedef address-member`, `typedef member-token`) | Accepts empty groups, `cidr`, `invert yes/no` |
| Shared member rule and covered-member predicate | Done | `internal/core/policygroup/member.go` (`Classify`, `HostBitsError`, `Covered`, `Redundant`), `refusal.go` | `firewall/address_list.go` delegates here; `networkCovered` removed |
| `@name` syntax, no nesting, `none` keyword | Done | `internal/component/policy/address_group.go` (`addressGroupReference`), `internal/core/policygroup/refusal.go` (`NestedGroupError`, `NoneBesideMembersError`) | `none` stands alone, refused as list key, accepted at all positions |
| Empty groups beside members; sole-empty and empty-list refusals | Done | `internal/component/policy/address_group.go` (`checkEmptyGroups`), `internal/component/config/tree.go` (`EmptyLeafList`, `mirrorKeepEmpty`) | Consumer `[ ]` and last-member delete preserved and refused; group's own `cidr [ ]` allowed |
| Two shared types (`zt:address`, `policy:address-member`) | Done | `internal/component/config/yang/coreyang/ze-types.yang` (`typedef address`), `ze-policy-conf.yang` (`typedef address-member`), `ze-firewall-conf.yang` (`typedef ip-prefix`) | Firewall `ip-prefix` uses `zt:address` |
| Typedef-carried `ze:reference` per union branch | Done | `internal/component/config/yang/model/type.go` (`Typedef.Extensions`), `compiler/emit_type.go` (`emitTypedefChain`), `yang/reference_typedef.go`, `reference_source.go`, `validator_instance.go` | Works for derived typedefs, unions, and external modules; conflicts refused at schema build |
| Leaf context and member-source registry | Done | `internal/component/config/yang/reference_context.go` (`ReferenceContext`), `internal/core/policygroup/source.go` (`RegisterMemberSource`, `Source`) | Duplicate node registration refused; resolver errors propagate |
| List key normalization and editor verbs | Done | `internal/component/config/list_key.go` (`ParseListAddress`), `setparser.go`, `parser_list.go`, `cli/editor_commands.go` | Bare host keys normalize to `/32`/`/128` across `set`/`delete`/`edit`/`deactivate`/`activate` |
| Start scoping, definition blocks, group-name validator, hub reports | Done | `internal/component/config/service_blocks.go` (`RegisterDefinitionBlock`, `excludeInvalidServiceBlocks`, `externalStartupRefusal`), `tree_validators.go`, `internal/component/policy/register_reference.go`, `cmd/ze/hub/service_not_started.go` | Wildcard definition block `policy/address-group[*]`; exact left-out and referrer reports |
| One registry lookup and per-family resolution with inversion | Done | `internal/core/policygroup/resolve.go` (`FromSection`, `FromLookup`, `Resolve`, `ResolveStatic`), `complement.go` (`complementFamily`), `internal/component/policy/registry.go` (`LookupData`) | Distinguishes `LiteralNone`, `NobodyGroups`, `EmptyGroups`, `EmptyComplements` |
| External module projection, inferred reads, reload/rollback/restore, boot attribution | Done | `internal/component/config/yang/projection.go`, `projection_walk.go`, `internal/component/policy/register_projection.go`, `internal/component/config/plugin_verify.go`, `internal/component/plugin/server/` (`startup.go`, `reload_tx.go`, `reload_compensation.go`, `config_tx_bridge.go`, `restore_reload.go`), `pkg/plugin/rpc/types.go`, `internal/core/ipc/yang/ze-plugin-callback.yang` | Read-only `resolved` JSON on requested sections; inferred reads never leak into ownership |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestResolvePerFamily`, `test/parse/address-group-bare-host.ci` | Mixed IPv4/IPv6 accepted, bare host stored as `/32` |
| AC-2 | Done | `TestHostBitsRefusalCovered`, `TestAddressGroupMemberRule`, `test/parse/address-group-host-bits.ci` | Uncovered and covered host-bits refusals match exact wording |
| AC-3 | Done | `TestAddressGroupReferenceSource`, `test/parse/address-group-nested-refused.ci` | Nested `@other` refused with copy/both-groups fix |
| AC-4 | Done | `TestAddressGroupReferenceSource`, `test/parse/source-access-unknown-group.ci` | Unknown `@nco` refused with both fixes; Tab offers `@noc` |
| AC-5 | Done | `TestClassifyMember`, `TestNormalizeHostByBranchType`, `TestAddressGroupMemberRule` | Consumer leaf refuses host bits and normalizes bare host to `/32` |
| AC-6 | Done | `TestAddressGroupReferenceSource`, `test/parse/source-access-group-in-use.ci`, `TestStartLeavesOutBadGroup` | Deleting referenced group refused; unreferenced deleted; start leaves out bad block |
| AC-7 | Done | `TestTypedefReferenceWalk`, `TestTypedefReferenceConflict`, `TestTypedefReferenceRegistration` | Derived typedef inherits reference; conflicting leaf reference refused |
| AC-8 | Done | `TestParseAddressListRefusals`, `TestParseAddressListRefusesNoMember`, `TestParseAddressListEntryCap`, `TestParseAddressMatchRejectsHostBits`, `TestParseAddressMatchNormalizesBareHost`, `test/parse/firewall-prefix-host-bits-rejected.ci`, `test/parse/firewall-address-list-rejected.ci` | Existing firewall tests pass unchanged |
| AC-9 | Done | `TestCoveredPredicateShared`, `TestParseAddressListAgreesWithCoreRule` | Core, policy source, and firewall parser agree; `networkCovered` removed |
| AC-10 | Done | `TestResolvePerFamily`, `TestResolveFromDecodedSection`, `TestResolveFromLookupData`, `TestResolveUnknownNameIsError`, `TestResolveNone`, `TestResolveNamesNobodyGroup`, `TestResolveNamesEmptyGroup`, `TestResolveOnlyEmptyIsError`, `TestResolveAbsentSectionIsError` | Section and `LookupData` parity; errors on unknown/only-empty/absent section |
| AC-11 | Done | `TestAddressGroupNamePattern`, `TestScopedValidatorLeavesOutOneEntry`, `TestStartLeavesOutMalformedNames`, `test/parse/address-group-none-and-empty.ci` | Invalid names (`-x`, `-y`) refused even when empty and isolated individually at start |
| AC-12 | Done | `TestTypedefReferenceWalk`, `TestAddressGroupUnionCompletion`, `TestNormalizeHostByBranchType`, `TestEmptyGroupBesideOtherUnionBranch` | Earlier union branch (`any`) bypassed by source; completion includes `any`, `none`, `@noc` |
| AC-13 | Done | `TestAddressGroupMemberRule`, `test/parse/address-group-zone-refused.ci` | Zoned IPv6 accepted at set, refused at commit/validate with host prefix fix |
| AC-14 | Done | `TestEmptyGroupBesideMembers`, `TestSoleEmptyReferenceRefused`, `TestEmptyGroupsOnlyRefusedOnce`, `TestDuplicateEmptyGroupsRefusedOnce`, `TestEmptyGroupKeyedList`, `TestEmptyingReferencedGroupRefusedAtLeaf`, `test/parse/source-access-empty-group-beside-members.ci` | Empty placeholder accepted beside members; sole-empty refused once |
| AC-15 | Done | `TestAddressMemberLeavesReadPolicy` (`internal/component/policy/address_pairing_test.go`) | Every linked registration with an `address-member` leaf reads `policy` |
| AC-16 | Done | `TestNormalizeHostByBranchType`, `TestParseAddressMatchNormalizesBareHost` | `zt:address` branch normalizes; non-`zt:address` union does not; `isPrefixTypeName` deleted |
| AC-17 | Done | `TestAddressListKeyStorage`, `TestAddressGroupKeyedList`, `TestAddressGroupCoveredKey`, `TestNoneRefusedAsKey` | List keys normalize bare host, always suggest rename on host bits, refuse `none` |
| AC-18 | Done | `TestLeftOutDefinitionRefusal`, `TestReferrerRecordNamesDefinition`, `TestStartLeavesOutBadGroup`, `TestDefinitionBlockReport`, `TestDefinitionCausedBlockReport`, `TestExcludedBlockReportKeepsLeftOutAndSiblingFailures`, `TestExcludedBlockReportDeduplicatesRepeatedLeftOut`, `test/ui/start-leaves-out-bad-address-group.ci`, `test/plugin/source-access-start-bad-definition.ci` | Exact left-out definition and referrer reports in log and `ze doctor` |
| AC-19 | Done | `TestNoneStandsAlone`, `TestNoneOfferedOnlyInEmptyList`, `test/parse/address-group-none-and-empty.ci` | `none` stands alone and completes only in empty lists |
| AC-20 | Done | `TestGroupOwnEmptyListAccepted`, `TestEmptyListKeptAndRefused`, `TestDeleteLastMemberKeepsEmptyList`, `TestOtherLeafListEmptyUnchanged`, `TestSessionDeleteLastCIDR` | Present empty consumer list kept and refused; group `cidr [ ]` accepted; other leaf-lists unchanged |
| AC-21 | Done | `TestNoneAcceptedAtEveryLeaf` | `none`, `@quarantine`, and `[ @quarantine 10.0.0.0/8 ]` accepted identically at allow and deny leaves |
| AC-22 | Done | `TestEveryAddressMemberLeafHasBlock`, `TestPolicyRegistrationHoldsBoot` | Every linked `address-member` leaf sits under a service/definition block or `HoldsBoot` root |
| AC-23 | Done | `TestListKeyVerbsReachNormalisedEntry` (`internal/component/cli/editor_address_key_test.go`) | `delete`, `edit`, `deactivate`, `activate` reach normalized `/32` key via bare host |
| AC-24 | Done | `TestAddressGroupQuotedMember`, `TestStartLeavesOutSeveralDefinitions`, `TestEmptyListBlankDraftValue`, `test/ui/start-leaves-out-bad-address-group.ci` | `banana`, `10.0.0.0/33`, `"10.0.0.0 /8"`, and `[ "" ]` isolated at start with non-address refusal |
| AC-25 | Done | `TestMemberSourceRegistry`, `TestMemberSourceDuplicateRefused`, `TestMemberSourceErrorIsResolutionError`, `TestAddressGroupSourcedMember`, `TestAddressGroupSourcedDefinition` | Registered member source accepted as non-empty; duplicate refused; resolver error propagates |
| AC-26 | Done | `TestTypedefReferenceExternal`, `TestExternalModuleLeafNeedsNoRegistration`, `TestDeclaredProjectionRequiresRoot`, `TestDeclaredProjectionOffline`, `TestDeclaredProjectionSharedOwner`, `TestExternalPluginUnknownGroupUnderRegisteredServiceBlock`, `TestExternalPluginLeftOutGroupUnderSharedRoot`, `TestExternalEndpointNotScopedAndSoleLeftOut`, `TestExternalPluginFailurePreservesSimultaneousBlockingFailures`, `TestProjectionPlanSubRootAugment`, `TestProjectionPlanWildcardRoot`, `TestProjectionPlanMissingRootRefusal`, `TestProjectionPlanRejectsSubRootBelowList`, `TestExternalProjectionTransition`, `TestProjectionOperationCoverage`, `TestProjectionCompensation`, `test/plugin/external-address-group-{query,start,projection,commit,restore}.ci` | External module validation, Tab completion, host projection, inferred-read isolation, reload/rollback/restore, and shared-root boot refusal |
| AC-27 | Done | `TestAddressGroupInversion`, `TestAddressGroupInvertRequiresMembers`, `TestExternalGroupInversion`, `test/plugin/external-address-group-commit.ci` | Disjoint family complement matches compiled and external views; full-family empty complement tracked; invalid inversions and two-source groups refused |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestClassifyMember`, `TestHostBitsRefusalCovered`, `TestCoveredPredicateShared` | Done | `internal/core/policygroup/member_test.go` | Verified green (`-race`) |
| `TestResolvePerFamily`, `TestResolveUnknownNameIsError`, `TestResolveFromDecodedSection`, `TestResolveFromLookupData`, `TestResolveNone`, `TestResolveNamesNobodyGroup`, `TestResolveNamesEmptyGroup`, `TestResolveOnlyEmptyIsError`, `TestResolveAbsentSectionIsError` | Done | `internal/core/policygroup/resolve_test.go` | Verified green (`-race`) |
| `TestMemberSourceRegistry`, `TestMemberSourceDuplicateRefused`, `TestMemberSourceErrorIsResolutionError`, `TestAddressGroupInversion` | Done | `internal/core/policygroup/resolve_test.go` | Verified green (`-race`) |
| `TestNoneStandsAlone`, `TestNoneRefusedAsKey`, `TestNoneOfferedOnlyInEmptyList`, `TestNoneAcceptedAtEveryLeaf`, `TestEmptyGroupBesideMembers`, `TestSoleEmptyReferenceRefused`, `TestEmptyGroupsOnlyRefusedOnce`, `TestEmptyGroupKeyedList`, `TestEmptyingReferencedGroupRefusedAtLeaf`, `TestGroupOwnEmptyListAccepted`, `TestAddressGroupReferenceSource`, `TestAddressGroupNamePattern` | Done | `internal/component/policy/address_group_test.go` | Verified green (`-race`) plus Round 1 regression tests |
| `TestEmptyListKeptAndRefused`, `TestDeleteLastMemberKeepsEmptyList`, `TestOtherLeafListEmptyUnchanged` | Done | `internal/component/config/empty_leaflist_test.go` | Verified green |
| `TestScopedValidatorLeavesOutOneEntry` | Done | `internal/component/config/definition_blocks_test.go` | Verified green (`-race`) |
| `TestEveryAddressMemberLeafHasBlock`, `TestAddressMemberLeavesReadPolicy` | Done | `internal/component/policy/address_pairing_test.go` | Verified green in both tagged and untagged builds (`-race`) |
| `TestPolicyRegistrationHoldsBoot` | Done | `internal/component/policy/address_holds_boot_test.go` | Verified green with full feature tags (`-race`) |
| `TestListKeyVerbsReachNormalisedEntry`, `TestAddressGroupKeyedList` | Done | `internal/component/cli/editor_address_key_test.go` | Verified in CLI package |
| `TestLeftOutDefinitionRefusal`, `TestReferrerRecordNamesDefinition`, `TestStartLeavesOutBadGroup` | Done | `internal/component/config/definition_start_test.go` | Verified green (`-race`) |
| `TestDefinitionBlockReport`, `TestDefinitionCausedBlockReport` | Done | `cmd/ze/hub/definition_report_test.go` | Verified with hub report tests |
| `TestTypedefReferenceWalk`, `TestTypedefReferenceConflict`, `TestTypedefReferenceRegistration`, `TestTypedefReferenceExternal`, `TestTypedefReferenceContext`, `TestTypedefReferenceEquivalentBranches` | Done | `internal/component/config/yang/reference_typedef_test.go` | Covers planned typedef-chain, branch-scoping, and conflict tests (see Deviations); verified green (`-race`) |
| `TestExternalModuleLeafNeedsNoRegistration` | Done | `internal/component/plugin/server/external_address_projection_test.go` | Verified green |
| `TestExternalProjectionTransition`, `TestProjectionOperationCoverage`, `TestProjectionCompensation`, `TestExternalGroupInversion` | Done | `internal/component/plugin/server/reload_projection_test.go`, `reload_projection_operation_test.go` | Covers AC-26/AC-27 transitions, coverage, compensation, inversion |
| `TestDeclaredProjectionSharedOwner`, `TestExternalPluginUnknownGroupUnderRegisteredServiceBlock`, `TestExternalPluginLeftOutGroupUnderSharedRoot`, `TestExternalEndpointNotScopedAndSoleLeftOut`, `TestExternalPluginFailurePreservesSimultaneousBlockingFailures` | Done | `internal/component/config/declared_projection_test.go`, `external_start_scope_test.go`, `definition_blocks_test.go` | Covers planned `TestExternalOwnerBootScope`; verified green (`-race`) |
| `TestNormalizeHostByBranchType` | Done | `internal/component/config/address_write_test.go` | Verified green |
| `TestParseAddressListAgreesWithCoreRule` | Done | `internal/component/firewall/address_list_test.go` | Verified green (`-race`) beside unchanged AC-8 firewall tests |
| Functional `.ci` suite (`address-group-*`, `start-leaves-out-bad-address-group`, `firewall-*-rejected`, `source-access-*`, `external-address-group-*`) | Done | `test/parse/`, `test/ui/`, `test/plugin/` | All `.ci` files present and verified against spec claims; owed main-thread run commands listed |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/core/policygroup/` (`member.go`, `refusal.go`, `context.go`, `source.go`, `resolve.go`, `complement.go`, `*_test.go`) | Done | New core leaf, zero component imports |
| `internal/component/policy/` (`yang/ze-policy-conf.yang`, `address_group.go`, `register.go`, `register_reference.go`, `register_projection.go`, `address_*_test.go`) | Done | Group schema, reference source, scoped validator, definition block, projection source, pairing and boot-hold tests |
| `internal/component/config/yang/` (`coreyang/ze-types.yang`, `coreyang/ze-extensions.yang`, `model/type.go`, `compiler/emit_type.go`, `reference_typedef.go`, `reference_context.go`, `reference_source.go`, `reference_instances.go`, `validator_instance.go`, `projection.go`, `projection_walk.go`, `*_test.go`) | Done | Typedef extensions, per-branch reference resolution, projection planning and walk |
| `internal/component/config/` (`service_blocks.go`, `validate_sections.go`, `tree_validators.go`, `tree.go`, `setparser.go`, `list_key.go`, `parser_list.go`, `plugin_verify.go`, `declared_schemas.go`, `storage/cli/cmd_restore.go`, `*_test.go`) | Done | Branch normalization, empty leaf-list preservation, definition blocks, external boot refusal, section/diff projection builders |
| `internal/component/firewall/` (`address_list.go`, `address_list_test.go`, `yang/ze-firewall-conf.yang`) | Done | Delegates member rule to `policygroup`; `networkCovered` removed; `typedef ip-prefix` uses `zt:address` |
| `cmd/ze/hub/` (`service_not_started.go`, `main.go`, `declared_plugins.go`, `doctor_codes.go`, `*_test.go`) | Done | Definition-block and referrer startup reports, deduplicated mixed-cause reporting |
| `internal/component/plugin/server/`, `pkg/plugin/rpc/`, `internal/core/ipc/yang/` | Done | Optional `resolved` JSON on `ConfigSection`/`ConfigDiffSection`, inferred-read tracking, participant-local reload/rollback/restore delivery |
| `features/policy-address-group.md`, `website/changes/fragments/policy-address-group.md`, `docs/` | Done | Feature declaration, operator news fragment, architecture/guide/plugin-dev docs |

### Audit Summary
- **Total items:** 27 ACs, 11 Task requirements, 18 TDD test groups, 8 subsystem file groups
- **Done:** 27/27 ACs, 11/11 Task requirements, 18/18 TDD test groups, 8/8 file groups
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (recorded in Deviations: renamed test identifiers covering identical assertions; post-Commit-B closed-citation repair for sibling specs)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Shared `policy address-group` definition with `cidr`, bare-host normalization, host-bits/zone/nested refusals, `none`, empty placeholders, and `invert yes` | Unit + functional `.ci` | `internal/core/policygroup` unit suite (`job-unit-pkg-014c4e36.log`, `-race` exit 0), `internal/component/policy` full suite (`job-unit-pkg-ded3efaf.log`, `-race` exit 0), `test/parse/address-group-bare-host.ci`, `test/parse/address-group-host-bits.ci`, `test/parse/address-group-nested-refused.ci`, `test/parse/address-group-zone-refused.ci`, `test/parse/address-group-none-and-empty.ci` |
| Single member rule and covered-member predicate shared with firewall without altering firewall refusals | Unit + parity + functional `.ci` | `internal/component/firewall` `^TestParseAddress` suite including `TestParseAddressListAgreesWithCoreRule` (`job-unit-pkg-de6fed07.log`, `-race` exit 0), `networkCovered` absent from `internal/component/firewall/`, `test/parse/firewall-prefix-host-bits-rejected.ci`, `test/parse/firewall-address-list-rejected.ci` |
| Typedef-carried `ze:reference` per union branch reaching built-in and external modules with no per-leaf Go registration | Unit + functional `.ci` | `internal/component/config/yang` full suite (`job-unit-pkg-5ff3bfc3.log`, `-race` exit 0), `TestAddressMemberLeavesReadPolicy` and `TestEveryAddressMemberLeafHasBlock` in tagged (`job-unit-pkg-ded3efaf.log`) and untagged (`job-unit-pkg-2ab06c14.log`) builds, `test/parse/source-access-unknown-group.ci`, `test/parse/source-access-empty-group-beside-members.ci`, `test/parse/source-access-group-in-use.ci` |
| Startup isolation of bad address groups as definition blocks with actionable `doctor-service-not-started` reports and preserved boot-hold for unscoped/external/policy-root failures | Unit + functional `.ci` | `internal/component/config` AC-26 startup scoping suite (`job-unit-pkg-4bd92eee.log`, `-race` exit 0), `TestPolicyRegistrationHoldsBoot` (`job-unit-pkg-ded3efaf.log`, `-race` exit 0), `cmd/ze/hub` report tests, `test/ui/start-leaves-out-bad-address-group.ci`, `test/plugin/source-access-start-bad-definition.ci` |
| External plugin host projection (`resolved` JSON) across query, configure, commit, SIGHUP reload, rollback, compensation, and restore without leaking `policy` ownership | Unit + functional `.ci` | `TestProjectionPlan*`, `TestExternalProjectionTransition`, `TestProjectionOperationCoverage`, `TestProjectionCompensation`, `TestExternalGroupInversion`, `test/plugin/external-address-group-query.ci`, `test/plugin/external-address-group-start.ci`, `test/plugin/external-address-group-projection.ci`, `test/plugin/external-address-group-commit.ci`, `test/plugin/external-address-group-restore.ci` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none (all AC-1..AC-27 foundation work is complete; downstream consumers and live `dns`/`url`/`country`/`dynamic` sources were explicitly out of scope from design) | Out of scope for foundation spec | `plan/post-release/features/spec-service-source-access-lists.md`, `plan/post-release/features/spec-address-group-consumers-1-forwarding.md`, `plan/post-release/features/spec-address-group-consumers-2-bgp-policy.md`, `plan/post-release/features/spec-address-group-consumers-3-services-protocols.md`, `plan/post-release/features/spec-firewall-remote-group.md`, `plan/post-release/features/spec-firewall-geoip-set.md`, `plan/post-release/features/spec-firewall-dynamic-address-group.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/policy-address-group-07c24f72-a2e3-454a-bd90-05a536518ff9.md` |
| `./le spec review check` | `review_gate: OK (128 code files, clean, hashes match tmp/review/policy-address-group-07c24f72-a2e3-454a-bd90-05a536518ff9.md)` |
| Rounds | 2 (Round 1 independent review `6834e737` found 1 BLOCKER, 5 ISSUEs, 2 NOTEs; all fixed; Round 2 independent review `97734409` returned CLEAN with 0 BLOCKER, 0 ISSUE; independent closure verification over full 128-file population confirmed CLEAN + Go style pass clean) |
| Reviewer lenses used | logic+wiring, security+edge-cases, spec-completeness+design-documents+go-style |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| B-1 | BLOCKER | External plugin leaf augmenting a registered compiled-in service block could exclude that service block at startup, and pass-2 external left-out failures fell back to pass-1's definition error | `internal/component/config/service_blocks.go` (`groupScopedFailures`, `excludeInvalidServiceBlocks`), `validate_sections.go` (`SectionValidationError.Message`) | Refused scoping any `ExternalEndpoint != ""` error in `groupScopedFailures`, added `externalStartupRefusal` preserving simultaneous blocking failures, prefixed external endpoint in `SectionValidationError.Message`, added `external_start_scope_test.go` |
| I-1 | ISSUE | `ExcludedBlock.LeftOut` was set whenever any joined cause wrapped a left-out definition, dropping sibling failures or a second left-out definition from the hub startup report | `internal/component/config/service_blocks.go` (`excludeInvalidServiceBlocks`), `cmd/ze/hub/service_not_started.go` (`excludedBlockReport`, `serviceBlockRefusal`) | Added `soleLeftOutDefinition`, `LeftOutBlock`, `pureLeftOutCauses`, `leftOutCauseParts`, and `seenLeftOut` deduplication; added tests in `definition_blocks_test.go`, `external_start_scope_test.go`, `service_not_started_test.go` |
| I-2 | ISSUE | `NewProjectionPlan` attached projected leaves only to top-level root names, breaking valid sub-root (`service/acme-monitor`) and wildcard (`*`) requests and not refusing sub-roots below YANG lists | `internal/component/config/yang/projection.go` (`NewProjectionPlan`, `CheckRoots`) | Added `matchProjectionRoot`, `rootMatchSpecificity`, `addressableNodes`, `neededProjectionRoot`; added four unit tests in `projection_test.go` |
| I-3 | ISSUE | Mixed-union leaf-lists and keyed lists (`[ any @standby ]`) failed sole-empty validation and projection, and repeated first empty tokens emitted duplicate refusals | `internal/component/config/yang/reference_context.go`, `projection_walk.go`, `internal/component/policy/address_group.go`, `register_projection.go` | Added `ReferenceContext.SiblingCount`, `emptyChecked` guard, deduplicated `names` in `checkEmptyGroups`, and `emptyGroupProjectionAnswers`; added regression tests in `projection_test.go`, `address_group_test.go`, `address_projection_test.go` |
| I-4 | ISSUE | `address_pairing_test.go` carried a 5-tag build constraint that skipped `TestAddressMemberLeavesReadPolicy` and `TestEveryAddressMemberLeafHasBlock` in untagged builds | `internal/component/policy/address_pairing_test.go` | Removed build tag from `address_pairing_test.go` and moved `TestPolicyRegistrationHoldsBoot` into `address_holds_boot_test.go` (`ze_policyroute && ze_vpp`) |
| I-5 | ISSUE | Missing table-driven parity test asserting `firewall.ParseAddressList` agrees with `policygroup.ResolveStatic` (AC-9) | `internal/component/firewall/address_list_test.go` | Added `TestParseAddressListAgreesWithCoreRule` |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/core/policygroup/` (`member.go`, `refusal.go`, `context.go`, `source.go`, `resolve.go`, `complement.go`) | Yes | Tracked in commit `a2793218ec`, verified via `git log` and `read_file` |
| `internal/component/config/external_start_scope_test.go` | Yes | Read in full; verifies AC-26 external startup scoping and multi-definition exclusion |
| `internal/component/policy/address_holds_boot_test.go` | Yes | Read in full; `TestPolicyRegistrationHoldsBoot` (`//go:build ze_policyroute && ze_vpp`) |
| `features/policy-address-group.md` | Yes | Read in full; `./le feature report feature policy-address-group` exits 0 (`experimental`, `partial`) |
| `website/changes/fragments/policy-address-group.md` | Yes | Written in closure; front matter (`spec`, `topic: Config`, `feature: policy-address-group`) and 6 fixed headings |
| `test/parse/address-group-{bare-host,host-bits,nested-refused,none-and-empty,zone-refused}.ci` | Yes | `ls -la` confirmed all 5 files present (894–1398 bytes) |
| `test/ui/start-leaves-out-bad-address-group.ci` | Yes | `ls -la` confirmed present (3683 bytes) |
| `test/parse/source-access-{unknown-group,group-in-use,empty-group-beside-members}.ci` | Yes | `ls -la` confirmed all 3 files present (1185–1922 bytes) |
| `test/plugin/source-access-start-bad-definition.ci` | Yes | `ls -la` confirmed present (2466 bytes) |
| `test/plugin/external-address-group-{commit,projection,query,restore,start}.ci` | Yes | `ls -la` confirmed all 5 files present (2973–4712 bytes) |
| `test/parse/firewall-{prefix-host-bits-rejected,address-list-rejected}.ci` | Yes | `ls -la` confirmed both unchanged files present (2877–2881 bytes) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-3 | Mixed-family group, bare host `/32`, host-bits covered/uncovered fix, nested `@other` refused | `job-unit-pkg-014c4e36.log` (`policygroup`, exit 0), `job-unit-pkg-ded3efaf.log` (`policy`, exit 0), `test/parse/address-group-{bare-host,host-bits,nested-refused}.ci` read |
| AC-4..AC-6 | Consumer leaf `@noc`/`@nco`, host normalization, deletion-in-use refusal, startup scoping | `job-unit-pkg-ded3efaf.log` (`TestAddressGroupReferenceSource`), `test/parse/source-access-{unknown-group,group-in-use}.ci` read |
| AC-7, AC-12 | Typedef-carried `ze:reference` per union branch, conflict refusal, completion with sibling union branch | `job-unit-pkg-5ff3bfc3.log` (`config/yang` full suite including `reference_typedef_test.go`, exit 0), `TestEmptyGroupBesideOtherUnionBranch` (`job-unit-pkg-ded3efaf.log`) |
| AC-8, AC-9 | Firewall refusals preserved verbatim; parity with `policygroup`; `networkCovered` removed | `job-unit-pkg-de6fed07.log` (`firewall` `^TestParseAddress` including `TestParseAddressListAgreesWithCoreRule`, exit 0); `git grep networkCovered internal/component/firewall/` returned 0 hits |
| AC-10, AC-25 | Per-family resolution over decoded section and `LookupData`, `none`/nobody/empty/absent-section errors, member-source registry | `job-unit-pkg-014c4e36.log` (`internal/core/policygroup` full suite, exit 0), `TestAddressGroupSourcedMember`/`TestAddressGroupSourcedDefinition` (`job-unit-pkg-ded3efaf.log`) |
| AC-11, AC-13, AC-14, AC-19..AC-21 | Group-name validator, zone refusal, empty placeholders beside members, `none` rules, kept empty leaf-list | `job-unit-pkg-ded3efaf.log` (`policy` full suite, exit 0), `test/parse/address-group-{zone-refused,none-and-empty}.ci` and `test/parse/source-access-empty-group-beside-members.ci` read |
| AC-15, AC-22 | Linked `address-member` leaves read `policy` and sit under a block or `HoldsBoot` root | `job-unit-pkg-ded3efaf.log` (full feature tags: `TestPolicyRegistrationHoldsBoot`, `TestAddressMemberLeavesReadPolicy`, `TestEveryAddressMemberLeafHasBlock`, exit 0) and `job-unit-pkg-2ab06c14.log` (untagged build pairing tests, exit 0) |
| AC-16, AC-17, AC-23 | Branch-type `zt:address` normalization (no `isPrefixTypeName`/`leafNormalizesHostToPrefix`), keyed list normalization and editor verbs | `git grep "isPrefixTypeName\|leafNormalizesHostToPrefix" internal/` returned 0 hits; `TestNormalizeHostByBranchType`, `TestAddressListKeyStorage`, `TestListKeyVerbsReachNormalisedEntry`, `TestAddressGroupKeyedList` verified in source |
| AC-18, AC-24 | Startup definition-block isolation, referrer reports carrying definition fix, malformed/quoted/blank tokens | `job-unit-pkg-4bd92eee.log` (`config` startup scoping suite, exit 0), `test/ui/start-leaves-out-bad-address-group.ci` and `test/plugin/source-access-start-bad-definition.ci` read |
| AC-26, AC-27 | External module validation, Tab completion, host projection across query/start/commit/reload/restore, shared-root boot refusal, `invert yes` | `job-unit-pkg-4bd92eee.log` (`external_start_scope_test.go`), `job-unit-pkg-5ff3bfc3.log` (`projection_test.go`), `job-unit-pkg-ded3efaf.log` (`address_projection_test.go`), `test/plugin/external-address-group-{query,start,projection,commit,restore}.ci` read |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze config validate` host-bits refusal and covered delete-only fix | `test/parse/address-group-host-bits.ci` | Yes (read in full: validates `10.0.0.1/24`, `[ 10.0.0.0/8 10.0.0.1/24 ]`, `10.0.0.0/24`) |
| `ze config validate` and `show config dump` bare host `/32` normalization | `test/parse/address-group-bare-host.ci` | Yes (read in full: asserts `"192.0.2.7/32"` present and `"192.0.2.7"` absent) |
| `ze config validate` nested `@other` refusal | `test/parse/address-group-nested-refused.ci` | Yes (read in full: asserts nested refused with copy/both-groups fix) |
| `ze config validate` zoned IPv6 refusal | `test/parse/address-group-zone-refused.ci` | Yes (read in full: asserts `fe80::1%eth0` refused with `fe80::1/128` fix) |
| `ze config validate` empty groups, `none`, mixed `none`, invalid group names | `test/parse/address-group-none-and-empty.ci` | Yes (read in full: checks `standby { }`, `cidr [ ]`, `noc-1_a`, mixed `none`, `-x`, `-y`) |
| `ze start` and `ze doctor` leaving out bad/typo/long/spaced/blank address groups | `test/ui/start-leaves-out-bad-address-group.ci` | Yes (read in full: checks `doctor-service-not-started`, exact definition reports, `good` kept, strict validate still refuses) |
| Consumer leaf unknown `@nco` and deletion-in-use through `ze config validate` | `test/parse/source-access-unknown-group.ci`, `test/parse/source-access-group-in-use.ci` | Yes (read in full: exercises real `service dns-resolver allow-from` leaf) |
| Consumer leaf empty group beside members and sole-empty refusal | `test/parse/source-access-empty-group-beside-members.ci` | Yes (read in full: exercises `deny-from [ @standby 10.0.0.0/8 ]`, `[ @standby ]`, and filled `standby`) |
| Startup referrer exclusion naming left-out definition | `test/plugin/source-access-start-bad-definition.ci` | Yes (read in full: exercises `dns-resolver` naming `@broken`, verifies resolver stays down and `ze doctor` carries definition fix) |
| Firewall term host-bits refusal through `ze config validate` | `test/parse/firewall-prefix-host-bits-rejected.ci` | Yes (read in full: unchanged, exercises IPv4/IPv6 `source-address` and `destination-address`) |
| External module query, configure, live commit/Tab/inversion, SIGHUP reload, and restore | `test/plugin/external-address-group-{query,start,projection,commit,restore}.ci` | Yes (all 5 read in full: verify `resolved` JSON, no `root=policy`, exact verify/apply counts, inversion, refusal rollback, and Tab completion) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `compiler/emit_type.go` (`emitTypedefChain`) emits typedef extensions for external modules compiled through `CompileExternal`; proven by `TestTypedefReferenceExternal` and `test/plugin/external-address-group-query.ci` |
| A-2 | confirmed | `ValidateCustomSections` runs the reference walk at commit (`cli/validator.go`), validate (`config/cli/cmd_validate.go`), reload and start (`config/loader.go`) |
| A-3 | confirmed | `policy/address-group[*]` registered as definition block in `internal/component/policy/register_reference.go`; `excludeInvalidServiceBlocks` isolates bad groups in pass 1 and fails referrers in pass 2 (`TestReferrerRecordNamesDefinition`) |
| A-4 | confirmed | `addressGroupReference` receives root, data path, and `ReferenceContext` with sibling values and list keys (`TestEmptyGroupKeyedList`, `TestEmptyGroupCompositeKeys`) |
| A-5 | confirmed | Set leaf-list deduplication confirmed (`TestParserLeafListRepeatedStatements`, `TestParserOrderedLeafListPreservesDuplicates`); repeated empty refs in ordered lists deduplicated in `checkEmptyGroups` (`TestDuplicateEmptyGroupsRefusedOnce`) |
| A-6 | broken (corrected) | Single empty token `[ "" ]` collapsed to scalar empty string in `leafListItems`; fixed to preserve `[ "" ]` as one malformed token distinct from `[ ]` (`TestEmptyListBlankDraftValue`, `TestStartLeavesOutSeveralDefinitions`, `test/ui/start-leaves-out-bad-address-group.ci`) |
| A-7 | confirmed | `yang_schema.go` records `zt:address` derivation per union member from compiled `TypedefChain` (`TestNormalizeHostByBranchType`) |
| A-8 | confirmed | `PublishExternalModules` / `PublishExternalDeclarations` join external modules into the published schema walked by `ValidateCustomSections` (`TestDeclaredProjectionOffline`, `TestDeclaredProjectionSharedOwner`) |
| A-9 | confirmed | Added key normalization at `ParseListAddress` and parser key paths (`TestAddressListKeyStorage`, `TestAddressGroupKeyedList`, `TestListKeyVerbsReachNormalisedEntry`) |
| A-10 | confirmed | Editor entry verbs (`delete`, `edit`, `deactivate`, `activate`) reach normalized `/32` key via bare host (`TestListKeyVerbsReachNormalisedEntry`) |
| A-11 | broken (corrected) | `Editor.deleteLeafListValue` via `rewriteWholeLeaf` dropped empty lists on whole-list drafts; fixed with `EmptyLeafList = "[ ]"` draft representation (`TestEmptyListDraft`, `TestSessionDeleteLastCIDR`, `TestDeleteLastMemberKeepsEmptyList`) |
| A-12 | confirmed | `ProjectionPlan.Reads` tracks inferred reads separately from Stage 1 `WantsConfig` and ownership (`TestDeclaredProjectionRequiresRoot`, `TestExternalProjectionTransition`, `test/plugin/external-address-group-start.ci`) |
| A-13 | confirmed | `ReferenceContext.IsKey`, `FirstKey`, and `SiblingCount` set for both map-only and data keys (`TestNoneRefusedAsKey`, `TestEmptyGroupCompositeKeys`, `TestSiblingCountForMixedUnionKeyAndLeafList`) |
| A-14 | confirmed | External compilation follows `import`/`include` closures including `ze-policy-conf` (`TestCompileExternalUsesImportAndIncludeClosure`, `TestExternalModuleLeafNeedsNoRegistration`, `test/plugin/external-address-group-query.ci`) |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| 1. Feature declaration (`features/policy-address-group.md`) | `./le feature report feature policy-address-group` (`experimental`, `partial`); anchors to `ze-policy-conf.yang`, `resolve.go`, `address_group.go`, `projection.go` | Yes |
| 2. Config syntax (`docs/guide/configuration.md`, `docs/architecture/config/yang-config-design.md`) | `configuration.md` `#address-groups` and `yang-config-design.md` `ze:reference`, `ReferenceContext`, `KeepEmptyList`, address group membership, projections verified against source | Yes |
| 3. CLI commands | No CLI command added (`git log --grep="Spec-work: policy-address-group"` adds zero `command.MustRegisterLocal` or `ze:command`) | Yes (No) |
| 4. API/RPC (`docs/architecture/api/process-protocol.md`) | Updated in `44cbe71339` for optional `resolved` JSON on `ConfigSection`/`ConfigDiffSection` | Yes |
| 5. Plugin system (`docs/architecture/plugin/plugin-system.md`) | Updated in `8c5b695227` and Commit A (`ConfigReads` note, `HoldsBoot` anchor, `External reference projection and failure attribution`) | Yes |
| 6. User guides (`docs/guide/route-policy.md`, `docs/guide/firewall.md`) | `route-policy.md` links `configuration.md#address-groups` (anchor verified); `firewall.md` keeps exact host-bits/covered refusal descriptions | Yes |
| 7. Transaction protocol (`docs/architecture/config/transaction-protocol.md`) | Updated in `44cbe71339` for projected changes, operation coverage, and rollback/undo | Yes |
| 8. Plugin development (`docs/plugin-development/schema.md`, `protocol.md`, `handlers.md`, `README.md`) | Commit A adds `## Using Policy Address Groups` in `schema.md`; `44cbe71339` updated `protocol.md`, `handlers.md`, `README.md` | Yes |
| 9. RFC behavior | Configuration foundation only; no wire protocol RFC behavior changed | Yes (No) |
| 10. Test infrastructure (`docs/functional-tests.md`) | Updated in `44cbe71339` for external-yang fixture | Yes |
| 11. Comparison (`docs/guide/migrating-from-vyos.md`) | Owned by `spec-address-group-consumers-1-forwarding.md` once firewall consumer lands (per spec checklist) | Yes (deferred to consumers-1) |
| 12. Internal architecture (`docs/architecture/core-design.md`, `internal/core/README.md`, `docs/architecture/config/yang-config-design.md`, `ai/doors/config-yang.md`, `ai/INDEX.md`) | `core-design.md` 14b updated in Commit A; `internal/core/README.md`, `yang-config-design.md`, `ai/doors/config-yang.md`, `ai/INDEX.md` updated and verified | Yes |
| 13–14. Route metadata / Prometheus counters | None added in any `Spec-work: policy-address-group` commit | Yes (No) |
| 15–17. Registered inventory, source anchors, examples | `./le doc check all`: 6,797 source anchors valid, 16,281 discovery anchors valid, hierarchy complete; `./le doc check links`: 0 broken links on touched files | Yes |
