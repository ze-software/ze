# Spec: policy-address-group

| Field | Value |
|-------|-------|
| Status | design |
| Scope | config |
| Priority | P3 |
| Subsystem | config-cli |
| Release reason | Adds a capability absent from the supported release: one named list of addresses and prefixes, defined once under `policy` and referenced as `@name` from every address match. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-12 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

<!-- DESIGN and WRITE (up to, not including, the judge) revised 2026-12-11 by a
     ze-work agent of session 90d63be0 after the design judge refused the first
     text (B1 to B4, N1 to N8), and revised again the same day after its
     second refusal (digest 68f31b013c6a: the start report of a left-out
     group's referrer, the covered-member predicate declared twice, and the
     non-blocking findings), with Thomas's rulings on an empty group in a
     blocking rule, the keyword `none` and the replacement of
     `firewall domain-group`. On 2026-12-12 a ze-work agent of the same
     session added the high-level draft "Revision owed" at the start of
     ## Task, carrying the sixth to ninth rulings. Next step: rewrite the
     sections below it to that draft (its "Order for the next session"), then
     the main session runs the ze-design-judge agent, then presents the
     design. Status stays `design` until he approved. -->

## Task

### Revision owed: rulings of 2026-12-11 and 2026-12-12 (high-level draft; the sections below do not carry it yet)

Thomas allowed a high-level draft here (voice-transcribed: "if you need to write high level draft it is ok"). The sections below this one still carry the text written before these rulings, and the next session rewrites them to match this draft before the design judge runs. Records: `plan/records/ruling-policy-address-group-everywhere.md`, the sixth to ninth rulings; in `docs/architecture/config/yang-config-design.md`, `## Design decisions`, the rows of 2026-12-11 that begin "A deny, drop or reject rule whose own address list is the literal `[ none ]`" and "The row above that begins "One keyword, `none`" is superseded", and the rows of 2026-12-12 that begin "Every named definition a config references by `@name` lives under `policy`" and "An address group names each source of its members by the form of its entries".

The shape after the rulings (the typed group names and their leaves are the main session's naming, see item 2):

```
policy {
    address-group noc        { cidr [ 198.51.100.0/24 192.0.2.7 ]; }
    address-group partners   { dns [ api.partner.example ]; }
    address-group drop-list  { url https://lists.example.net/drop.txt; }
    address-group quarantine { cidr [ none ]; }
    port-group      web      { port [ 80 443 ]; }
    interface-group uplinks  { interface [ eth0 eth1 ]; }
    mark-group      vpn      { mark [ 0x10 ]; }
    mac-group       printers { mac [ aa:bb:cc:dd:ee:ff ]; }
}
firewall table filter chain input term t1 {
    when { source-address @noc; destination-port @web; }
    then accept
}
```

1. **Every named definition lives under `policy` (eighth ruling; Thomas chose "All types move").** The firewall's `table <t> set <name>` list is removed. Its six set types today (`ipv4`, `ipv6`, `inet-service`, `ifname`, `mark`, `ether`; `setTypeFromString` in the firewall's `config.go`) become typed policy groups: the two address types fold into `address-group`, which may hold both families. A group is referenced by `@name` from any firewall table, service or protocol and is never scoped to one table. One registry in the policy component holds every named definition, and each consumer resolves names through it and keeps none of its own. The policy component already has a namespace of its named entries (`policy.Registry`: `BuildRegistry`, `LookupData`, `NamesOf`), which holds every pure-data list under `policy` (prefix-list, as-path-list, community-match). Extending it to the typed groups, rather than building a second registry, is this draft's reading, to be judged in the rewrite. The firewall builds the kernel set itself, in each table that references a group, and chooses the kernel set flags (interval, timeout, dynamic, constant) from what the group holds. The firewall's model `Set`, which the backend programs, stays the kernel-facing value (CoPP builds its neighbor sets with it today); only the config `list set` goes (this draft's reading).
   Open before design: what per-element `timeout`, `flags-dynamic` and `flags-constant` give today, and whether per-element timeouts survive in a group. Facts read for this draft, from `ze-firewall-conf.yang` `list set`: an element's `timeout` makes the kernel delete the element on expiry and needs `flags-timeout`; the `flags-dynamic` and `flags-constant` descriptions both say the elements come from config and that Ze writes no rule that adds one at runtime; the `type` description says no match keyword reads an `ether` or `mark` set today, so `mark-group` and `mac-group` would have no consumer yet. Decide from the code, and record the result in the `## Facts` of the firewall's design page.
2. **Member sources are named by the form of their entries (ninth ruling).** `cidr [ ... ]` holds prefixes, bare hosts (stored as /32 or /128) or the lone `none`; `dns [ ... ]` holds host names Ze resolves, and replaces `firewall domain-group`'s `domain-names`; `url <url>` is owned by `spec-firewall-remote-group.md`. The group's own value leaf, called `address` in the sections below, becomes `cidr`, and so do its position provider, its emptiness check and the fix "`set policy address-group <name> cidr none`". Every `address [` and `domain-names [` written for a group in this spec and its siblings becomes `cidr [` and `dns [`. The typed groups use the leaves `port`, `interface`, `mark` and `mac`. That naming, and the group names `port-group`, `interface-group`, `mark-group` and `mac-group`, are the main session's, not Thomas's ruling, and he may correct them when the design is presented. The ruling forbids naming a member source `address`, `member`, `domain-names` or `hostname`.
3. **`none` in blocking rules (sixth and seventh rulings).** A deny, drop or reject rule whose list is the literal `[ none ]`, or that names a group holding `none`, is accepted and blocks nobody. Only a group holding nothing at all is refused in a blocking rule (third ruling), and an empty group is refused everywhere in any case (fourth ruling). Consequences for the sections below:
   - Choice C-3 is decided by the sixth ruling (its option (b)) and leaves "Choices for Thomas".
   - In "Nobody, empty and absent", the rows that refuse `[ none ]`, or a group holding `none`, at a blocking position become accepted, and the reference source loses that refusal. The position provider's "blocks traffic" answer then has to justify itself by another use, or go.
   - AC-21 flips to accepted at the deny leaf for `@quarantine` and for `[ none ]`.
   - `[ @quarantine 10.0.0.0/8 ]` at a blocking position: this draft reads the seventh ruling as accepting it too, blocking 10.0.0.0/8 only, because the group says nobody on purpose. That is a reading, not a ruling. The rewrite says so, and Thomas is shown it when the design is presented.
   - The `agrees` verdicts on the "One keyword, `none`" row and on the "Refuse the commit" row are rewritten, and the spec gains rows for the two 2026-12-11 rows and the two 2026-12-12 rows named above.
4. **Choice C-1 is moot.** It decided what `@x` means when it names both a firewall set and a group, and firewall sets no longer exist, so it is dropped. With it go R-3, AC-14's local-name half, the local-name answer of the position provider registry, the "names both" refusal of the reference source, and the Current Behavior line that a firewall `@name` names a set of its own table. Whether a position provider is still needed at all, once local names and the blocking answer are gone, is decided in the rewrite.
5. **Scope split (decide by size, and amend an existing spec before creating one).** Either this spec widens from address groups to typed groups and the one definitions registry, or a child spec takes the non-address group types. `spec-address-group-consumers-1-forwarding.md` owns three things: removing the firewall `set` list; converting every config, `.ci` test and doc in the repository that uses it; and the per-table kernel set build. It also fixes its AC-6 against the third ruling.
6. **Siblings to repoint.** Each owes `agrees` rows for the new rows named above:
   - `spec-service-source-access-lists.md`
   - `spec-firewall-remote-group.md` (`dns` replaces `domain-names`)
   - `spec-address-group-consumers-1-forwarding.md`
   - `spec-address-group-consumers-2-bgp-policy.md`
   - `spec-address-group-consumers-3-services-protocols.md`
   - `spec-firewall-geoip-set.md` (a GeoIP-fed list becomes a member source of a policy group, not a firewall set or a plugin of its own)
   - `spec-firewall-dnssec-membership-validation.md` (it validates the `dns` member source, not `firewall domain-group`)
   - `spec-firewall-dynamic-address-group.md` (found by this draft, not in the brief): it plans a packet-triggered add-to-set action on a firewall named set with `flags-dynamic`. With no named definition left in a firewall table, where a set that packets fill lives, and how a policy group declares it, is that spec's open question.

Order for the next session (claim with `./le spec claim plan/post-release/features/spec-service-source-access-lists.md`; every agent on the development tier):

1. Rewrite this spec's sections to this draft, then the siblings in item 6.
2. Finish this spec's four open items from the last revision:
   - (a) BLOCKING: a position provider registered from Go `init()` cannot serve an out-of-repo plugin's leaf, so every value there would be refused. Check a static answer declared on the leaf in YANG, with a Go provider only where the answer depends on data. Item 4 may remove the need.
   - (b) Drop `member-token`'s "no white space" restriction, since quoted tokens may hold a space.
   - (c) Say the member-source registry is built here, and repoint remote-group's Subsystems bullet.
   - (d) Refresh the stale Checklist rows (a doctor code per problem class, and Documentation rows 2 and 12).
3. Run the independent design judge on this spec and loop to approval, then revise and judge each sibling against it.
4. Present the whole design to Thomas with the open choices:
   - service lists C-1 (a source in both lists: deny wins)
   - service lists C-3 (a commit that locks the operator out: refuse unless confirmed)
   - service lists C-5 (the unverified fact that `lo` answers all of 127.0.0.0/8: run `test/plugin/dns-resolver-acl-refused.ci`)
   - remote-group C-1 (one source per group) and C-2 (HTTPS only)
   - possibly consumers-2 R1 (a mixed-family group under `ge`/`le`)
   - the typed-group naming of item 2
   - the mixed-list reading of item 3

### Rulings of 2026-12-11 as the first text carried them

Five owner rulings of 2026-12-11 (`plan/records/ruling-policy-address-group-everywhere.md`); the first two shaped the first text, the last three this revision:

1. Thomas (voice-transcribed): "Yes, using a policy statement is a good idea, but it means that we should effectively use it in BGP as well the specification make sure that we are going to reference it from all protocols and other section of the code". The main session's reading, which he confirmed: `policy { address-group <name> }` is Ze's single named address list, and every config place where an operator writes addresses or prefixes to match accepts `@name`, firewall terms included.
2. Relayed by the main session (no transcribed words): a BGP prefix-list entry may name a group; each prefix of the group becomes a route-matching entry carrying that entry's `ge` and `le`; prefix-lists stay the route-filter concept.
3. Asked what a deny, drop or reject rule does when it names an empty group, Thomas chose "Refuse the commit" over accepting the rule as matching nothing (`docs/architecture/config/yang-config-design.md`, Design decisions, the row of 2026-12-11 beginning "Refuse the commit").
4. Thomas (voice-transcribed): "we shoud have an special keyword for the list meaning "nobody" explicitely". The reading he confirmed: one keyword, `none`, may stand alone in any address list; an empty list or an empty group never means anything on its own and is refused at commit with the fix to write `none`; a rule that blocks traffic and names a group holding `none` is refused; an absent list still means no restriction (the same page, the row beginning "One keyword, `none`").
5. Asked whether to remove `firewall domain-group`, Thomas chose "Yes, replace it": a DNS-fed list becomes a member source of `policy address-group` (`docs/architecture/firewall/firewall-domain-group.md`, Design decisions). `plan/post-release/features/spec-firewall-remote-group.md` owns that work; this spec owns the member-source registry it registers into.

Goal: the foundation every consumer stands on, so that a consumer gains named groups by using one YANG type and one resolution, and writes no code of its own for `@name`:

| Owned here | What it is |
|------------|------------|
| The group | `policy { address-group <name> { address [ <member> ... ]; } }`. Its `address` leaf-list is of the shared member type, so its members are judged by the reference walk like any other leaf of that type. A group holds at least one member: an `address` value (`none` included) or the node of a registered member source (`spec-firewall-remote-group.md` registers `url` and `domain-names`); a group with neither is refused by the policy component's scoped tree validator, which names the group and the fix to write `none` (ruling 4) |
| The member rule | One core leaf, `internal/core/addressgroup`, declares what one address member is and builds every refusal of one: a prefix answers its network and whether it had host bits; a bare host answers its /32 or /128; a zone and a non-address are refused. It also declares the one covered-member predicate: whether another member of a list already matches every address of a member's network. The host-bits refusal is built by one builder whose inputs are the leaf, the member, its network and that predicate's answer, so every caller produces the same words and the same fix; the firewall's `networkCovered` is deleted and its parser calls the core predicate |
| The `@name` syntax | A member `@name` names a group; groups do not name groups |
| The keyword `none` | One member that means nobody (ruling 4). It is a branch of the member type, so `none` is never read as a group name or an address; the reference source accepts it only as the one value of its list, and refuses it as a list key, because an entry names one address or group |
| Empty lists | An empty list never means anything (ruling 4). The tree today drops a leaf-list left with no member (`syncMultiValueToValueLocked`), so `[ ]` and the deletion of the last member would silently read as an absent list, no restriction. For a leaf-list of a type whose reference source answers an empty-list refusal, the tree keeps a present list with no member, written by the parser for `[ ]` and by the write path's member delete for the last member; the reference walk asks that source for its refusal at such a list, at all four doors and scoped at start like any walk failure. Deleting the whole leaf still makes it absent. Every other leaf-list keeps today's behaviour |
| Two shared types | `zt:address` in `ze-types.yang`: a prefix or a bare address, no reference, the literal every address leaf shares and the identity the write path normalises a bare host by. `policy:address-member` in `ze-policy-conf.yang`, its owner's module: a union, in this order, of an enumeration holding `none`, `zt:address` and `policy:member-token`, a token of one or more characters with no white space, carrying `ze:reference "policy-address-group"`. The token branch takes every other word, so no member is refused by the type at parse: a non-address, a zone, an out-of-range length, a malformed `@name` all reach the reference source, whose refusal rides the walk the start scopes (the A-26 finding of `spec-service-source-access-lists.md`). The firewall's own `typedef ip-prefix` keeps its strict union, the firewall being an essential service whose refusal ends the start (core-design row 2026-11-29) |
| The typedef-carried reference | A `ze:reference` declared on a typedef reaches every leaf whose type derives from it, through a derived typedef and through a union member, for exactly the values that branch accepts |
| The reference source | `policy-address-group`: completion offers `@<group>`, the local names the position provider answers, and `none` while the list holds no other value; the commit walk refuses a literal that breaks the member rule, `none` beside another member, an `@name` inside a group, a group's own name that `@` cannot name (judged once per group, at its first member), an `@name` that names nothing, an `@name` that names both a group and a local name (Choice C-1), `none` or a group holding `none` at a position whose rule blocks traffic (rulings 3 and 4), a sourced group at a leaf that does not declare it reads sourced members (`spec-firewall-remote-group.md`), and an `@name` naming a group this start left out (Start scoping) |
| The position provider registry | In the core leaf: the package that owns a leaf of the shared type registers from its own `init()`, beside the leaf, a provider for the leaf's schema position. Given the root and the leaf's data path it answers the local names visible there (a firewall table's sets), and whether the rule holding the leaf blocks traffic (a deny list always; a firewall term by its action). The policy component registers the provider of the group's own `address` (no local name, never blocking). A value at a position no provider answers for is refused, naming the leaf and that its owner registered no provider (a build defect, never a silent answer), and a pairing test refuses such a build (AC-22). An empty local-name answer is therefore a guard with a truthful basis: it comes only from the owner of the leaf, the one package that declares local names there. `spec-address-group-consumers-1-forwarding.md` registers the firewall and policy-route providers; every consumer spec registers its own |
| The member-source registry | In the core leaf: a member source other than `address` (`spec-firewall-remote-group.md`: `url`, `domain-names`) registers its node name under the group and its stored-dataset key from its owner's `init()`. The emptiness check counts its nodes as members; resolution of a group with such a node reads its stored dataset through the shared reader and answers an error when none is stored, never an empty answer. With no member source linked a group holds only `address`, which is then the truth |
| The leaf's context | The reference walk hands the source, beside the root and the leaf's data path, the leaf's context: the extension a consumer leaf carries to declare it reads sourced groups (`spec-firewall-remote-group.md`), and the definitions this start left out with their causes. The engine names no feature: it passes what the schema and the exclusion hold |
| Deletion and rename | A commit that deletes a group a leaf still names is refused at that leaf, by the same refusal as a mistyped name, which carries both fixes |
| List keys | A list key of the shared type is a value like a leaf's: the walk judges it (a single key kept only as the entry's map key included). Keys are not normalised today: the parser validates a key (`ValidateListKey`) and normalises only child values. Key normalisation is added at the one reader of a typed entry address, `ParseListAddress` (and the parser's own key paths), by the type of the branch that accepts the key, so `when prefix 192.0.2.7` keys its entry `192.0.2.7/32`, and every verb that names an entry by key (`set`, `delete`, `edit`, `deactivate`, `activate`, through the editor and API config sessions) reaches the stored entry by the typed key. A key's host-bits refusal always names the network, because deleting an entry would drop what it holds |
| Start scoping | A refusal the walk raises at start is scoped by the existing service-block exclusion (`config.RegisterServiceBlock`, `excludeInvalidServiceBlocks`): it leaves out the narrowest registered block that holds the failing leaf, reports it, and re-walks. The policy component registers `policy/address-group[*]` as a definition block (a block others name, never a service): a group with a bad member is left out, and reported as left out, with its member's problem and fix. The exclusion hands the left-out definitions to the next pass; a leaf naming a left-out group then fails with the left-out refusal (it names the group, the group's refusal and the group's fix), never with the unknown-name refusal, and the block holding it is reported carrying the group's problem and fix, never "correct this block as `ze config validate` reports", since validate flags only the group. A leaf in no block refuses the start with the first pass's refusal, the group's own; that is what an essential service's configuration does (core-design row 2026-11-29). A pairing test (AC-22) checks every leaf of the shared type sits under a registered block or under a root of a registration that holds the boot |
| Delivery | In the daemon, the config tree; in a plugin, in process or forked, the `policy` section it declares in `ConfigReads`; a test pairs the declaration with the type |
| The group lookup | One seam: the core leaf's group lookup, answering a group's `address` members by name, with two constructors: over a `policy` section as the tree or the Stage 2 delivery holds it (the daemon and every plugin), and over the policy registry's `LookupData("address-group", name)` (the policy chain's compilers, reached through their `InstanceResolver`). Every consumer resolves through one of the two, never by reading the section itself |
| Per-family resolution | A list of members (literals, `none` and `@name`) resolves, over a group lookup, into its IPv4 prefixes and its IPv6 prefixes in written order, and says whether the list is `none` and names every group it expanded that holds `none`; an unknown name is an error; a sourced group resolves from its stored dataset, and is an error when none is stored. The only empty answer is one that `none` produced, and the answer says so |

Not owned here: every consumer. `plan/post-release/features/spec-service-source-access-lists.md` (a service's `allow-from` and `deny-from`, and WireGuard's) depends on this spec, and so do the three consumer specs written from the schema census: `plan/post-release/features/spec-address-group-consumers-1-forwarding.md` (firewall terms and sets, policy routes, containers, WireGuard peers), `plan/post-release/features/spec-address-group-consumers-2-bgp-policy.md` (BGP prefix-list entries under ruling 2, policy conditions, ranges, CoPP, MRT, looking glass), `plan/post-release/features/spec-address-group-consumers-3-services-protocols.md` (detection, DNS, RSVP-TE, IPsec).

### Nobody, empty and absent

Rulings 3 and 4 decide every case; the producer of each refusal is a walk that runs at the editor commit, reload, start and `ze config validate`, so a start leaves out only the block that holds it:

| Case | Outcome | Producer |
|------|---------|----------|
| A list absent | No restriction, as today | none |
| A list `[ none ]`, or naming only groups holding `none`, at a position whose rule admits or narrows (an allow list, a permit term) | Accepted; the rule admits or matches nobody | the resolution says so |
| The same at a position whose rule blocks traffic (a deny list, a drop or reject term or rule) | Refused, naming the leaf, the group when there is one, why (it would block nobody) and the fix (name a group that holds the addresses to block, or delete the rule) | `policy-address-group` `Check`, asking the position provider whether the rule blocks |
| A group naming `none` named beside other members at a blocking position | Refused the same way: the group's part blocks nobody, the disarm ruling 3 refuses | the same |
| `none` beside another member in one list | Refused: `none` stands alone; the fix deletes `none` or the other members | `Check`, reading the sibling values at the path |
| A list present with no member (`[ ]`, or its last member deleted) | Refused: problem "`<leaf>` is an empty list"; why "an empty address list means nothing on its own"; fix "`set <leaf> none`, to admit or match nobody, or `delete <leaf>`, for no restriction" | the walk asks the source's empty-list refusal |
| A group with no `address` value and no member-source node | Refused: problem "`policy address-group <name>` holds no member"; why "an empty group means nothing on its own"; fix "`set policy address-group <name> address none`, to hold nobody, or add its members" | the policy component's scoped tree validator over `policy/address-group[*]`, its failure naming that entry |

A consumer whose resolved "nobody" would be read as "any" by what it programs (a traffic selector, a kernel match with no member) matches nothing or refuses at verify; it never lowers nobody as an empty match. Every consumer spec states, for each leaf, whether its rule admits, narrows or blocks, through the provider it registers. `spec-address-group-consumers-1-forwarding.md` AC-6 (a drop term naming an empty group, accepted) contradicts ruling 3 and owes its amendment in that spec's revision: such a term is refused here, by the source, before any consumer sees it.

### URL-fed and DNS-fed groups

`plan/post-release/features/spec-firewall-remote-group.md` makes a list downloaded from a URL, and under ruling 5 a list fed by DNS names (replacing `firewall domain-group`), member sources of `policy address-group`. It extends two interfaces this spec owns, and both are described here so the two specs agree: resolution in `internal/core/addressgroup` answers a sourced group from its stored dataset, or an error when none is stored (the member-source registry); and the reference source receives the leaf's context, whose reader extension lets the source refuse a sourced group at a leaf that reads only the commit. Its "Existing Mechanisms" row for the `policy-address-group` source and its Data Flow step 15 state the remote-group side; its AC-19 tests it.

## Required Reading

<!-- NEVER tick [ ] to [x] -- these checkboxes are template markers, not progress. -->

### Architecture Docs
- [ ] `ai/doors/system.md` - process boundary, registration over enumeration
  → Constraint: a group reaches a forked plugin only as a delivered config section; a consumer that calls into the policy component's package from a forked process sees nothing
  → Constraint: a central list of the leaves that accept groups is the defect; a leaf gains groups by its type, and table-local names reach the source by registration
- [ ] `ai/doors/config-yang.md` - schema, reference walk, delivery
  → Constraint: "an extension on a typedef does not reach the leaves that use it" (Traps): true of every extension today; this spec makes the typedef chain carry a typedef's extensions and has the reference readers consult it, so the trap stays true only of `ze:validate`
  → Constraint: `ze config validate` never calls a live `OnConfigVerify`, and the in-process verifier does not run at daemon start; the member checks therefore ride on the reference walk, which runs at all four doors, and no policy verifier is added
  → Constraint: `ConfigReads` roots never auto-load a plugin and are delivered at commit and SIGHUP (`joinConfigReads`)
- [ ] `ai/doors/core.md` - core leaf placement
  → Constraint: a core leaf imports neither components nor plugins; "Copy the core-leaf registry shape" (`internal/core/ipsecinventory`): the position providers register into the core leaf from the `init()` of the package owning each leaf; the core-leaf shape answers `ErrNotRegistered` rather than an empty list, so a position with no provider is refused, never answered "no local name"
- [ ] `ai/doors/forwarding.md` - the firewall's parser and its kernel-set limits
  → Constraint: the firewall keeps its own limits (128 members, one family per match, no covered member, no member beside a `@set`) and its order of checks; only the classification of one member and the builders of its refusals move
- [ ] `docs/architecture/config/yang-config-design.md`, section 9 "Value Typing"
  → Decision: "Use the shared typedef. Do not re-express the same constraint a second way." `zt:address` is the literal; `policy:address-member` and the firewall's `ip-prefix` both build on it
- [ ] `docs/architecture/core-design.md`, section 14b, the literal-prefix paragraph
  → Constraint: the parser refuses host bits with the fix that deletes the member and sets its network; a bare host is stored as its /32 or /128 on every write path

**Key insights:**
- `ze:help` already travels from a typedef to a leaf: `emitTypedefChain` (`compiler/emit_type.go`) copies it into `model.Typedef.Help`, and `LeafValueFormat` (`yang/format.go`) reads `TypedefChain[0]`. No other extension does: `model.Typedef` holds Name, Origin, Help and Description only, and `GetReferenceExtension` reads `entry.Extensions` only. A reference on a typedef reaches nothing until both change.
- The reference walk asks a leaf's own source about every value before the type (`checkValue`), while the instance rule picks the union branch that accepts the value in RFC 7950 Section 9.12 order (`checkInstance`). A type-carried reference takes the second shape: it is asked only of the values its branch accepts, so a keyword branch beside it is never judged as a group name.
- The write path chooses host normalisation by the top-level union member names (`leafNormalizesHostToPrefix`, `isPrefixTypeName`, a literal list), and the schema keeps a nested union as one member (`unionMembersFromType`). The one leaf that relies on it today is the firewall's `typedef ip-prefix` (census below).
- The policy registry already stores every non-filter `policy` list as data (`Registry.collect`) and answers it by type and name (`LookupData`), so `address-group` reaches the policy chain's compilers with no new seam (`spec-address-group-consumers-2-bgp-policy.md`).
- A value the type refuses at parse ends the start: `loadConfig` returns the error of `parseTreeWithYANG` before `excludeInvalidServiceBlocks` runs, and the parser keeps refused values only for the editor's hints (`KeepRefusedValues`). Core-design row 2026-11-26 names "a looking-glass address list that does not parse" as a service that must not stop ze, so the member type accepts every token and the source judges it.
- `[ ]` and the deletion of a leaf-list's last member leave no leaf in the tree (`syncMultiValueToValueLocked` deletes the value), so today an empty list is indistinguishable from an absent one.
- At start, `groupScopedFailures` flattens each section failure to `errors.New(ve.Message())`, and the hub reports every excluded block as `notStarted` plus `blockUnservable` ("the <service> is not started", "Correct `<block>` as `ze config validate` reports"): a group left out would read "the address group noc is not started", and its referrer would get the unknown-name refusal and a fix that validate does not confirm.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/firewall/address_list.go` `ParseAddressList`, `parseAddressEntry`, `refuseMixedAddressFamily`, `refuseAddressHostBits`, `networkCovered`, `refuseCoveredAddress` - per member a prefix is masked and flagged when it had host bits, a bare host becomes its /32 or /128, a zone is refused with the host prefix as fix, a non-address is refused; then, in order, mixed family, host bits (whose fix omits the `set` when another member covers the network) and covered members
- [ ] `internal/component/firewall/model.go` `Set.validateCIDRElement` - a set element prefix with host bits is refused by words of its own ("write its canonical network address explicitly", fix `element <net>`), after its parse, family and interval checks
- [ ] `internal/component/firewall/yang/ze-firewall-conf.yang` `typedef ip-prefix` - a union of `zt:ip-prefix`, `zt:ip-address` and the pattern `@[a-zA-Z0-9][a-zA-Z0-9_-]*`, the `@` naming a set of the same table
- [ ] `internal/component/firewall/config.go` `DomainGroupSetNames` - a global named list materialised per table and per family
- [ ] `internal/component/config/yang/coreyang/ze-types.yang` `typedef ip-address`, `ipv4-address`, `ipv6-address`, `ip-prefix`, `prefix-ipv4`, `prefix-ipv6` - the `ipv6-address` patterns accept no `%`, so a zone matches no address typedef
- [ ] `internal/component/config/yang/model/type.go` `Type.TypedefChain`, `Typedef` - a compiled typedef keeps Name, Origin, Help and Description, no extension
- [ ] `internal/component/config/yang/compiler/emit_type.go` `emitResolvedType`, `emitTypedefChain` - every type, union members included, gets its typedef chain; the chain carries `ze:help` and the description
- [ ] `internal/component/config/yang/format.go` `LeafValueFormat` - reads the nearest typedef's help
- [ ] `internal/component/config/yang/reference_source.go` `ReferenceSource`, `ReferenceAnswer`, `RegisterReferenceSource`, `GetReferenceExtension`, `CheckAllReferenceSourcesRegistered`, `ReferenceSourceValues`, `checkSourceInstance`, `absentSourceMessage` - a source is called with the whole root and the leaf's data path and answers `Names` and an optional `Check`; the extension is read from the leaf
- [ ] `internal/component/config/yang/validator_instance.go` `ValidateReferences`, `holdsReference`, `walkLeaf`, `checkValue`, `checkInstance` - every value of a leaf or leaf-list is asked of the leaf's source, then the instance rule of the union branch that accepts it
- [ ] `internal/component/config/yang/reference_instances.go` `ReferenceInstances`, `IsReferenceLeaf` - completion offers the leaf's source names
- [ ] `internal/component/config/yang/registration_held.go` `unheldName` - a leaf naming an unregistered source is refused at load
- [ ] `internal/component/config/yang/validator.go` `validateUnion` - "value does not match any type in union"
- [ ] `internal/component/config/leaf_value.go` `validateUnionValue` - at set and parse a value no member accepts gets `UnionRefusal`, naming the member types
- [ ] `internal/component/config/setparser.go` `NormalizeLeafNodeValue`, `NormalizeLeafListMember`, `normalizeHostIPToPrefix`, `leafNormalizesHostToPrefix`, `isPrefixTypeName` - a leaf whose top-level union members include a name of the literal list and an address type stores a bare host as its host prefix
- [ ] `internal/component/config/yang_schema.go` `unionMembersFromType` - a union member keeps its type name; a nested union stays one member holding its own members
- [ ] `internal/component/config/validate_sections.go` `ValidateCustomSections`, `validateCustomSectionsSchema`, `referenceFailures`, `refuseInvalidCustomSections` - the one walk, reference walk included
- [ ] `internal/component/config/service_blocks.go` `excludeInvalidServiceBlocks` - at start a failure scoped to a registered service block removes that block with a report; any other failure refuses the start
- [ ] `internal/component/config/loader.go` `loadConfig` - start runs `excludeInvalidServiceBlocks`, reload `refuseInvalidCustomSections`; a parse refusal returns before either
- [ ] `internal/component/config/service_blocks.go` `ExcludedBlock`, `excludeInvalidServiceBlocks`, `groupScopedFailures` - each pass removes the scoped blocks and walks the pruned tree again, up to `maxPrunePasses`; a failure in no block returns the first pass's strict error; a section failure's cause is flattened to its message
- [ ] `internal/component/config/tree_validators.go` `RegisterScopedTreeValidator`, `validateOriginalTreeAll` - a scoped tree validator refuses at every strict door and, at start, its failure removes its one fixed `blockPath`
- [ ] `internal/component/config/tree.go` `appendMembersLocked`, `syncMultiValueToValueLocked` - a leaf-list left with no member is deleted from the tree
- [ ] `internal/component/config/parser_list.go` `parseList`, `storeBracketLeafList` - a key is validated (`ValidateListKey`) and never normalised; each bracket member is judged by the member type (`validateMembers`) and a refusal ends the parse
- [ ] `internal/component/config/parser_record.go` `KeepRefusedValues`, `refusesValue` - refused values are kept only for the editor's hints
- [ ] `internal/component/config/list_key.go` `ParseListAddress` - the one reader of a typed entry address
- [ ] `internal/component/cli/editor_commands.go` - the editor validates an entry key, then reads it with `config.ParseListAddress`
- [ ] `internal/component/cli/completer.go` `referenceCompletions` - a reference leaf completes from `ReferenceInstances` alone, so the other branches' values (a keyword such as `any`) are offered only if that answer carries them
- [ ] `internal/component/config/yang/validator_mandatory.go` `requireMandatoryChildren` - `min-elements` refuses an absent leaf-list too, with the generic "too few entries" words
- [ ] `internal/component/config/yang/compiler/external.go` `compileExternalAttempt` - an external module is emitted by `emitRaw`, the same `emitSchemaDeclarations` path as a compiled-in one
- [ ] `cmd/ze/hub/service_not_started.go` `notStarted`, `blockUnservable`, `reportServiceNotStarted` - every excluded block is reported as a service not started, with the fix "Correct `<block>` as `ze config validate <file>` reports, then restart ze."
- [ ] `cmd/ze/hub/main.go` - the start reports each `ExcludedBlock` through `notStarted` and `blockUnservable`
- [ ] `internal/component/cli/validator.go` `ConfigValidator.sectionErrors` - the editor's commit runs `ValidateCustomSections`
- [ ] `internal/component/config/cli/cmd_validate.go` - `ze config validate` runs `ValidateCustomSections`
- [ ] `internal/component/policy/yang/ze-policy-conf.yang` - the always-on `policy` root, extended by augments; imports `ze-types`
- [ ] `internal/component/policy/reference_source.go`, `internal/component/policy/register_reference.go` - the `policy-filter` source, registered from `init()`
- [ ] `internal/component/policy/registry.go` `Registry.collect`, `LookupData` - every non-filter `policy` list stored as data by type and name
- [ ] `internal/component/bgp/plugins/filter_prefix/yang/ze-filter-prefix.yang` - `list prefix-list` under `policy`, `list entry` keyed by `name`, `leaf prefix`, `ge`, `le`
- [ ] `internal/component/plugin/server/startup.go` `joinConfigReads` - a read root is added to the roots delivered at commit and SIGHUP
- [ ] `internal/component/plugin/registry/registry.go` `Registration.ConfigReads`
- [ ] `internal/le/yang/glue/compiled.go` - the compiled-YANG manifest digests the compiler inputs (`compilerInputDigests`) beside the sources, so a compiler change regenerates the cache

**Behavior to preserve:**
- Every firewall address refusal keeps its words, its fix and its order of checks (`test/parse/firewall-prefix-host-bits-rejected.ci`, `firewall-address-list-rejected.ci`, `address_list_test.go`, `config_prefix_test.go` stay as written)
- A bare host written in a firewall address leaf is stored as its /32 or /128
- A firewall `@name` in a term names a set of the same table, as today, until `spec-address-group-consumers-1-forwarding.md` moves terms to the shared type under Choice C-1
- The firewall set element refusals (`validateCIDRElement`) are unchanged here; `spec-address-group-consumers-1-forwarding.md` makes them take the core classification, keeping their words
- `policy prefix-list` is unchanged here
- A leaf's own `ze:reference` answers for every value of that leaf, as for the thirteen sources registered today; `ze:help` keeps travelling by the typedef chain

**Behavior to change:**
- `policy address-group` exists; a member that breaks the rule is refused at commit, reload and in `ze config validate`, and at start the group is left out with its report
- A `ze:reference` declared on a typedef reaches every leaf whose type derives from it, for the values its branch accepts
- The write path normalises a bare host by the type of the branch that accepts it, never by a list of type names, list keys included
- `none` means nobody; an empty list or group is refused; a blocking rule that would block nobody is refused
- At start, a left-out group is reported as left out, and a block naming it carries the group's problem and fix

## Existing Mechanisms (MANDATORY)

Searched in the doors, `docs/architecture/` and `plan/learned/DESIGN-HISTORY.md` (named list, reference, typedef extension, host bits, domain group, union, service block).

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| `policy` root | `internal/component/policy/yang/ze-policy-conf.yang`; `ConfigReads: policy` on twelve registrations | Always-on root of named policy data, augmented by its features, delivered to plugins that read it | Extends: `list address-group` and the `address-member` typedef are added to the policy module itself, since the policy component owns the group and its source |
| `ze:reference` sources | `internal/component/config/yang/reference_source.go` `RegisterReferenceSource`, `GetReferenceExtension`; `validator_instance.go` `checkValue` | One source drives completion and the commit refusal of a leaf that carries the extension | Extends twice: one source, `policy-address-group`; and a value's reference read from the leaf, else from the typedef chain of the union branch that accepts the value |
| Typedef chain | `compiler/emit_type.go` `emitTypedefChain`; `model.Typedef`; `format.go` `LeafValueFormat` | Carries each typedef's name, origin, `ze:help` and description to every type that derives from it | Extends: the chain also carries each typedef's own extensions, the way it carries `ze:help` |
| Union branch selection | `validator_instance.go` `checkInstance`; `leaf_value.go` `validateUnionValue` | Picks the first member that accepts a value, RFC 7950 Section 9.12, for the instance rule and the type check | Extends: the same order picks the branch whose reference is asked and whose type decides host normalisation |
| The one validation walk | `validate_sections.go` `ValidateCustomSections`; callers `loader.go`, `cli/validator.go` `sectionErrors`, `config/cli/cmd_validate.go` | Schema, mandatory and reference walks at start, reload, the editor commit and `ze config validate` | Applies unchanged: the member checks ride on the reference walk, so one verdict reaches all four doors |
| Start exclusion of service blocks | `service_blocks.go` `excludeInvalidServiceBlocks`, `groupScopedFailures`, `ExcludedBlock` | A failure scoped to a registered service block removes that block with a report; others refuse the start with the first pass's error; a cause is flattened to its message | Extends: a block registers as a service block (today's) or a definition block (a block others name); the exclusion hands the left-out definitions, with their causes kept as operator errors, to the next pass; an `ExcludedBlock` records the definition that caused it. The policy component registers `policy/address-group[*]` as a definition block; each consumer registers the block that scopes its leaves |
| Scoped tree validators | `tree_validators.go` `RegisterScopedTreeValidator` | Refuses at every strict door; at start its failure removes its one fixed block | Extends: a validator registered on a wildcard block answers the concrete entries it refuses, so the start leaves out only those (the empty-group check over `policy/address-group[*]`) |
| Leaf-list storage | `tree.go` `syncMultiValueToValueLocked` | A leaf-list with no member is deleted | Extends: a leaf-list whose type's reference source answers an empty-list refusal is kept present with no member when `[ ]` is parsed or its last member deleted; every other leaf-list unchanged |
| `min-elements` on a leaf-list | `validator_mandatory.go` `requireMandatoryChildren`, `validator.go` `checkCardinality` | Refuses an absent or short leaf-list with "too few entries" | Does not apply: it would refuse an absent consumer list (absent means no restriction) and a group fed only by a member source, and its words carry no fix |
| Start report of an excluded block | `cmd/ze/hub/service_not_started.go` `notStarted`, `blockUnservable`; `main.go` | Reports every excluded block as a service not started, fix "Correct `<block>` as `ze config validate` reports" | Extends: a definition block is reported as left out with its own problem and fix; a block left out because it names a left-out definition carries that definition's problem and fix |
| Typed entry addresses | `config/list_key.go` `ParseListAddress`; `parser_list.go` key paths; `cli/editor_commands.go` | Validates an entry key, stores it as typed | Extends: the key is normalised by the branch that accepts it, at the one reader every verb reaches |
| Member sources and stored datasets | `plan/post-release/features/spec-firewall-remote-group.md` (its owner plugin, shared reader and reader extension) | Not built | Its interfaces are declared here (member-source registry, resolution of a sourced group, the leaf's context); its spec builds them |
| Write-path host normalisation | `config/setparser.go` `NormalizeLeafNodeValue`, `NormalizeLeafListMember`, `leafNormalizesHostToPrefix`, `isPrefixTypeName` | Stores a bare host as its host prefix when the top-level union names a prefix type and an address type | Replaces the decision: the branch that accepts the value derives from `zt:address`; the name list and the shape test are deleted, and the firewall typedef, their one user, moves to `zt:address` in the same phase |
| Firewall address parser | `internal/component/firewall/address_list.go` `ParseAddressList` | One member's rule plus the kernel-set limits | Replaces the member half: the classification, the refusal builders and the covered-member predicate come from the core leaf, and `networkCovered` is deleted; the kernel-set limits and their order stay the firewall's |
| Firewall set elements | `firewall/model.go` `Set.validateCIDRElement` | Refuses a set element prefix with host bits, in a set element's words | Does not apply here: `spec-address-group-consumers-1-forwarding.md` makes it take the core classification, keeping its words |
| Firewall table sets and `@set` | `ze-firewall-conf.yang` `list set`, `typedef ip-prefix` | Table-local, per-family kernel sets named `@name` in a term | Extends: their names reach the reference source through the position provider registry (the firewall's provider registered by the consumer spec), and `@x` naming a set and a group is Choice C-1 |
| Core-leaf registry shape | `internal/core/ipsecinventory` | Registered from `init()`, read by value, no component import | Precedent for the position provider and member-source registries in `internal/core/addressgroup` |
| Firewall domain groups | `ze-firewall-domain-group.yang`; `firewall/config.go` `DomainGroupSetNames` | A global list materialised per table and per family | Replaced under ruling 5 by `spec-firewall-remote-group.md`: a DNS-fed list becomes a member source registered in this spec's member-source registry; this spec removes nothing of it |
| Policy registry data | `internal/component/policy/registry.go` `collect`, `LookupData` | Stores every non-filter `policy` list as data, answered by type and name | Applies unchanged: `address-group` is a non-filter list, so `LookupData("address-group", name)` is one group lookup the resolution takes |
| `Validator.ReferenceSourceValues` | `reference_source.go` | Lists the values a source's leaves hold, for an owner asking how the config names its names (authz) | Does not apply: a deleted group is refused at the leaf that names it by the walk; no list of users is needed for that refusal |
| `policy prefix-list` | `ze-filter-prefix.yang` | Route match with `ge` and `le`, `ze_bgp` only | Does not apply: a route filter, kept as the route-filter concept by ruling 2; its entries naming a group is `spec-address-group-consumers-2-bgp-policy.md`'s |
| Config delivery of read roots | `plugin/server/startup.go` `joinConfigReads`; `registry.Registration.ConfigReads` | Adds a read root to the roots a plugin is delivered | Applies, with a test pairing it to the type: every registration whose module holds an `address-member` leaf declares `policy` |
| Compiled-YANG cache manifest | `internal/le/yang/glue/compiled.go` `compilerInputDigests` | Regenerates the cache when a source or a compiler input changes | Applies unchanged: the compiler change regenerates every module |
| Core-leaf libraries | `internal/core/authlimit`, `internal/core/ipsecinventory` | Shared, always-on, no component import | Placement precedent for `internal/core/addressgroup` |

## Design documents

The pages are DERIVED: `./le spec design documents spec plan/post-release/features/spec-policy-address-group.md` (run 2026-12-11, after the Subsystems revision).

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "is Ze's one named list of addresses and prefixes" | agrees | This spec is that list: one definition under `policy`, one shared type (`policy:address-member`) that carries the reference on the typedef itself, one source; no consumer resolves `@name` with code of its own, and no leaf carries a second declaration of the reference. URL-fed and DNS-fed members are member sources of the same group, not lists of their own kind |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | Empty groups are refused outright (ruling 4), so the rule applies to a group holding `none`: the `policy-address-group` source refuses `none`, or a group holding it, at every position whose position provider says the rule blocks traffic, with the fix; the refusal rides the walk, so it is the same at commit, reload and validate and is scoped at start (AC-21) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | `none` is a branch of the member type; the source accepts it only alone and refuses it as a list key (a keyed entry names one address or group, so a list of entries holds nobody by holding no entry); an empty list present in the tree and a group with no member are refused with the fix to write `none` (AC-19, AC-20); an absent list keeps its meaning. A literal `none` in a blocking rule's own list is refused like a group holding it, because it would block nobody: the agent's reading of the ruling's reason, not his words |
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
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "A BGP prefix-list entry may name an address group" | agrees | The per-family resolution owned here yields the prefixes an entry expands to, through the policy registry's `LookupData`; the entry's bounds, and the expansion, are `spec-address-group-consumers-2-bgp-policy.md`'s. The group keeps no length bounds, so it stays a list of addresses and prefixes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "This was chosen over comma text such as the port leaves use" | agrees | A group's `address` is a leaf-list, edited one member at a time |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "may name them with no definition" | agrees | Like the authorization profiles, the group names reach the config engine only through a registered reference source, and the table-local names through a registry the source reads, never as names the engine holds |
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
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "Ze always starts. The configuration of one service never makes" | agrees | No member is refused at parse: the member type takes every token and the source judges it, so a member that is not an address ("a looking-glass address list that does not parse") fails in the walk the start scopes. A group with a bad member or no member is left out (`policy/address-group[*]` is a definition block) and reported as left out, with its member's problem and fix, in the log under `doctor-service-not-started` and by `ze doctor`. A leaf naming it fails on the next pass with the left-out refusal, so the block holding it (`service/geodns`, `environment/ssh`, a consumer's peer or entry) is left out with a report that names the group and carries the group's fix, not a fix that `ze config validate` would not confirm, and ze starts with everything else. A commit and a reload refuse both, whole |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "is superseded for the start: ze starts, that feature stays off" | agrees | Different subject (data-plane mismatch at start) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "The essential services, which are the interfaces, the firewall, the FIB" | agrees | The firewall's parser keeps every refusal and limit it has, its own strict `typedef ip-prefix` included; nothing here prunes or drops firewall configuration. The firewall registers no service block, so a firewall term naming a group that was left out at start (once the consumer spec lands) is a failure in no block, and the start is refused with the first pass's refusal, the group member's own problem and fix |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "ze keeps only the management plane running" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "reaches the peers without the reactor lock" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "An incomplete BGP peer definition, an undecodable peer family" | agrees | A BGP leaf that names a group must fail per peer, not as an engine boot failure: the consumer registers the peer or peer group as the block that scopes it (`spec-address-group-consumers-2-bgp-policy.md`), so a bad reference leaves that peer out with its report and BGP runs |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "An accepted configuration commit retries every BGP neighbour" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "Table-0 MPLS ingress pushes flow through" | agrees | Different subject |
| `docs/architecture/core-design.md` | 14b. Firewall and Traffic Control | `internal/component/firewall` | "The firewall configuration parser refuses a literal `source-address` or" | agrees | The rule stays as stated, words and order; its classification and its refusal builders move to the core leaf and the paragraph names them there |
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
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "A pipe operation works on the answer of the command before it" | agrees | Different subject |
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
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "A retired spelling whose word stands for the value of one of the command's" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "A command may not register a view" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "A configured object whose name is the word of a child command" | agrees | Different subject; a group name is reached by `@name` in configuration, by no command |
| `docs/architecture/firewall/firewall-domain-group.md` | Design decisions | `internal/component/firewall` | "Replace `firewall domain-group` with an address group" | agrees | This spec declares the member-source registry and the resolution of a sourced group that the DNS-fed source registers into; it adds no DNS-fed list of its own, and `spec-firewall-remote-group.md` removes `firewall domain-group` and converts its users |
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
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/config/yang` | "starts each declared external program in query mode, never its run loop" | agrees | Offline validation of a group and of every reference to it runs in the reference walk of `ValidateCustomSections`; no program is run for it. Whether an external program's own `address-member` leaves are judged offline depends on its declaration being joined into the module set the validator is built over (A-1, A-8) |
| `docs/architecture/cli/command-completion.md` | Design decisions | `internal/component/config/yang` | "completes its value from that declaration" | agrees | Different subject (pipe keys); `@name` completion comes from the reference source and the provider registry, never from a list in the completer |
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
- Config: `policy address-group <name> address <member>` in a file, the editor or an API config session; a consumer leaf whose type derives from `policy:address-member`, holding a literal or `@<name>`

### Transformation Path
1. Schema build. The compiler emits, into each entry of a type's typedef chain, that typedef's own extensions, as it emits its `ze:help`; union members carry their own chains already. A value's reference is then: the leaf's own `ze:reference`, which answers for every value as today; else the nearest `ze:reference` on the typedef chain of the outermost type, on the path from the leaf's type down the union branches that accept the value in RFC 7950 Section 9.12 order, that carries one. A leaf whose own reference differs from one its type carries at any depth is refused at schema build, naming the leaf and both sources. The readers move to this rule in one change. Those that judge a value take the per-value rule: the walk's `checkValue` (and `checkMapKey`, which calls it for a key), completion's `ReferenceInstances` (which offers the names of every source the leaf's branches carry, beside the other branches' values: the editor completes a reference leaf through `referenceCompletions` from that answer alone, so a keyword such as `any` reaches Tab only if `ReferenceInstances` carries it, which AC-12 tests) and `ReferenceSourceValues`. Those that judge a leaf with no value ask for every reference the leaf or any branch of its type carries: `holdsReference`, `IsReferenceLeaf`, `CheckAllReferenceSourcesRegistered` and `unheldName`.
2. Write path. A value is stored with a bare host as its host prefix when the union branch that accepts it, chosen in the same order at any nesting depth, derives from `zt:address` (read from the compiled typedef chain, which the schema builder records on each union member); the host prefix is the core classification's. `@name`, `none` and the values of other branches (a keyword such as `any`, a token the source will refuse) are stored as typed. `isPrefixTypeName` and the shape test are deleted; the firewall's `typedef ip-prefix` takes `zt:address` for its literal branches in the same phase, so it accepts and stores exactly what it did. A list key goes through the same normalisation at `ParseListAddress` and the parser's key paths (A-9), so the entry is stored under its host prefix and `delete`, `edit`, `deactivate` and `activate` given `192.0.2.7` reach the entry `192.0.2.7/32`. For a leaf-list of a type whose source answers an empty-list refusal, `[ ]` and the deletion of its last member leave the leaf present with no member; deleting the leaf makes it absent.
3. Validation, one walk at four doors. `ValidateCustomSections` runs the reference walk at the editor commit (`cli/validator.go` `sectionErrors`), at reload (`LoadConfig`, `refuseInvalidCustomSections`), at start (`LoadConfigForStart`, `excludeInvalidServiceBlocks` over `validateCustomSectionsSchema`) and in `ze config validate` (`cmd_validate.go`). For each value of an `address-member` leaf the walk calls the `policy-address-group` source with the root and the leaf's data path:
   - The source first asks the position provider registered for the leaf's schema position; a position with none is refused (AC-22). The walk hands the leaf's context: its reader extension and the definitions this start left out.
   - A literal is classified by the core leaf, whatever branch accepted it: a non-address, a zone and an out-of-range length get the core refusal, the words `ParseAddressList` gives today, naming the leaf. Host bits are refused by the core builder, whose "covered" input is the core covered-member predicate over the other values of the same leaf-list at that path, the same predicate the firewall's parser calls; for a list key the input is always false, so the fix renames the entry to its network.
   - `none` is accepted only as the one value at its path, refused as a list key, and refused where the provider says the rule blocks traffic.
   - A present list with no value: the walk asks the source's empty-list refusal (Task, "Nobody, empty and absent").
   - Under a group, the first member's check also judges the group's own name against the `@` name pattern, so a group `-x` is refused once, inside its own entry.
   - Under `policy address-group`, an `@name` is refused: groups do not name groups. The source offers no `@name` there, so completion never offers what its `Check` refuses (the `ReferenceAnswer` contract).
   - Elsewhere, `@x` is accepted when `x` names a group of the root's `policy` section or a local name the provider answers for that path; when it names both, it is refused naming both (Choice C-1, option (a)), and such a name is not offered on Tab; when `x` is a group this start left out, the left-out refusal names the leaf, `@x`, the group's own refusal and the group's fix; when it names neither, one refusal names the leaf and `x`, says no group of that name is defined, and gives both fixes: define the group, or delete the reference. A deleted group and a mistyped name reach the same refusal, because the walk sees only the candidate. A group holding `none`, named where the provider says the rule blocks traffic, is refused with ruling 3's fix; a sourced group at a leaf without the reader extension is refused as `spec-firewall-remote-group.md` states.
   - Every group must hold a member: the policy component's scoped tree validator over `policy/address-group[*]` refuses a group with no `address` value and no member-source node, its failure naming that entry.
   At start, `excludeInvalidServiceBlocks` scopes each failure to the narrowest registered block that holds its path (`matchServiceBlock`), removes it and walks again, up to its pass limit, handing each pass the definitions already left out with their causes. The policy component registers `policy/address-group[*]` as a definition block, so a group with a bad member, or none, is left out and reported as left out; a leaf that named it fails on the next pass with the left-out refusal, and its block is left out with a record naming the definition, whose report carries the group's problem and fix. A failure in no registered block refuses the start with the first pass's error: the essential services register none (core-design row 2026-11-29), and a consumer whose leaf must not hold the boot registers its block (a service, `bgp` peer or peer group, a plugin's owning entry) from its own `init()`.
4. Delivery. The daemon's consumers read the tree; a plugin that declares `ConfigReads: policy` is delivered the `policy` section at Stage 2 and at every commit or SIGHUP that changes it, in process and forked alike. A test pairs the declaration with the type (AC-15).
5. Resolution, in the consumer's own process. The core leaf takes a list of members and a group lookup and answers the IPv4 prefixes, the IPv6 prefixes in written order, a group expanded in place, whether the list is `none`, and the names of the groups it expanded that hold `none`; an unknown name is an error, never an empty answer; a sourced group is read from its stored dataset through the shared reader, and is an error when none is stored. The group lookup is the one seam: its constructor over a `policy` section serves the daemon's tree and a plugin's Stage 2 delivery alike, and its constructor over the policy registry's `LookupData("address-group", name)` serves the policy chain's compilers through their `InstanceResolver`. A consumer whose leaf also accepts local names separates them by its own provider's names before resolving.
6. Start report. The hub reports each `ExcludedBlock`. A definition block is reported as left out: effect "the address group <name> is left out; ze and its other services keep running", problem and why the group's own refusal, fix the group's fix followed by ", then restart ze". A block whose record names the definition that caused it keeps today's effect for its service ("the <service> is not started; ze and its other services keep running"), and its problem names the block, the `@name` and that this start left the group out, its why is the group's refusal, and its fix the group's fix followed by ", then restart ze". Every other block keeps today's words. All are logged under `doctor-service-not-started` and found by `ze doctor` under the same code.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config start exclusion ↔ hub report | `ExcludedBlock` names the definition that caused it; the hub builds the words | Yes (`main.go`, `service_not_started.go` read) |
| Reference source ↔ member sources | the member-source registry of the core leaf, filled by `spec-firewall-remote-group.md`'s owner | Interface declared here; built there |
| Config engine ↔ policy component | one registered reference source; the engine names no group | Yes (`RegisterReferenceSource` read) |
| Reference source ↔ leaf owners | the position provider registry of the core leaf, filled from the `init()` of the package owning each leaf | Shape read (`ai/doors/core.md`, `ipsecinventory`); registry is new |
| Engine ↔ forked consumer | the `policy` section over the plugin protocol (`ConfigReads`) | Yes (`joinConfigReads` read) |
| Every tier ↔ the member rule | a core leaf import | Placement only (`ai/doors/core.md`) |

### Changed-Wire Census

**Search evidence:** `git grep -I "address-group"` over `internal`, `cmd`, `pkg`, `test`, `docs/architecture`, `docs/guide` (2026-12-11): no code node exists. `git grep -l "has host bits set"` over `internal` and `test` (2026-12-11), positive control `internal/component/firewall/address_list.go`: also `internal/component/bgp/policychain/external_intents.go`, `internal/plugins/container/network/verify.go`, `internal/component/firewall/model.go`, `internal/plugins/firewall/nft/lower_linux.go`, `internal/le/interoplab/rsvpte/zenode.go`; each moves to the core classification in the consumer spec whose census lists it. `git grep TypedefChain` over `internal` and `cmd` (2026-12-11): writer `compiler/emit_type.go`, reader `yang/format.go` only. `git grep "GetReferenceExtension("` (2026-12-11): readers in `reference_instances.go`, `reference_source.go`, `registration_held.go`, `validator_instance.go`. `git grep -A4 "type union"` over `*.yang` for an address member (2026-12-11): the only union of a prefix type and an address type is the firewall's `typedef ip-prefix`. No RPC and no plugin message changes.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Config node `policy address-group` | writer | the operator's configuration; the new `test/parse/address-group-*.ci` files | this design | New |
| Config node `policy address-group` | reader | `internal/component/policy` (reference source, `Registry.collect` and `LookupData`); the core leaf's resolution in each consumer | `registry.go` read | New |
| Compiled typedef chain entry | writer | `compiler/emit_type.go` `emitTypedefChain`, through the generated compiled declarations | read | Extended by the typedef's extensions; the cache manifest regenerates it |
| Compiled typedef chain entry | reader | `format.go` `LeafValueFormat`; the reference readers of step 1; the schema builder's union member record | grep hits | `LeafValueFormat` preserved; the others new readers |
| Refusal text of one address member (host bits, zone, not an address) | writer | the core leaf's builders, called by `internal/component/firewall/address_list.go` `parseAddressEntry`, `refuseAddressHostBits` and by the `policy-address-group` source | read | Preserve the words, the fix and the order |
| Refusal text of one address member (host bits, zone, not an address) | reader | `internal/component/firewall/address_list_test.go` `TestParseAddressListRefusals`; `config_prefix_test.go` `TestParseAddressMatchRejectsHostBits`; `test/parse/firewall-prefix-host-bits-rejected.ci`, `test/parse/firewall-address-list-rejected.ci`; the operator | grep hits | Preserve: these stay as written and green |
| Stored form of a bare host member | writer | `internal/component/config/setparser.go` `NormalizeLeafNodeValue`, `NormalizeLeafListMember` | read | Preserve for the firewall typedef; the decision moves to the branch's type |
| Stored form of a bare host member | reader | the firewall parser; the editor's member verbs (`cli/editor_commands.go`) | grep hits | Preserve |
| Union type refusal of a firewall address value no branch accepts | writer | `internal/component/config/leaf_value.go` `validateUnionValue` (`UnionRefusal`), naming the member types of the firewall's `typedef ip-prefix` | read | Changed: it names `address` where it named `ip-prefix` and `ip-address`; the address refusals of `ParseAddressList` are untouched |
| Union type refusal of a firewall address value no branch accepts | reader | the operator; `git grep` of `test/`, the firewall `_test.go` files and `docs/` for `ip-prefix\|ip-address` in a refusal (2026-12-11) found no assertion | grep, no hit | No test or page to convert |
| Position answer (local names, whether the rule blocks traffic) | writer | a provider registered in the core leaf by the package owning the leaf (here the policy component for the group's `address`; the firewall and policy route in `spec-address-group-consumers-1-forwarding.md`) | this design | New |
| Position answer (local names, whether the rule blocks traffic) | reader | the `policy-address-group` source; the pairing test of AC-22 | this design | New |
| Stored member `none` | writer | the write path (`setparser.go`, `parser_list.go`), stored as typed | this design | New |
| Stored member `none` | reader | the `policy-address-group` source; the core leaf's resolution; each consumer through the resolution answer | this design | New |
| Leaf-list present with no member | writer | `parser_list.go` `storeBracketLeafList` for `[ ]`; the write path's member delete of the last member; `tree.go` keeping it | `tree.go`, `parser_list.go` read | New, only for a leaf-list whose type's source answers an empty-list refusal |
| Leaf-list present with no member | reader | the reference walk (`validator_instance.go`), the serializer that writes it back as `[ ]`, `Tree.ToMap` and `Tree.ToPluginMap` | grep hits | New; such a config never commits, so no consumer receives it |
| Start report of an excluded block (effect, problem, why, fix) | writer | `cmd/ze/hub/service_not_started.go` `notStarted`, `blockUnservable`, called from `main.go` for each `ExcludedBlock` | read | Changed for a definition block and for a block a left-out definition caused; unchanged for every other block |
| Start report of an excluded block (effect, problem, why, fix) | reader | the operator's terminal and log; `ze doctor` (`checkServicesNotStarted`); `cmd/ze/hub/service_not_started_test.go`, `service_bng_unserved_test.go`; `test/ui/start-serves-around-undefined-certificate.ci`, `start-serves-around-unservable-listeners.ci`, `start-serves-around-unreadable-listen.ci`; `test/plugin/mgmt-guard-mcp-bind-remote-none-refused.ci` | `git grep` of `test/`, `cmd`, `internal` for "cannot be served as written" and "is not started; ze and its other services" (2026-12-11) | Preserve: none of these names an address group, so each keeps its words |
| Exclusion record of a left-out block | writer | `service_blocks.go` `excludeInvalidServiceBlocks` (`ExcludedBlock`, now naming the definition that caused it, its cause kept as an operator error) | read | Extended |
| Exclusion record of a left-out block | reader | `cmd/ze/hub/main.go` (the report and `excludedBlocks`), `startArchiveGeneration` | read; grep | Extended field read by the report; the others read `Path` as before |
| Stage 2 delivery of the `policy` section | writer | `internal/component/plugin/server/startup.go` `joinConfigReads` and the delivery that walks `WantsConfigRoots` | read | Preserve: format unchanged |
| Stage 2 delivery of the `policy` section | reader | each consumer that declares `ConfigReads: policy` (none in this spec; the first is `spec-service-source-access-lists.md`) | `registry.Registration.ConfigReads` | Preserve |

### Integration Points
- `yang.RegisterReferenceSource` - the `policy-address-group` source, from the policy component's `init()`
- `ze-types.yang` - `typedef address`; `ze-policy-conf.yang` - `typedef address-member` carrying `ze:reference "policy-address-group"`, and `list address-group`
- The typedef chain - carries a typedef's extensions; the reference readers consult it per value
- The core leaf's position provider registry - read by the source, filled by each leaf's owner; its member-source registry - read by the emptiness check and the resolution, filled by `spec-firewall-remote-group.md`
- `config.RegisterServiceBlock` beside a definition-block registration; `ExcludedBlock` naming the definition that caused it; the hub's report
- `registry.Registration.ConfigReads` - how a consumer plugin receives the groups

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers | Yes | A group reaches a consumer only as configuration |
| No unintended coupling | Yes | Consumers import one core leaf; the engine imports nothing of the policy component; the core types module names no component's source |
| No duplicated functionality | Yes | The classification and each refusal are built once; the firewall parser, the source and the write path call them |
| Zero-copy preserved where applicable | Yes | Resolution builds two prefix slices once per commit; no per-packet work is defined here |
| Registration over hardcoding, outbound | Yes | Group names reach the engine through a registered source, local names through a registry |
| Registration over hardcoding, inbound | Yes | No list of consumer leaves and no list of type names: a leaf gains groups by its type, and normalisation follows the branch's type |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | An external plugin's module joined at start is compiled through the same `emitTypedefChain`, so its `address-member` leaves carry the reference | `CompileExternal` -> `compileExternalAttempt` -> `emitRaw` -> `emitSchemaDeclarations` (`compiler/external.go`, `emit.go` read 2026-12-11), and `emitType` in `emit_type.go` is the only non-recursive caller of `emitResolvedType`, so an external module's types take the same chain as a compiled-in one | - | read; an external-module fixture in `TestTypedefReferenceReachesLeaf` keeps it | validated |
| A-2 | The reference walk runs at the editor commit, reload, start and `ze config validate` | `ValidateCustomSections` callers read: `cli/validator.go` `sectionErrors`, `config/cli/cmd_validate.go`, `loader.go` via `refuseInvalidCustomSections` and `excludeInvalidServiceBlocks` | - | read | validated |
| A-3 | No registered service block holds `policy` today, so `policy/address-group[*]` is the only block over a group, and the exclusion's re-walk fails a referrer of a left-out group on the next pass | `git grep RegisterServiceBlock` (2026-12-11): `service/*`, `environment/*`, `bgp/rpki/cache-server`, `bus/hub`, `isis/key-chains`, `system/*`, `vpn/ipsec`; `excludeInvalidServiceBlocks` re-walks up to `maxPrunePasses` | A parent block over `policy` would leave out more than the group | the grep; `service_blocks.go` read | validated |
| A-4 | The source sees the whole root and the leaf's data path, so it reads the groups and the leaf's sibling values | `ReferenceSource` signature (`root`, `at`) read | - | read | validated |
| A-5 | A leaf-list keeps one copy of each member, so a group never holds an exact duplicate | `core-design.md` 14b ("A set leaf-list keeps one copy of each member") | Resolution drops exact duplicates itself | a parse test | observed on the page |
| A-6 | No member of the shared type is refused at parse: the token branch accepts every word the tokenizer yields, so a zone or a non-address reaches the source | `parser_list.go` `storeBracketLeafList` judges each member by the member type (`validateMembers`) and a refusal ends `loadConfig` before the scoped walk (read 2026-12-11); a token pattern of one or more non-space characters accepts every word token | A word the token branch refuses would end the start; the pattern is then widened to the tokenizer's word set | AC-13, AC-24 at start | read |
| A-7 | The schema builder can record, per union member, whether its typedef chain holds `zt:address` | `unionMembersFromType` holds each member's compiled `model.Type`, whose `TypedefChain` the compiler fills for union members | - | read | validated |
| A-8 | The validator `ValidateCustomSections` builds holds every compiled-in module and every joined external module, so the walk sees their `address-member` leaves | `PublishExternalModules` (`yang_schema.go`) joins the compiled externals into the resolved set (`yang.Join`) and publishes it; `YANGValidator` builds its validator through `yangValidatorCache` once per module set, over that joined set (read 2026-12-11) | - | read | validated |
| A-9 | List keys are not normalised today | `parser_list.go` `parseList` and the inline block validate a key with `ValidateListKey` and store it as written; `NormalizeLeafNodeValue` is called for child values only (`parser_list.go`, `parser.go`, `setparser_inline.go`, read 2026-12-11) | - | read; AC-17, AC-23 test the added normalisation | validated |
| A-10 | Every verb that names an entry by key (`set`, `delete`, `edit`, `deactivate`, `activate`) reads the key through `config.ParseListAddress`, so one normalisation there reaches them all | `cli/editor_commands.go` reads the address with `config.ParseListAddress` after `ValidateListKey` (read); the set parser's own key reads (`setparser_refusal.go`, `list_repeat.go`) call `ValidateListKey` (grep); the delete, deactivate and activate paths were not traced to the reader | A verb that reads the key elsewhere would miss a `/32` entry; that site then calls the same normalisation | trace each verb's key read before phase 3; AC-23 drives each verb | partly read |
| A-11 | The member delete of the editor and API config sessions goes through the config write path, where the last member's deletion can keep the present-empty leaf | `Tree.syncMultiValueToValueLocked` is the one place a leaf-list loses its last member (read); the delete verb's caller was not traced | A delete path that removes the leaf directly would read as absent; that path then takes the same rule | trace the member delete; AC-20 deletes the last member through the editor | partly read |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The firewall's refusals change words or order when the member half moves | `TestParseAddressListRefusals` or a firewall parse `.ci` red | The parser calls the classification per member and the builders in its own order, with `networkCovered` as the builder's input; those tests stay as written (AC-8) |
| R-2 | A typedef-carried reference changes a leaf that already carries its own reference | a leaf with two sources | The schema build refuses a leaf whose own reference differs from its type's, naming both (AC-7) |
| R-3 | `@x` names a table set and a group | a commit accepted with an ambiguous name | Choice C-1; option (a) refuses it naming both, through the provider registry (AC-14) |
| R-4 | A consumer reads an unknown or empty group as an empty list | an open service or an empty match | Unknown is an error; an empty group is refused; the only empty answer is `none`'s, which the answer names, and a consumer that would read nobody as "any" matches nothing or refuses (AC-10, AC-20) |
| R-5 | The foundation lands with no consumer, so `@name` reaches no user | a merged foundation with no `.ci` that resolves `@name` from a real leaf | Closure waits for `spec-service-source-access-lists.md` "Phase: Wiring", whose `.ci` files prove `@name` end to end (Implementation Steps) |
| R-6 | A large group slows every commit | verify time | The source indexes the groups once per parent node (the walk caches its answer); resolution is linear in the members |
| R-7 | A consumer uses the type and forgets `ConfigReads: policy` | its resolution answers an unknown-name error at verify | The pairing test refuses the registration (AC-15); the error is loud, never an empty list |
| R-8 | An earlier union branch accepts an address before the `zt:address` branch | a bare host stored unnormalised in such a leaf | RFC 7950 Section 9.12 order decides: the value belongs to the earlier branch; AC-12 fixes the order the shared type is used in |
| R-9 | The compiler change ships with a stale cache | a leaf of the type with no reference in a build | The manifest digests the compiler inputs and regenerates the cache |
| R-10 | The token branch makes a mistyped member reach the source instead of the type, so its refusal must be as good as a type refusal | a refusal with no fix for `banana` | The core leaf's non-address refusal names the leaf, the value, the accepted forms (a prefix, an address, `@group`, `none`) and the fix (AC-24) |
| R-11 | Keeping a present leaf-list with no member changes what `[ ]` means for other leaves | a red test of another leaf-list | Only leaf-lists of a type whose source answers an empty-list refusal keep it; every other leaf-list keeps today's behaviour (AC-20's survivors) |
| R-12 | A consumer leaf of the shared type with no position provider | every value at that leaf refused | The refusal names the leaf and the missing provider; the pairing test refuses the build first (AC-22) |
| R-13 | A start leaves a group out and a referrer reports a fix validate does not confirm | an operator told to correct a block that is correct | The left-out refusal and the definition-caused report carry the group's fix (AC-18) |
| R-14 | The group-name check at the first member is skipped for a group with no `address` value | a group `-x` fed only by a member source accepted | The tree validator that counts members also judges the name of a group with no `address` value (AC-11) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A firewall refusal text, the stored form of a firewall bare host, a leaf that names an unknown group accepted, or a leaf's own reference changed |
| How is it reverted? | Each phase is its own commit |
| Who else touches this path? | `spec-service-source-access-lists.md`, `spec-address-group-consumers-1-forwarding.md`, `spec-address-group-consumers-2-bgp-policy.md`, `spec-address-group-consumers-3-services-protocols.md`, `spec-firewall-remote-group.md` (amended) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze config validate` on a config with `policy address-group noc address 10.0.0.1/24` | → | the typedef-carried reference, the `policy-address-group` source, the core builder | `test/parse/address-group-host-bits.ci` |
| A config file holding `policy address-group noc address 192.0.2.7`, read back | → | the write path's normalisation by the `zt:address` branch | `test/parse/address-group-bare-host.ci` |
| `ze config validate` on `policy address-group a address @b` | → | the source's position rule | `test/parse/address-group-nested-refused.ci` |
| `ze config validate` on `policy address-group noc address fe80::1%eth0` | → | the token branch, the source, the core zone refusal | `test/parse/address-group-zone-refused.ci` |
| `ze config validate` on a group `q { }`, a group `[ none ]` and a list `[ none 10.0.0.0/8 ]` | → | the scoped tree validator, the source's `none` rule | `test/parse/address-group-none-and-empty.ci` |
| `ze start` on a config whose group holds `10.0.0.1/24` | → | the definition block, the exclusion, the hub report | `test/ui/start-leaves-out-bad-address-group.ci` |
| A config whose consumer leaf names `@nco` through `ze config validate` | → | the typedef-carried reference on a real consumer leaf | `test/parse/source-access-unknown-group.ci` (planned by `spec-service-source-access-lists.md` "Phase: Wiring") |
| A firewall term with a host-bits member through `ze config validate` | → | `ParseAddressList` calling the core builder | `test/parse/firewall-prefix-host-bits-rejected.ci` (existing, unchanged) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `policy { address-group noc { address [ 198.51.100.0/24 2001:db8:100::/48 192.0.2.7 ]; } }` committed | Accepted; the stored config holds `192.0.2.7/32`; the group resolves to IPv4 198.51.100.0/24 then 192.0.2.7/32, and IPv6 2001:db8:100::/48 | Every member, in its family: a group may mix families |
| AC-2 | A group member `10.0.0.1/24`; then `[ 10.0.0.0/8 10.0.0.1/24 ]` | Refused at the editor commit, at reload and in `ze config validate`, each with the same refusal, and at start the group is left out with a report carrying the same words (AC-18): the problem names `policy address-group noc address "10.0.0.1/24" has host bits set`, the fix reads `delete policy address-group noc address 10.0.0.1/24, then set policy address-group noc address 10.0.0.0/24`; for the second list the fix is the delete alone, because `10.0.0.0/8` covers the network | `10.0.0.0/24` and the bare host `10.0.0.1`, which are accepted |
| AC-3 | A group member `@other` | Refused at commit, reload and `ze config validate` (left out at start, AC-18): groups do not name groups; the fix names copying `other`'s members, or naming both groups where the group is used. Tab in a group's `address` offers no `@name` | Literal members of the same group |
| AC-4 | A leaf of the shared type holds `@noc` while `noc` exists; another holds `@nco` | `@noc` is accepted; `@nco` is refused at commit and in `ze config validate`: the problem names the leaf and `nco`, the why says no address group of that name is defined, the fix reads `set policy address-group nco address <prefix>, or delete <leaf> @nco`; Tab after `@` in that leaf offers `@noc` | Every defined group, offered and accepted |
| AC-5 | A leaf of the shared type holds `10.0.0.1/24`, then `10.0.0.1` | The first is refused with the AC-2 refusal naming that leaf; the second is stored as `10.0.0.1/32` | Canonical prefixes and bare hosts |
| AC-6 | A commit deletes `noc` while a leaf names `@noc`; another commit deletes an unreferenced group; a config file read at start whose service block names a missing group | The first is refused with the AC-4 refusal at the leaf that still names `@noc`; the second is accepted; at start that service block is left out with its report naming the refusal, and ze starts with its other services. A rename is a new group, the references moved, then the old deleted | An unreferenced group is deleted freely; the other services start |
| AC-7 | A fixture leaf whose type derives from `address-member` through a typedef of its own and carries no `ze:reference`; a fixture leaf that carries a different `ze:reference` of its own beside that type | The first is completed and checked by `policy-address-group`, as when the type is used directly or as a union member; the schema build refuses the second, naming the leaf and both sources | Leaves of other types keep their own references unchanged; `ze:help` of a typedef reaches its leaves as before |
| AC-8 | The firewall parser after the work | `TestParseAddressListRefusals`, `TestParseAddressListRefusesNoMember`, `TestParseAddressListEntryCap`, `TestParseAddressMatchRejectsHostBits`, `TestParseAddressMatchNormalizesBareHost`, `firewall-prefix-host-bits-rejected.ci` and `firewall-address-list-rejected.ci` pass as written; a term accepted before is accepted with the same prefixes and stored with the same form | Every limit of the kernel set (no member, 128 members, one family, no covered member, no `@set` beside members) and their order stay the firewall's |
| AC-9 | A table-driven list of member lists (`[10.0.0.0/24]`, `[192.0.2.7]`, `[2001:db8::1]`, `[10.0.0.1/24]`, `[10.0.0.0/8 10.0.0.1/24]`, `[fe80::1%eth0]`, `[not-an-address]`) | The core leaf, the `policy-address-group` source (for a group and for a consumer leaf, given the same list) and `ParseAddressList` answer each list with the same prefixes or the same refusal words, the zone and non-address lists included; for `[10.0.0.0/8 10.0.0.1/24]` all three give the delete-only fix from the one core covered-member predicate, and the firewall package declares no covered-member predicate of its own | None: one declaration answers every caller |
| AC-10 | Resolution of `[ @noc 192.0.2.0/24 ]`; of `[ @missing ]`; of `[ @quarantine ]` where `quarantine` holds `none`; of `[ none ]` | The first answers IPv4 198.51.100.0/24, 192.0.2.7/32, 192.0.2.0/24 and IPv6 2001:db8:100::/48, identical over a delivered section decoded from its JSON form as a forked plugin receives it and over the policy registry's `LookupData`; the second answers an error naming `missing`; the third answers two empty families and names `quarantine` as holding nobody; the fourth answers two empty families and says the list is `none` | A group holding nobody, and the list `none`: both exist by the operator's word, and the answer says so, so no consumer reads an empty answer it cannot explain |
| AC-11 | A group named `noc-1_a`; one named `-x` holding `none`; one named `-y` holding only a test member source's node | The first is accepted and referenced as `@noc-1_a`; the second and third are refused at commit, reload and `ze config validate`, once each, naming the group and that `@` cannot name it, with the fix to rename it; at start each is left out with that report | Names that the `@` pattern can reference |
| AC-12 | A fixture leaf whose type is a union of an enumeration `any` and `address-member`, holding `any`, `192.0.2.7`, `@noc`, `@nco` | `any` is stored as typed and accepted without the source being asked; `192.0.2.7` is stored as `192.0.2.7/32`; `@noc` is accepted; `@nco` is refused with the AC-4 refusal; Tab in the empty leaf offers `any`, `none` and `@noc`, which needs `ReferenceInstances` to carry the other branch's `any` beside the source's names, since the editor completes a reference leaf from that answer alone | Values of the other branch: the reference covers only the values its branch accepts |
| AC-13 | `set policy address-group noc address fe80::1%eth0` in the editor; the same line in a file through `ze config validate`; the same file read at start | The editor `set` accepts the token; the commit and `ze config validate` refuse it with the core leaf's zone refusal, the words `ParseAddressList` gives a zone today, naming `policy address-group noc address`, with the host prefix as the fix; at start `noc` is left out with that report and ze starts | Every address, `none` and `@name` the source accepts |
| AC-14 | A test provider registered for a fixture leaf's position answers the local name `web`; the leaf holds `@web`, then a group `web` is defined | First: accepted and offered on Tab; then: refused naming the local name and the group, the fix naming renaming one of them, and `@web` no longer offered on Tab (Choice C-1 option (a); option (b) or (c) changes this row) | A local name that no group shares, and a group no local name shares |
| AC-15 | The registrations linked in a full build; a fixture registration whose module holds an `address-member` leaf and declares no `policy` read | Every linked registration whose module holds such a leaf declares `policy` in `ConfigReads` or `ConfigRoots`; the fixture is refused by the pairing test naming the registration and the leaf | Registrations whose modules hold no such leaf |
| AC-16 | A firewall term `source-address 192.0.2.7` after the write path changes | Stored as `192.0.2.7/32`, as before; a fixture leaf whose union holds a prefix type and an address type that do not derive from `zt:address` stores `192.0.2.7` as typed | The firewall typedef, which takes `zt:address`; the census found no other union of the two |
| AC-17 | A fixture list keyed by one leaf of the shared type, with entries `192.0.2.7`, `10.0.0.1/24`, `@noc`, `@nco` and `none`, each holding a child leaf, written in a file and by `set` | `192.0.2.7` is stored as the key `192.0.2.7/32` on both paths; `10.0.0.1/24` is refused with the fix renaming the entry to `10.0.0.0/24` (never the delete alone, even when another key covers it); `@noc` is accepted; `@nco` is refused with the AC-4 refusal; `none` is refused as a key, the fix being to delete the entry | Every key the type and the rule accept |
| AC-18 | A config file read at start whose group `bad` holds `10.0.0.1/24`, named as `@bad` by a fixture leaf inside the registered service block `fixture svc` of the service "fixture service", beside a group `good` named by another fixture service; separately, the same group named by a fixture leaf in no block | First case: ze starts and the service naming `@good` runs. `bad` is reported with effect "the address group bad is left out; ze and its other services keep running", problem `policy address-group bad address "10.0.0.1/24" has host bits set`, why "This prefix matches network 10.0.0.0/24; write its network address explicitly.", fix "delete policy address-group bad address 10.0.0.1/24, then set policy address-group bad address 10.0.0.0/24, then restart ze". `fixture svc` is reported with effect "the fixture service is not started; ze and its other services keep running", problem "The fixture service cannot start: `fixture svc` names @bad, the address group this start left out.", the same why and the same fix as `bad`; neither report says "no address group bad is defined" nor "as `ze config validate` reports". Both lines are logged under `doctor-service-not-started` and found by `ze doctor`. Second case: the start is refused with `bad`'s refusal, problem, why and fix as above. The same config at commit and reload is refused whole | Everything not holding or naming the bad group; every other excluded block keeps today's report words |
| AC-19 | `policy address-group quarantine { address [ none ]; }`; a fixture allow-list leaf `[ none ]`; a list `[ none 10.0.0.0/8 ]`; Tab in an empty leaf and in a leaf holding `10.0.0.0/8` | The group and the allow list are accepted and resolve to nobody (AC-10); `[ none 10.0.0.0/8 ]` is refused naming the leaf, that `none` stands alone, and the fix to delete `none` or the other members; Tab offers `none` in the empty leaf and not beside `10.0.0.0/8` | A list holding only `none`, at a position that admits or narrows |
| AC-20 | A group `q { }` with no `address` and no member-source node; a group `r` with only a test member source's node; a fixture allow-list leaf written `[ ]`; the last member of that leaf deleted in the editor; then `delete` of the whole leaf | `q` is refused at commit, reload and `ze config validate` with problem "`policy address-group q` holds no member", why "an empty group means nothing on its own", fix "`set policy address-group q address none`, to hold nobody, or add its members", and at start `q` is left out with that report; `r` is accepted; `[ ]` and the deleted last member are both refused with problem "`<leaf>` is an empty list", why "an empty address list means nothing on its own", fix "`set <leaf> none`, to admit or match nobody, or `delete <leaf>`, for no restriction"; after deleting the whole leaf the commit is accepted and the leaf is absent | A group fed by a member source; an absent list, which means no restriction; every leaf-list of another type, whose `[ ]` keeps today's meaning |
| AC-21 | A test position provider answers "blocks" for a fixture deny-list leaf and "admits" for a fixture allow-list leaf; each names `@quarantine` (holds `none`), then `[ none ]`, then `[ @quarantine 10.0.0.0/8 ]` | At the deny leaf all three are refused at commit and `ze config validate`, naming the leaf, the group where there is one, why (it would block nobody) and the fix (name a group that holds the addresses to block, or delete the rule); at start the block holding the deny leaf is left out with that report. At the allow leaf all three are accepted | Every admitting or narrowing position; a blocking position naming groups with members |
| AC-22 | The registrations linked in a full build; a fixture leaf of the shared type with no position provider; a fixture leaf of the shared type in no registered block and under no root of a boot-holding registration | Every linked leaf of the shared type has a position provider and sits under a registered service or definition block or under a root of a registration that holds the boot; the first fixture is refused by the pairing test naming the leaf and the missing provider, and at commit every value at it is refused naming the same; the second is refused by the pairing test naming the leaf | Leaves of other types |
| AC-23 | The AC-17 fixture list holding the entry stored as `192.0.2.7/32`; the editor runs `delete`, `edit`, `deactivate` and `activate`, each naming the entry as `192.0.2.7` | Each verb reaches the entry `192.0.2.7/32`: delete removes it, edit enters it, deactivate and activate toggle it; none creates a second entry | Verbs naming the entry by its stored key |
| AC-24 | A config file read at start whose group `typo` holds `banana`, and whose group `long` holds `10.0.0.0/33`, each named by a fixture service | ze starts; each group is left out with the core leaf's non-address refusal naming the leaf and the value, the accepted forms (a prefix, an address, `@group`, `none`) and the fix; each naming service is reported as in AC-18; at commit and `ze config validate` the same members are refused | Every member the source accepts |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Defines the NOC prefixes once | config → write path → reference walk → stored group | `test/parse/address-group-bare-host.ci` |
| 2 | Mistypes a member with host bits | reference walk → `policy-address-group` → core builder → refusal with the fix | `test/parse/address-group-host-bits.ci` |
| 3 | Names the group from a service and mistypes its name | reference walk → refusal with both fixes | `test/parse/source-access-unknown-group.ci` (first consumer) |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestClassifyMember` (`internal/core/addressgroup`), table-driven | AC-5, AC-9: network, host-bits flag, host prefix, zone and non-address refusals | |
| `TestHostBitsRefusalCovered` | AC-2: the fix with and without the covered input | |
| `TestResolvePerFamily`, `TestResolveUnknownNameIsError`, `TestResolveNamesEmptyGroup`, `TestResolveFromDecodedSection`, `TestResolveFromLookupData` | AC-1, AC-10 | |
| `TestPositionProviders` | AC-14, AC-21: a registered provider's local names and blocking answer reach the source | |
| `TestUnregisteredPositionRefused` | AC-22: a value at a position with no provider is refused naming the leaf | |
| `TestCoveredPredicateShared` (`internal/core/addressgroup`) | AC-9: the one covered-member predicate; `networkCovered` no longer exists in the firewall package | |
| `TestResolveNone`, `TestResolveNamesNobodyGroup` | AC-10, AC-19 | |
| `TestNoneStandsAlone`, `TestNoneRefusedAsKey`, `TestNoneOfferedOnlyInEmptyList` (`internal/component/policy`) | AC-17, AC-19 | |
| `TestEmptyGroupRefused`, `TestGroupWithMemberSourceAccepted` (`internal/component/policy`, scoped tree validator) | AC-20 | |
| `TestEmptyListKeptAndRefused`, `TestDeleteLastMemberKeepsEmptyList`, `TestOtherLeafListEmptyUnchanged` (`internal/component/config`) | AC-20 | |
| `TestBlockingPositionRefusesNobody` (`internal/component/policy`) | AC-21 | |
| `TestEveryAddressMemberLeafHasProviderAndBlock` (an external test package linking every registration) | AC-22 | |
| `TestListKeyVerbsReachNormalisedEntry` (`internal/component/cli`) | AC-23 | |
| `TestScopedValidatorLeavesOutOneEntry` (`internal/component/config`) | AC-20: a wildcard-scoped tree validator removes only the entry it names | |
| `TestLeftOutDefinitionRefusal`, `TestReferrerRecordNamesDefinition` (`internal/component/config`) | AC-18 | |
| `TestDefinitionBlockReport`, `TestDefinitionCausedBlockReport` (`cmd/ze/hub`) | AC-18: the exact effect, problem, why and fix | |
| `TestAddressGroupReferenceSource` (`internal/component/policy`) | AC-2 to AC-4, AC-6, AC-14: position rule, groups and local names, both fixes | |
| `TestAddressGroupNamePattern` | AC-11 | |
| `TestAddressGroupKeyedList` (`internal/component/config/yang`, fixture module) | AC-17 | |
| `TestStartLeavesOutBadGroup` (`internal/component/config`, fixture service block) | AC-18 | |
| `TestAddressMemberLeavesReadPolicy` (an external test package of `internal/component/policy`, linking every registration) | AC-15 | |
| `TestTypedefChainCarriesExtensions` (`internal/component/config/yang/compiler`) | AC-7: a typedef's `ze:reference` and `ze:help` reach the chain of a derived typedef and of a union member | |
| `TestTypedefReferenceReachesLeaf`, `TestTypedefReferenceScopedToBranch`, `TestLeafWithTwoReferencesRefused` (`internal/component/config/yang`), over a fixture module | AC-7, AC-12 | |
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
| `address-group-none-and-empty` | `test/parse/address-group-none-and-empty.ci` | AC-19, AC-20 | |
| `start-leaves-out-bad-address-group` | `test/ui/start-leaves-out-bad-address-group.ci` | AC-18's group report and AC-24: ze starts, the group is left out with its exact report, and `ze doctor` finds it; the referrer half of AC-18 needs a real consumer leaf, so it is proven by `TestDefinitionCausedBlockReport` here and end to end by the first consumer's start `.ci` (`spec-service-source-access-lists.md`) | |
| `firewall-prefix-host-bits-rejected`, `firewall-address-list-rejected` | `test/parse/` (existing, unchanged) | AC-8 | |
| `source-access-unknown-group`, `source-access-group-in-use` | `test/parse/` (planned by `spec-service-source-access-lists.md` "Phase: Wiring") | AC-4, AC-6 end to end | |

## Subsystems changed
- `internal/core/addressgroup` - new core leaf: the classification of one address member, the one builder of each member refusal (host bits, zone, not an address), the one covered-member predicate, the resolution of a list of members into per-family prefixes over a group lookup (`none` and groups holding it named in the answer), the registry of position providers, and the member-source registry interface `spec-firewall-remote-group.md` fills
- `internal/component/policy` - the `address-member` typedef (`none`, `zt:address`, `member-token`) carrying `ze:reference "policy-address-group"`, the `address-group` list under `policy`, the `policy-address-group` reference source (member rule, `none`, group names, blocking positions, left-out groups, the empty-list refusal), the position provider of the group's `address`, the scoped tree validator refusing a group with no member, and the `policy/address-group[*]` definition block
- `internal/component/config` - the write path: a value or a list key is stored with a bare host as its host prefix when the union branch that accepts it derives from the core `address` typedef, replacing the type-name test (`isPrefixTypeName`, `leafNormalizesHostToPrefix`), the key at `ParseListAddress` and the parser's key paths; a leaf-list of a type whose source answers an empty-list refusal kept present with no member; definition blocks beside service blocks, the left-out definitions handed to the next pass, and an `ExcludedBlock` naming the definition that caused it; a wildcard-scoped tree validator answering the entries it refuses
- `internal/component/config/yang` - the core `address` typedef in `ze-types.yang`; the reference of a value read from the leaf, else from the union branch of its type that accepts it; completion, the walk, the held-source check and the source-value collection read it; a leaf carrying a reference while its type carries another is refused at schema build; the source is handed the leaf's context (its reader extension, the left-out definitions) and asked for its empty-list refusal at a present list with no value
- `internal/component/config/yang/model` - a compiled typedef keeps its own extensions
- `internal/component/config/yang/compiler` - the typedef chain carries each typedef's extensions, as it carries `ze:help`
- `internal/component/firewall` - the address-list parser takes the classification, the refusal builder and the covered-member predicate from the core leaf and keeps its kernel-set limits and its order of checks; the literal branches of `typedef ip-prefix` become the core `address` typedef
- `cmd/ze/hub` - the start report of a left-out block: a definition block (an address group) is reported as left out, never as a service not started, and a block left out because it names a left-out definition carries that definition's problem and fix

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `list address-group` and `typedef address-member` (with `member-token` and the `none` enumeration) in `ze-policy-conf.yang`; `typedef address` in `ze-types.yang`; the firewall typedef's literal branches |
| YANG validation constraints | Yes | The member typedefs and the typedef-carried `ze:reference` |
| YANG custom validators | No | The reference source carries the member rule |
| CLI commands/flags | No | No command |
| CLI grammar (keyword before value) | N-A | No command |
| Editor autocomplete | Yes | `@name` and local names from the reference source |
| Functional test for new RPC/API | N-A | No RPC |
| Pipe completeness | N-A | No command |
| Env var registration | No | Configuration only |
| Doctor check for runtime dependencies | N-A | No runtime dependency: a group is configuration |
| Doctor code per problem class | N-A | Every refusal is an `opererr` error of the walk at commit, reload, start and validate; a service block left out at start is reported by the existing exclusion report |
| Prometheus counters/metrics | No | Nothing runs per packet here |
| BGP family surface | N-A | No BGP family work |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature? | Yes | a `features/` entry for address groups, its level read from `./le feature report` |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`; `docs/architecture/config/yang-config-design.md` section 9 (the two member types) and section 4 (a reference on a typedef, scoped to its branch) |
| 3 | CLI command added/changed? | No | - |
| 4 | API/RPC added/changed? | No | - |
| 5 | Plugin added/changed? | No | - |
| 6 | Has a user guide page? | Yes | `docs/guide/route-policy.md` (the `policy` root gains groups); `docs/guide/firewall.md` (the member rule's home) |
| 7 | Wire format changed? | No | - |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/plugin-development/schema.md`: an external module may use `policy:address-member`; it must declare `policy` among its config roots to receive the groups, and resolves them from the delivered JSON (`address-group` entries, each an `address` list of canonical strings), since it cannot import the core leaf |
| 9 | RFC behavior changed? | No | - |
| 10 | Test infrastructure changed? | No | - |
| 11 | Affects daemon comparison? | Yes | `docs/guide/migrating-from-vyos.md`: a VyOS `address-group` or `network-group` gains `policy address-group` as its target once the firewall consumer lands |
| 12 | Internal architecture changed? | Yes | `docs/architecture/core-design.md` 14b (the classification and refusal builders move to the core leaf); `ai/doors/config-yang.md` trap on typedef extensions (true now only of `ze:validate`) |
| 13 | Route metadata keys? | No | - |
| 14 | Prometheus counters? | No | - |
| 15 | Registered inventory changed? | Yes | one reference source; the generated inventories refreshed |
| 16 | Changed source referenced by doc anchors? | Yes | found per phase with `./le doc check all` |
| 17 | Existing docs show examples for this area? | Yes | the firewall guide's host-bits example keeps its words |

## Design presentation

### What changes

An operator can name a list of addresses and prefixes once, under `policy`, and refer to it as `@name`. This spec builds the list, its rules and the plumbing every user of it shares; it adds no user of it. A member of a group is a prefix or a single address, written as today in a firewall term: a single address stands for its /32 or /128, and a prefix with host bits is refused with the exact command that fixes it. That rule now lives in one place, and the firewall's parser uses it from there with its words unchanged. Any config leaf whose type is the new shared member type accepts `@name`, offers the defined groups on Tab, and refuses an unknown name or the deletion of a group still in use, by one walk at commit, reload and `ze config validate`, with no code in the feature that owns the leaf; at start the same walk leaves out only the bad group and what names it, and ze starts. A leaf that also takes a keyword keeps it: only the address values are judged as addresses. The word `none` means nobody and stands alone; an empty list or a group with no member is refused with the fix to write `none`, and a rule that blocks traffic is refused when it would block nobody. At start a group that cannot be used is reported as left out, and everything that names it is reported with the group's own problem and fix.

### Before and after

1. Before: no named address list outside a firewall table. After: `policy { address-group noc { address [ 198.51.100.0/24 2001:db8:100::/48 192.0.2.7 ]; } }` is accepted and stored with `192.0.2.7/32`.
2. Before: the firewall alone refused `10.0.0.1/24`. After: the same refusal, the same words, for a group member: `policy address-group noc address "10.0.0.1/24" has host bits set` ... `Fix: delete policy address-group noc address 10.0.0.1/24, then set policy address-group noc address 10.0.0.0/24`.
3. After, in a consumer leaf (the first is a service's `allow-from`): `@nco` at commit is refused with "no address group nco is defined ... Fix: set policy address-group nco address <prefix>, or delete service dns allow-from @nco"; Tab after `@` offers `@noc`.
4. After: `delete policy address-group noc` while a service names `@noc` is refused with the same refusal, at that service's leaf.
5. After, at start: a config file whose `service geodns` names a missing group starts ze without GeoDNS and reports why; one whose group holds `10.0.0.1/24` starts ze without that group and without every service that names it, each reported with the member and its fix. A firewall term naming that group refuses the start, as any firewall configuration that fails at boot does.
6. Before: a left-out block read "the <service> is not started ... Correct `<block>` as `ze config validate` reports". After, for the group: "error: the address group bad is left out; ze and its other services keep running: policy address-group bad address "10.0.0.1/24" has host bits set ... Fix: delete policy address-group bad address 10.0.0.1/24, then set policy address-group bad address 10.0.0.0/24, then restart ze"; for a service naming it: "The geodns service cannot start: `service geodns` names @bad, the address group this start left out." with the same fix.
7. After: `policy address-group quarantine { address [ none ]; }` is accepted and holds nobody; `allow-from [ none ]` admits nobody; `deny-from [ @quarantine ]` is refused because it would block nobody; `address-group q { }` and `allow-from [ ]` are refused with "write `none` if nobody is intended"; an absent `allow-from` still means no restriction.
8. After: `set policy address-group noc address banana` is accepted by the editor's `set` and refused at commit with the non-address refusal and its fix; in a file read at start, `noc` alone is left out and ze starts.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Groups under `firewall`, beside `domain-group` | Ruling 1 places the one named list under `policy`, which every build carries and every plugin can read |
| Each consumer leaf carrying both the member type and `ze:reference`, a schema check pairing them | Two declarations per leaf for one fact, and the 2026-12-11 row has a leaf gain groups "by using one shared YANG type that carries the group reference" |
| `address-member` in the core types module `ze-types.yang` | The core module would name a source only the policy component registers, which is config code naming a feature; the typedef lives with its owner, whose module connected, static and policyroute already import. The literal `zt:address`, which names no source, stays in core |
| A policy `InProcessConfigVerifier` judging group members | It runs in `ze config validate` but neither at start nor in the editor commit walk, so two doors would disagree; the reference walk runs at all four |
| A reference asked of every value of a leaf whose union holds the shared type | A keyword branch (`any`) would be judged as a group name and refused; the branch order of RFC 7950 Section 9.12 already picks the instance rule |
| Refusing a union that holds the shared type beside another branch | Smaller, but it would leave a match leaf that also takes a keyword unable to name a group, against the 2026-12-11 row |
| Keeping `isPrefixTypeName` and descending nested unions | A literal list of type names decides the behaviour of a type nobody listed; the branch's typedef identity answers for every type |
| Accepting an empty group, each consumer deciding what it means | Ruling 4: an empty list or group never means anything on its own; `none` says nobody explicitly |
| Each consumer's verifier refusing a blocking rule that names a group holding `none` | The in-process verifier runs neither at start nor in the editor's commit walk, so the doors would disagree and a start would accept what a commit refuses; the position provider lets the one source decide at all four doors |
| The member type's union refusing a non-address at parse, as the first text had it | A parse refusal ends the start before any scoping (`loadConfig`), against core-design row 2026-11-26's "a looking-glass address list that does not parse" |
| `min-elements 1` on the group's `address` | Refuses a group fed only by a member source, and its "too few entries" carries no fix |
| Reading `[ ]` as nobody | A second spelling for nobody, which ruling 4 forbids, and indistinguishable today from an absent list, so it would silently change meaning on a round trip |
| Host normalisation declared as a `ze:` extension on the typedef (`zt:address` carrying a normalise-to-host-prefix extension), now that a typedef's extensions reach its leaves | Two declarations of one fact on the same typedef: its identity already says what it holds, and an extension beside it could be copied onto a typedef of another shape with nothing to refuse it. It would also add an extension keyword and its registration for one user. It stays the alternative if a second normalisation (a MAC address, say) needs the same mechanism |
| Rewriting a referrer's unknown-name refusal in the start exclusion | The engine would have to know that `@x` names `policy/address-group[x]`, a feature fact in config code; handing the left-out definitions to the source keeps that knowledge with its owner |
| A scoped tree validator per group name | Registration is static and a group's name is data; the wildcard-scoped validator answers the entries it refuses instead |
| Refusing the whole start for a bad group member | A group named only by an optional service would stop ze from starting, against core-design row 2026-11-26; the existing service-block exclusion scopes it instead, and the essential services still refuse |
| A scoping mechanism of its own for group failures at start | The service-block exclusion already scopes any walk failure by path and re-walks after each removal; a second mechanism would be a second answer to one question |
| Deriving `ConfigReads: policy` from the type | Delivery is declared per registration for each of the thirteen reference sources today; deriving it from a leaf's reference changes every source's registration and the delivery join, a design of its own. Here the two declarations are compared by a test, and a missing read fails loud at resolution |
| Groups that name groups | Cycle detection and an order of expansion for no use asked for; a consumer may name several groups |
| The member rule kept in the firewall and imported by others | A component import from every tier, and a core leaf cannot import it |
| A group carrying `ge` and `le` | Ruling 2: the bounds are the prefix-list entry's, and a group stays a list of addresses and prefixes |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | What `@x` means in a leaf that also names table-local objects (a firewall term) when the table declares a set `x` and `policy` declares a group `x`. Enforced here by the `policy-address-group` source through the local-name provider registry; the providers are registered by `spec-address-group-consumers-1-forwarding.md` | (a) the commit is refused, naming both, with the fix to rename one (recommended: no silent precedence, and the name always reads one way; AC-14); (b) the table's set wins, the group is reached only when no set has the name; (c) a different spelling for a group in a term (no provider registry needed) | open |
| C-3 | A rule that blocks traffic whose own list is the literal `[ none ]` (no group named). His ruling refuses a blocking rule naming a group that holds `none`, "because it would block nobody", and also says `none` "may stand alone in any address list" | (a) refused like a group holding `none`, by the same reason (what AC-21, the Task row "Nobody, empty and absent" and the `agrees` verdict on the `none` row follow today); (b) accepted: the operator wrote nobody at the rule itself, so nothing is disarmed at a distance, and AC-21, that Task row and the verdict drop the literal case | open |

Decided, no longer a choice: C-2 (what a deny, drop or reject rule does when it names an empty group). Thomas chose "Refuse the commit" on 2026-12-11; recorded on `docs/architecture/config/yang-config-design.md`, Design decisions, and in `plan/records/ruling-policy-address-group-everywhere.md`, and applied with his ruling on `none` in "Nobody, empty and absent".

## Implementation Steps

1. **Phase: core leaf** - classification, refusal builders, the covered-member predicate, resolution over a group lookup (`none` named), the position provider registry and the member-source registry interface, with their unit tests; `ParseAddressList` calls them in its own order and `networkCovered` is deleted (AC-8, AC-9, AC-10).
2. **Phase: typedef reference** - `model.Typedef` keeps its extensions, `emitTypedefChain` emits them, the reference readers take the per-value rule, the two-references refusal; fixture modules (AC-7, AC-12).
3. **Phase: write path** - `typedef address` in `ze-types.yang`; the firewall typedef's literal branches move to it; normalisation by the accepting branch's type; `isPrefixTypeName` and `leafNormalizesHostToPrefix` deleted (AC-5, AC-16).
4. **Phase: group** - `typedef address-member` (`none`, `zt:address`, `member-token`), `list address-group`, the `policy-address-group` source with the leaf's context, the position provider of the group's `address`, the empty-list refusal and the kept present-empty leaf-list, the scoped tree validator and its wildcard entries, key normalisation at `ParseListAddress`, the pairing tests (AC-1 to AC-4, AC-6, AC-11 to AC-15, AC-17, AC-19 to AC-24).
5. **Phase: start** - definition blocks, the left-out definitions handed to the next pass, `ExcludedBlock` naming its cause, the `policy/address-group[*]` definition block, the hub's two report forms (AC-18, AC-24 at start).
6. **Phase: first consumer** - this spec closes with `spec-service-source-access-lists.md` "Phase: Wiring", whose `.ci` files prove `@name` from a real leaf, through `ze config validate`, in process and forked (R-5).

Each phase edits the pages its change makes wrong before the next phase starts.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| One rule | No classification of an address member and no member refusal built outside the core leaf in the changed subsystems, except the firewall set element (`validateCIDRElement`), which `spec-address-group-consumers-1-forwarding.md` moves, keeping its own words |
| One reference rule | Every reader of a reference goes through the per-value rule; no reader still reads only `entry.Extensions` |
| No name list | Host normalisation names no type other than `zt:address` |
| Exact refusal | Every refusal is an `opererr` error naming the leaf, why, and the fix |
| Preservation | The firewall tests of AC-8 unchanged |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| The core leaf | its unit tests |
| `policy address-group` | the `test/parse/address-group-*.ci` files |
| The typedef reference | `TestTypedefReferenceReachesLeaf`, `TestTypedefReferenceScopedToBranch` and the first consumer's `.ci` |
| The firewall unchanged | AC-8's tests |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Fail-open | An unknown name answers an error, never an empty list; the only empty answer is `none`'s, named in the answer; an empty list or group is refused; a blocking rule that would block nobody is refused; a position with no provider is refused; a missing `policy` read is refused by the pairing test |
| Input validation | Host bits, zone, non-address, nested `@name`, ambiguous `@name`, the name pattern |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| A-1 or A-8 broken | Back to DESIGN with the judge: the join or the validator must carry the type's reference, never a per-leaf copy |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The rule for one member is a fact about addresses, not about the firewall; it belongs in core where every parser can reach it, and its refusal is built once with the caller's context as input.
- A group is useful only if a leaf gains it by its type. Putting the reference on the type, scoped to the values its branch accepts, is what keeps "every address match accepts `@name`" true for a leaf nobody has written yet, keyword or not.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| `policy address-group` with an `address` leaf-list | firewall root; a root of its own | Ruling 1 |
| `@name` as the reference spelling | a separate group leaf | The spelling the firewall taught; one leaf-list holds literals and names |
| The reference rides on the member typedef, per branch | per-leaf extension; every value of the leaf | One declaration per fact; keywords stay keywords |
| Member checks on the reference walk | a policy verifier | One walk at four doors |
| No nesting | nested groups | Simplicity; no use asked for |
| Resolution answers an error for an unknown name, and an empty answer only for `none`, which it names | an empty answer | A silently wrong value must not be reachable |
| URL-fed and DNS-fed members are member sources registered in the core leaf | a firewall set or domain group of its own kind | Rulings 1 and 5: one named list |
| `none` is a type branch; empty lists and groups are refused | empty means nobody; empty means any | Ruling 4 |
| A blocking rule that would block nobody is refused by the source through the position provider | a consumer verifier | Ruling 3, the same verdict at all four doors |
| Member refusals ride the walk; the type accepts every token | strict union at parse | Core-design row 2026-11-26: a start never ends over one list |
| A left-out group is a definition block, and its referrers carry its fix | the unknown-name refusal at the referrer | The report's fix must be one the operator can act on |

## Known Limitations
- A URL-fed or DNS-fed group needs the remote-group spec's member sources and seam before any consumer can name it.
- Every other leaf and list key of every module is still refused at parse, which ends the start; this spec moves only the shared member type's refusals into the walk (A-26 of `spec-service-source-access-lists.md` names the general case).
- Until `spec-address-group-consumers-1-forwarding.md` lands, a firewall term's `@name` still names only a table set.
- An external plugin built outside the repository resolves groups from the delivered JSON itself: it cannot import the core leaf.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] No code snippets
- [ ] Subsystems changed names directories, not files
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] The scoped package tests of each changed package, and `./le test functional parse` for the `.ci` files, run by the main thread
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A: configuration only, no protocol peer)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only
