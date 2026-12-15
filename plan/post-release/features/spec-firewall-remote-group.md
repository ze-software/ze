# Spec: firewall-remote-group

| Field | Value |
|-------|-------|
| Status | in-progress |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Adds a capability absent from the supported release: an address group whose members are downloaded from a URL, and moves the DNS-fed list into the same owner; existing supported behavior and its obligations remain required. |
| Scope | config |
| Depends | `spec-policy-address-group` (closed in 8baed458a8), `spec-address-group-consumers-1-forwarding` (closed), `plan/release/fixes/spec-config-restore-filter-inputs.md` |
| Phase | 6/6 Closure |
| Updated | 2026-12-15 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

<!-- Redesigned 2026-12-11 by ze-work agent a08dac9982db4f12f of session
     90d63be0 after the design judge refused the text committed in ebd8ba8448
     (a URL source on the firewall's table-local `list set`). That text is in
     git; this one replaces it whole. Next: the main session runs the judge,
     then presents the design. Status stays `design` until Thomas approved. -->

## Task

Operators publish blocklists, bogon lists and threat feeds as plain address or
prefix lists over HTTPS. Ze can use one today only by regenerating config out
of band.

Under the owner ruling of 2026-12-11
(`plan/records/ruling-policy-address-group-everywhere.md`, the 2026-12-11 row
of `docs/architecture/config/yang-config-design.md`),
`policy { address-group <name> }` is Ze's one named list of addresses and
prefixes, and no feature adds a named address list of its own kind beside it.
A downloaded list is therefore an address group whose members come from a
URL, and a list whose members are what DNS names resolve to is one whose
members come from those names. Both are member sources of
`policy address-group`, beside the foundation's written `cidr` members
(`spec-policy-address-group` (closed in 8baed458a8)).

Goal:

| # | Outcome |
|---|---------|
| G-1 | A group may take its members from a URL: `policy { address-group drop-list { url https://lists.example.net/drop.txt; } }`. Ze downloads the list, keeps the last good copy across restarts, asks again on the group's own `refresh-interval` or the `system address-group` default, and asks with the validators the server sent so an unchanged list costs a 304 |
| G-2 | A group may take its members from DNS names (`dns`), with every behavior the `firewall domain-group` feature has today; `firewall domain-group` and the `source-domain-group`/`destination-domain-group` leaves are removed |
| G-3 | A consumer that names a sourced group follows each refresh with no commit, in process and forked alike. The firewall is that consumer here: a term naming `@drop-list` matches the members of the last good copy, and its sets change when the copy does |
| G-4 | A consumer whose leaf does not read sourced groups refuses one at commit and in `ze config validate`, naming the group, the leaf, why and the fix |
| G-5 | A failed download keeps serving the last good copy and is retried sooner than the full interval. A list over the per-family bound is a failed download, never truncated |
| G-6 | `show`, `update` and `clear policy address-group` with name completion; doctor checks and metrics for every failure the owner can meet |

### Decisions carried, and their source

| Decision | Source | Kept here as |
|----------|--------|--------------|
| One plugin serves both sources, not two plugins with two timers, two caches and two command sets | Owner directive of 2026-09-02, recorded in the text this one replaces | The `address-group` owner plugin owns the URL and the DNS sources |
| An over-cap download is a failed fetch that keeps the previous contents, never truncated | Owner, 2026-09-02 (old R-1) | AC-4; the IRR owner already answers its own bound this way (`oversizedEntryError`) |
| A failed download keeps serving the cached list and retries sooner than the full interval | Owner, 2026-09-02 (old Goal) | AC-3, AC-6 |
| One bound on a list's size, read by every source | Owner, 2026-09-02 (old R-2) | Kept as intent. Its premise was wrong: the bound has existed since 2026-09-20 as `store.DatasetFamilyMax`, 500,000 prefixes per family, read by `firewall-irr` through `maxPrefixesPerFamily`. Its declaration moves to the core leaf both owners import, and IRR reads it from there with the same value (AC-16) |
| The source belongs on the firewall's `list set` | Owner directive of 2026-09-02 | Superseded by the ruling of 2026-12-11: a named address list is a `policy address-group` |
| Clearing a sourced list removes it from memory, store and kernel, and a reference then fails verification until an update | The delivered domain-group `clearDomainGroup` semantics | AC-17 |
| Configured names complete through a registration, with no command-specific list in core CLI code | Deferral rows of 2026-09-02 (bottom of this spec) | AC-18 |

### Why the DNS source moves in this spec

`firewall domain-group` is a named list of addresses, so under the ruling it is
a `policy address-group` member source too. It moves here, not in a spec of
its own, for four reasons. The 2026-09-02 directive put both sources in one
plugin owned by this spec. The seam this spec builds replaces the domain
plugin's way of reaching the firewall, a direct `firewall.RegisterTables` and
`ApplyAll` call from the plugin (`domain.go` `applyTables`), which works only
while the plugin runs in the daemon's process (see
`docs/architecture/firewall/table-ownership-and-shutdown-flush.md`); keeping that path beside the seam is
layering. The cache, the last-good rule, the schedule, the change log, the
restore and the show, update and clear commands are the same machinery for
both. And the URL source needs every one of them.

Thomas chose to replace `firewall domain-group` in the fifth ruling.
The ninth ruling names its replacement `dns`. The forwarding spec removes
table-local definitions. This spec converts the DNS definitions and term
references together, including commands, tests and operator examples.

A source definition and its current results are separate. A group with
no source can stand beside a prefix as a placeholder. A group with a URL
but no stored result cannot do so. A missing download must never weaken a
rule. A literal `none` or a reference to a group with `cidr [ none ]`
is valid on a blocking term. Neither starts a worker. An empty download
does not mean `none`.

### Not in scope

- `plan/post-release/features/spec-firewall-dynamic-address-group.md`: packet-triggered set population through nftables `dynset`.
- GeoIP (`plan/post-release/features/spec-firewall-geoip-set.md`) is a candidate third member source; that spec designs it against the foundation’s member-source registry and the stored dataset reader built here.
- IRR references (`source-as-set` and the rest) stay the IRR owner's: an AS-SET is a registry object resolved by `irr`, not a list the operator names under `policy`.
- Consumers other than the firewall terms (policy routes, WireGuard `allowed-ips`, service `allow-from`, BGP prefix-list entries) refuse a sourced group (G-4) until their own spec makes them readers.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - process boundary, registration
  → Constraint: "Code that only works internal is broken." The seam reaches the firewall through the daemon's store and a declared notice, never through a Go call into the firewall from the owner
  → Constraint: a member source registers itself; the policy component and the config engine name neither `url` nor `dns`
- [ ] `internal/component/firewall/README.md` - table ownership
  → Constraint: The registry is local to the daemon. Only the firewall, which owns the registry, programs the group's sets; the owner programs nothing
- [ ] `internal/core/README.md` - core leaf, state store, events
  → Constraint: `internal/core/policygroup` imports the standard library and core only; the dataset codec, the bound, the notice and the reader live there because the owner, the firewall and the IRR store all import it
  → Constraint: a plugin's state goes through the SDK state RPCs with grants registered by its own package (`statestore.RegisterPluginKeys`); a read-only grant lets a consumer read the owner's keys while the owner is stopped
- [ ] `docs/architecture/config/yang-config-design.md` - reference walk, delivery, `ze config validate`
  → Constraint: `ze config validate` never calls a live `OnConfigVerify`; the G-4 refusal lives in the reference walk, the one-source rule in the scoped group validator
- [ ] `internal/plugins/irr/README.md` - edge plugin placement
  → Decision: the owner is an edge plugin under `internal/plugins/addressgroup`, like the IRR owner `internal/plugins/irr`: nothing imports it
- [ ] `docs/architecture/irr-owner.md` - "Where it sits", "Stored keys and notices", "What a consumer reads"
  → Decision: the seam is this page's design applied to groups: the owner fetches, schedules and stores; the consumer never fetches, reads the stored copy, and pulls on a notice; a lost notice is recovered by a generation gap
  → Constraint: `ErrNotStored` alone means "nothing stored"; every other read error keeps what is enforced and is reported under a doctor code
- [ ] `docs/architecture/firewall/firewall-domain-group.md` - the DNS source being moved
  → Constraint: every behavior of its sections stays (the unit is a name in a family; a start asks only for expired answers; a write the store refuses; what earns a write; a never-resolved group refused at commit; live restore; the name beside the address)
- [ ] `docs/architecture/firewall/firewall-irr.md` - the closest consumer
  → Constraint: a reply cut short by a read cap is an error, not a shorter list; the same holds for a download cut at the body cap
- [ ] `ai/rules/performance.md` - allocation rules
  → Decision: the fetch and parse run on a timer, cold path: ordinary allocation is permitted; the dataset is encoded once with `WriteTo` into a buffer sized from its encoded length, as the IRR codec does

### RFC Summaries
- [ ] `standards/rfc/short/rfc9111.md` - validating a stored response
  → Constraint: RFC9111-4.3.1-1 MUST send the stored entity tag; RFC9111-4.3.1-2 SHOULD send the stored `Last-Modified` in `If-Modified-Since`; RFC9111-4.3.4-2 MUST update the stored header fields from a 304
- [ ] `standards/rfc/short/rfc9110.md` - conditional requests
  → Constraint: RFC9110-13.1.2-2 SHOULD send `If-None-Match` with the stored entity tags; validators are opaque and are sent back verbatim

**Key insights:**
- The IRR owner already is the seam this spec needs: stored dataset, pointer, generation and notice, read through one shared reader, working with either side forked and with the owner stopped. A group is the same shape with a group name for an AS-SET and a URL or DNS names for a server.
- The size bound already exists and refuses rather than truncates: `maxPrefixesPerFamily` in `firewall/plugins/irr/sets.go` is `store.DatasetFamilyMax`, `500_000` in `resolve/irr/store/dataset.go`; `oversizedEntryError` refuses an entry over it, and `prefixesToIntervalElements` shortens nothing. The dataset value bound, 12,000,000 bytes, is sized from it and from the 16 MiB RPC message (`pkg/zefs/keys.go` `IRRDatasetValueMax`).
- Publishers serve one validator or the other (Facts row on `firewall-domain-group.md`): Spamhaus DROP sends `Last-Modified` only, the FireHOL list on GitHub `ETag` only. The fetch stores and sends whichever the server sent.
- Policy routes already refuse a domain-group set by name (`policyroute/sets.go` `undeclaredSetError` through `firewall.ProvidedSetOwner`), so removing domain groups removes no policy-route feature.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/firewall/plugins/domain/domain.go` - `runFirewallDomain` holds the startup config in `OnConfigure`, verifies in `OnConfigVerify`, configures in `OnConfigApply` and `OnStarted`, starts one refresh worker from `OnStarted`, declares `FailureRestart`; `verify` reads a candidate store and refuses a referenced group with no usable answer, naming `update firewall domain-group <name>`, with no network I/O; `configure` reads the cache and programs before any resolve; `applyTables` calls `firewall.RegisterTables` then `firewall.ApplyAll` in the plugin's own process
- [ ] `internal/component/firewall/plugins/domain/sets.go` - `buildGroupSets` declares both families' sets of a group (an empty family included) under `firewall.DomainGroupSetNames`; `buildTables` puts them in each table whose rule names the group; `maxAddressesPerName` is 64 per name and family
- [ ] `internal/component/firewall/plugins/domain/register.go` - plugin `firewall-domain`, `ConfigRoots: firewall`, `Dependencies: firewall`, `Sends: resolve:dns`, restore registrations, `statestore.RegisterPluginKeys(... zefs.KeyFirewallDomainGroup)`, a doctor check with three codes and two event codes
- [ ] `internal/component/firewall/plugins/domain/command.go` - `clearDomainGroup` purges memory and store, then re-applies the tables and reports a store or apply failure rather than success
- [ ] `internal/component/firewall/plugins/domain/yang/ze-firewall-domain-group.yang` - `list domain-group` augmented onto `/fw:firewall` (`domain-names`, `ttl-floor` 1..86400 default 60) and `source-domain-group`/`destination-domain-group` augmented onto a term's `from`
- [ ] `internal/component/firewall/plugins/domain/yang/ze-firewall-domain-group-cmd.yang` - `update firewall domain-group` with a mandatory `name` leaf; `show` and `clear` beside it
- [ ] `internal/component/firewall/config.go` - `DomainGroupSetNames`, `domainSetMatch` (a `MatchInSet` with `ProvidedType`), `providedV6Twin` (IRR and domain prefixes), `expandProvidedTermV6`
- [ ] `internal/component/firewall/registry.go` - `dropTablesMissingAProvidedSet` holds back a table whose rule names a provided set no owner registered, with a WARN, and programs every other table
- [ ] `internal/component/firewall/plugins/irr/sets.go` - `maxPrefixesPerFamily = store.DatasetFamilyMax`; `oversizedEntryError` refuses an entry over it per family; `familySet` and `prefixesToIntervalElements` never shorten a list
- [ ] `internal/component/firewall/plugins/irr/stored.go` - the consumer reader of the IRR owner's keys: interest key, notice queue, generation gap read as "read everything"
- [ ] `internal/component/resolve/irr/store/dataset.go` - the dataset codec layout and `DatasetFamilyMax = 500_000`
- [ ] `internal/plugins/policyroute/sets.go` - `undeclaredSetError` refuses a provided set by name through `firewall.ProvidedSetOwner`
- [ ] `pkg/zefs/keys.go` - `IRRDatasetValueMax = 12_000_000` and why; `KeyFirewallDomainGroup`
- [ ] `internal/component/firewall/yang/ze-firewall-conf.yang` - the term's `source-address`/`destination-address` leaf-lists, which the consumer spec gives the shared member type

**Behavior to preserve:**
- Every behavior of the DNS source listed under Required Reading for `firewall-domain-group.md`, under its new names
- A firewall term naming a static group (consumers-1) lowers exactly as that spec says
- `firewall-irr`, `bgp-filter-irr` and the IRR owner: same bound value, same refusals, same tests
- The firewall's own tables, copp, policy routes and contributed tables are untouched by a sourced group they do not name

**Behavior to change:**
- `policy address-group` gains the `url` and `dns` member sources and `system address-group` defaults
- The owner stores each sourced group as a dataset, pointer and generation, and announces each change
- The firewall reads those, lowers a term naming a sourced group from them, and follows each notice
- `firewall domain-group`, its leaves, its commands, its key and its plugin are removed
- A leaf that does not read sourced groups refuses one

## Existing Mechanisms

Searched in the doors, `docs/architecture/` (irr-owner, firewall-irr, firewall-domain-group, core-design section 22) and `plan/learned/DESIGN-HISTORY.md`.

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|------------------------------------------------------------------|
| IRR owner and its stored read view | `docs/architecture/irr-owner.md` "Stored keys and notices", "What a consumer reads"; `internal/plugins/irr`; `internal/component/resolve/irr/store` (`consumer.go`, `notice.go`) | One owner fetches, schedules and stores datasets, pointers and a generation; consumers read them through read-only grants and pull on `irr/dataset-stored` | Extends its design to groups: the same key roles, write order, notice, generation-gap recovery and consumer contract, under the group's own keys and event. No interest key: the owner fetches every sourced group the config defines |
| IRR dataset codec and bound | `resolve/irr/store/dataset.go` `NewDataset`, `WriteTo`, `DecodeDataset`, `DatasetFamilyMax`; `pkg/zefs/keys.go` `IRRDatasetValueMax` | Binary prefix dataset with a SHA-256 digest, refused whole over 500,000 prefixes per family | Extends: the group codec in `internal/core/policygroup` takes the same layout with a group name and a source in place of AS-SET and server; the family bound moves to the core leaf and `DatasetFamilyMax` takes its value from it; the value bound is declared once in `pkg/zefs` for both keys |
| Firewall domain-group plugin | `internal/component/firewall/plugins/domain` | DNS source, cache, schedule, change log, restore, doctor, enricher, commands, and a direct `RegisterTables`/`ApplyAll` path | Replaced: its DNS machinery moves into the owner plugin under `policy address-group`; its direct firewall path is deleted, and the firewall reads the stored dataset instead |
| Provided sets and held-back tables | `firewall/registry.go` `dropTablesMissingAProvidedSet`; `firewall/config.go` `domainSetMatch`, `providedV6Twin`, `expandProvidedTermV6`; `provided_sets.go` | A rule naming a set another owner fills is held back until it arrives; the domain arm builds the IPv6 twin | Domain arm replaced: the firewall declares a sourced group's sets in its own parsed table (consumers-1's static-group lowering); a table naming a sourced group with nothing stored is held back by the firewall itself with the same WARN, report-bus issue and doctor code. The IRR arm is unchanged |
| Static group lowering in firewall terms | `internal/component/firewall/policy_group.go` (`TableSetCollector`, `ResolveAddressLeaf`, `LowerAddressLeafForFamily`) and `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` "Per-table policy-group sets" (`spec-address-group-consumers-1-forwarding` (closed)) | A term naming `@group` lowers to one named interval set per table and family | Extends: for a sourced group the elements come from the stored dataset instead of config, and are recomputed at each notice. Mixed static lists keep their anonymous 65,536 limit. Lists with any live source use the named union below. |
| `policy-address-group` reference source and the shared member type | `spec-policy-address-group` (closed in 8baed458a8) (Delivery, reference source, `internal/core/policygroup` resolution) | `@name` completion and commit checks; per-family resolution, an error for an unknown name | Extends: resolution of a sourced group takes its prefixes from a stored dataset and answers an error when none is stored; the source refuses a sourced group for a leaf that does not declare it reads them |
| Hub DNS resolver over RPC | `docs/architecture/firewall/firewall-domain-group.md` "One resolver, reached over an RPC" | The domain plugin resolves through `resolve-dns` | Extends unchanged: the owner sends `resolve:dns` |
| Show enricher registry | `firewall-domain-group.md` "The name beside the address" | The plugin attaches the DNS name to each address of `show firewall ruleset` | Extends: the owner declares the enricher under its own key, for DNS and URL sources |
| Config restore of filter inputs | `docs/architecture/storage-backends.md` Design decisions; IRR owner `live_restore.go`; domain `live_restore.go` | Restore stages saved filter inputs; the firewall switches complete rules and sets | Extends: the owner's datasets are filter inputs; restore follows the IRR owner's fence and rebase |
| Container `container-port-blocked` doctor check | `internal/plugins/container/network/policy.go` (`parseForwardChains`, `answerPortBlocked`) | Parses committed firewall forward chains locally with no engine call and does not judge destinations that name a set | Departs & extends (AC-28): queries the firewall's read-only applied destination view over the engine client when an accepting forward term names a sourced address group, evaluating concrete applied prefixes and reporting unapplied/indeterminate destinations explicitly |

## Design documents

The pages are DERIVED via `./le spec design documents spec plan/post-release/features/spec-firewall-remote-group.md`.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/hub-architecture.md` | Design decisions | shared policy and firewall contracts | "The three ordering decisions of 2026-12-13 govern configuration apply order" | agrees | Group lookup takes place before the affected configuration is applied. It does not order plugin launches. |
| `docs/architecture/hub-architecture.md` | Design decisions | shared policy and firewall contracts | "Start interfaces first, then configured SSH independently of BGP" | agrees | Management access starts before routing even when a routing reader uses a policy group. |
| `docs/architecture/hub-architecture.md` | Design decisions | shared policy and firewall contracts | "Start eligible routing protocols in ascending order" | agrees | Resolving a group adds no priority override to routing startup. |
| `docs/architecture/hub-architecture.md` | Design decisions | shared policy and firewall contracts | "Start configured SSH without waiting for VPP firewall programming" | agrees | Group validation does not put a VPP readiness check in the SSH path. |
| `docs/architecture/hub-architecture.md` | Design decisions | shared policy and firewall contracts | "Stagger eligible routing protocol starts by one second" | agrees | The group reader does not serialize independent protocol startups. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config/yang` | "Order BGP in the routing configuration apply sequence by" | agrees | Different subject; address-group storage and refresh add no ordering dependency to BGP apply priority. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Keep existing plugin failure handling" | agrees | Group validation changes neither plugin selection nor the outcome of startup failures. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Each plugin registers its own implied entry" | agrees | Superseded on 2026-12-14. Group resolution requires no additional plugin registration for failure handling. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | shared policy and firewall contracts | "All firewall tables referencing a dynamic policy group" | agrees | Stored feeds and packet learning use different source capabilities; narrowed on 2026-12-14 to one table per dynamic group, while `dns` and `url` groups remain usable across any number of tables. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | shared policy and firewall contracts | "Refresh the shared expiry of a learned address" | agrees | This consumer does not insert learned addresses. Looking up a group never refreshes a learned deadline. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/firewall` | "restrict each `dynamic` address group to at most one firewall table" | agrees | Applies to `dynamic` groups only; `dns` and `url` stored-feed groups remain shareable across multiple firewall tables, each table receiving its own lowered interval set per family. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/firewall` | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads" | agrees | Reconciling a sourced-group feed refresh updates chains and sourced sets in place without wiping any dynamic sets in the table. |
| `standards/rfc/short/rfc7950.md` | Compliance Checklist | `internal/component/config/yang` | "[RFC7950-8.1-3] [MUST] All leaf data values MUST match the type constraints for the leaf" | agrees | The new `url`, `dns`, interval, and `system address-group` leaves carry standard YANG 1.1 range, length, and pattern constraints enforced by the existing validator. |
| `standards/rfc/short/rfc4035.md` | Compliance Checklist | `internal/component/resolve` | "[RFC4035-4.9.2-1] [SHOULD NOT] A non-validating security-aware stub resolver SHOULD NOT set the CD bit" | agrees | The moved `dns` source queries through the hub stub resolver (`resolve:dns`) unchanged, keeping CD=0 and treating upstream SERVFAIL as a lookup failure that preserves the last answer. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/firewall` | "Static policy groups hold values without per-entry expiry." | agrees | DNS TTLs and URL refresh intervals govern the source. They never expire an adjacent static member. |
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Code that only works internal is broken." | agrees | The owner writes the daemon's store through state RPCs and emits a declared notice; the firewall reads through state RPCs. Each works with either side forked, and the firewall keeps the stored copy while the owner is stopped (AC-2, AC-13) |
| `docs/architecture/irr-owner.md` | Where it sits | `internal/component/resolve/irr/store` | "the two notices and its commands, so each works when either side" | agrees | The group seam has the same three routes: stored keys, one notice, the owner's commands |
| `docs/architecture/irr-owner.md` | What a consumer reads | `internal/component/resolve/irr/store` | "`ErrNotStored` is the only answer meaning the owner holds nothing for the" | agrees | The group reader keeps that contract: nothing stored refuses at verify and holds the table back at start; any other error keeps what is enforced and reports it |
| `docs/architecture/firewall/firewall-domain-group.md` | A group that never resolved is refused at commit | `internal/component/firewall/plugins/domain` | "So `OnConfigVerify` reads the cache" | agrees | The firewall's verify reads the stored pointer of each sourced group a term names, with no network I/O, and refuses one with nothing stored naming `update policy address-group <name>` (AC-12) |
| `docs/architecture/firewall/firewall-domain-group.md` | Two stores, because they are two shapes | `internal/component/firewall/plugins/domain` | "Each change log update stages the complete log in the same directory, syncs it, renames it into place and syncs the directory." | departs | Moves the bounded change log from a raw `<config-dir>/firewall-domain-group.dns.jsonl` file into the daemon's managed `statestore` (`meta/address-group/history/{group}` via SDK `StatePut`, bounded by `ValueMax` 64 KiB) so the owner plugin works identically internal and forked without a raw-disk path or a `fspersistence.go` exemption. |
| `docs/architecture/container/network.md` | The firewall policy and the port-blocked check | `internal/plugins/container/network` | "It runs in the plugin's process, internal and forked alike, and makes no engine call" | departs | Adds a read-only engine command query to the firewall's applied destination view when a forward accepting term names a sourced address group so `container-port-blocked` can judge live sourced destinations instead of treating every set destination as unjudged (AC-28); static-only configs still need no query. |
| `docs/architecture/firewall/firewall-domain-group.md` | Facts | `internal/component/firewall/plugins/domain` | "Two published address blocklists each answer a request with one HTTP validator and not the other: the Spamhaus DROP list (`drop/drop_v4.json`) sends `Last-Modified` and no `ETag`, and the FireHOL level 1 list on GitHub (`firehol_level1.netset`) sends `ETag` and no `Last-Modified`" | agrees | The fetch stores and sends whichever validator the server sent (AC-8) |
| `standards/rfc/short/rfc9111.md` | Compliance Checklist | the URL source's conditional GET | "[RFC9111-4.3.1-1] [MUST] MUST send the relevant entity tags (using If-Match, If-None-Match," | agrees | A stored entity tag is sent in `If-None-Match` (AC-8) |
| `standards/rfc/short/rfc9111.md` | Compliance Checklist | the URL source’s conditional GET | "[RFC9111-4.3.4-1] [MUST NOT] If none of the initial set contains at least one of the same strong validators" | agrees | AC-7 preserves stored data and response headers on mismatch. |
| `standards/rfc/short/rfc9111.md` | Compliance Checklist | the URL source's conditional GET | "[RFC9111-4.3.4-2] [MUST] For each stored response identified, the cache MUST update its header" | agrees | A 304 whose strong validator matches the stored one refreshes the stored header fields; one whose strong validator matches none updates nothing (RFC9111-4.3.4-1) and the owner fetches unconditionally (AC-7) |
| `standards/rfc/short/rfc9111.md` | Compliance Checklist | the URL source's conditional GET | "[RFC9111-4.3.1-2] [SHOULD] SHOULD send the Last-Modified value (using If-Modified-Since) if" | agrees | A stored `Last-Modified` is sent in `If-Modified-Since` (AC-8) |
| `standards/rfc/short/rfc9110.md` | Compliance Checklist | the URL source's conditional GET | "[RFC9110-13.1.2-2] [SHOULD] When a client desires to update one or more" | agrees | Same as RFC9111-4.3.1-1, for the one stored response a group keeps |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | A group programs nothing itself; the firewall lowers its sets on whichever plane the firewall's backend programs, and its existing verdict applies to them |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "by one verdict that is the same at each" | agrees | Different subject (data-plane mismatch). The G-4 refusal comes from the reference walk, the same verdict at commit, reload and validate |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | A sourced group's sets are named interval sets of the kind the VPP firewall verifier already judges; nothing here adds an annotation |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "Every data-plane selector names the plane it programs" | agrees | No selector is added |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "are BGP engine steps compiled into" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "use standard last-write-wins folding" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "Explicit next-hop addresses in" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "Every automatic filter-chain member Ze inserts" | agrees | Nothing is inserted into a filter chain |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "Ze always starts. The configuration of one service never makes" | agrees | A failed fetch or DNS query leaves stored membership available. A plugin startup failure retains its existing behavior. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "is superseded for the start: ze starts, that feature stays off" | agrees | Different subject (data-plane mismatch at start) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "The essential services, which are the interfaces, the firewall, the FIB" | agrees | The firewall starts with its whole configuration and nothing of it fails or is pruned: no service block and no start-time exclusion touches it. One table whose term names a group with no stored members waits for a data input that has not arrived, as an IRR or domain table on a cold store does today, is reported with its fix, and is programmed when the data lands, with no commit (AC-26, R-7) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "ze keeps only the management plane running" | agrees | Superseded on 2026-12-14. AC-13 tests the stored read independently of daemon startup. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "reaches the peers without the reactor lock" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "An incomplete BGP peer definition, an undecodable peer family" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "An accepted configuration commit retries every BGP neighbour" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "This was chosen over comma text such as the port leaves use" | agrees | A sourced group is one member, `@drop-list`, of the same leaf-lists |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "Table-0 MPLS ingress pushes flow through" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "may name them with no definition" | agrees | Same shape: whether a group is sourced reaches the policy source through the member-source registry its owner fills, never through names the engine or the policy component holds |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "A BGP prefix-list entry may name an address group" | agrees | Unchanged for written groups. A prefix-list entry does not read sourced groups, so one naming a sourced group is refused with the fix (AC-19) until its consumer spec makes it a reader |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "The pipe wins: a command path names the subject and stops" | agrees | `show policy address-group` is one subject; one group is `\| limit name <group>`, its members `\| get members` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "Every pipe operation has a generic implementation that works on any answer" | agrees | No pipe operation is replaced |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "reserve storage for its restart marker before it is needed" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | A group's row (scalars beside its member lists) renders by that rule |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "continues to confine" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "are declarative through configuration editing and" | agrees | Different subject; groups are configuration, and `update`/`clear` act on fetched data, not on configuration |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "they change the machine's state directly, in place of the Unix commands" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "Each operational subject owns one rich, logically nested data tree" | agrees | `show policy address-group` answers one tree: per group its source, counts, times, last outcome and next attempt by default, its members one level down |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "are standard pipe commands across subjects" | agrees | No path-baked `summary` or `detail` subcommand |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "fits the terminal horizontally" | agrees | Rendered by the shared renderer |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "Identity-keyed maps no longer exist" | agrees | Rows carry a `name` field; no map keyed by group name |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "Carry both fields with distinct meanings on all five commands" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "Uniform route payload shape and pipe lookup" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "declares one default selector" | agrees | `show policy address-group` declares `name` its default selector, declared with its pipe filters, so `show policy address-group drop-list` runs as `\| limit name drop-list` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "names a view that command registers" | agrees | The command registers no view named like a group; a group named like a view is reached with the full pipe |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "is refused by the dispatcher with a problem, a why and a fix" | agrees | `update` and `clear` declare a mandatory `name` leaf; a second word is refused by the dispatcher |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "the type of the key's value, and has its default key" | agrees | The `name` key's type is "a sourced group of the running config"; a value it refuses is refused with the fix naming the configured groups, never answered with no rows (AC-24) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "is a registered BGP address-family name only" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | `show firewall domain-group` is removed, not retired: pre-release, no alias is kept (R-9) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "A command may not register a view" | agrees | No view shares a name with a child command |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/firewall` | "Every engine operation names the message it carries or" | agrees | The notice is a declared send of the owner and a declared receive of the firewall; the state RPCs are existing operations |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/firewall` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | The firewall relies on it, and the generation gap still recovers a notice lost across a restart (AC-22) |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/firewall` | "a plugin that only an optional dependency edge loads" | agrees | The owner is loaded by its own written configuration (`policy address-group` with a source), never by a dependency edge: the firewall does not depend on it, it reads the store |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/firewall` | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Different subject |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/policy` | "The short form at the edge of the tree is a screen display only" | agrees | `address-group drop-list url ...` prints by the same rules |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/policy` | "A list the printer groups into one multi-entry block" | agrees | Different subject |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/policy` | "A validation hint whose line is the line that opens a context" | agrees | Different subject |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/policy` | "A deactivated list entry never shares its key with another entry of the same list" | agrees | `address-group` stays an ordinary keyed list |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/policy` | "refuses a config name the folder's store holds as a stored config" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "we should use/store the hash of the yang we pre-compiled" | agrees | The new YANG goes through the same generation |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | The shared check rejects inverted placeholders and nobody. Live sources guard empty results before complementing; narrowed on 2026-12-14 for `dynamic`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "refuse `invert yes` on `dynamic` address groups at commit, while keeping `invert yes` on `cidr`, `dns`, `url` and `country`" | agrees | This spec owns `dns` and `url`, both of which keep `invert yes`; the firewall lowers inversion at the interval level over the raw stored dataset while empty or unavailable sources never produce a universal match. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "A fresh download generates the built-in YANG cache on its first build" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "The interactive CLI and config editor follow shell key conventions" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "The client module MUST NOT define X's settings itself" | agrees | `url`, `dns`, the intervals and `system address-group` are the owner's settings, defined by the owner's module and augmented onto `policy address-group` and `system`; a build without the owner has none of them. The consumer extension is the consumer's own declaration about its own leaf |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "Standardize all BFD clients on the BGP form" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "The adoption offer is by identity (account and origin)" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "the one typing the same changes needs" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "The config editor's session verbs are verb first" | agrees | `show`, `update`, `clear policy address-group` are verb first |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "it is not a firewall, it is when there is a UDP/TCP connection to look at the source IP of the packet and use it against the list" | agrees | A service's lists read members from the commit, so a service leaf naming a sourced group is refused (AC-19) until its spec makes the service a reader; nothing here enforces a service list through the firewall |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "wireguard should allow this rule and merge it with the firewall if the firewall is compiled, if the firewall is not present, then it should not be provided" | agrees | The WireGuard lists stay their spec's; their leaves do not carry the reader extension here, so a sourced group there is refused with the fix |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "is Ze's one named list of addresses and prefixes" | agrees | A downloaded list and a DNS-fed list are member sources of `policy address-group`, referenced as `@name`; `firewall domain-group`, the named list of its own kind that existed beside it, is removed |
| `docs/architecture/cli/command-completion.md` | Design decisions | `internal/component/config/yang` | "completes its value from that declaration" | agrees | The `name` key of `show policy address-group` and the `name` leaf of `update`/`clear` complete from the owner's configured sourced groups, the registry the key's check reads |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/config/yang` | "starts each declared external program in query mode, never its run loop" | agrees | Offline, the G-4 refusal and the one-source rule run in the reference walk and the scoped group validator; the stored-copy refusal (AC-12) needs the daemon's store and is live only, as the IRR one is |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "it keeps the line intact and places an inline" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "Everything on the bus is a participant named by its configuration path" | agrees | The owner registers the notice it sends and the firewall the notice it receives; with nothing written, that registration is what runs |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "replaces the destinations its messages have by registration" | agrees | An operator `send > to` list on the owner replaces the notice's destinations as for any message |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "limits who may address a participant" | agrees | Unchanged for the firewall's `receive > from` |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "A send and a receive allow-list of message names" | agrees | The notice is one declared message name, filterable like any |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "compile into one filter per participant" | agrees | No second filter is added |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "The bus does not arbitrate between participants" | agrees | No role rule is added |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "One display shows every registered default beside what the operator wrote" | agrees | The notice's registered destinations show there like any |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "Keep allowing plaintext gNMI on loopback" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "goes to a destination peer on the direct rail" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "The dissemination role graph is compiled once per input generation" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config/yang` | "An API config session (REST, gRPC, gNMI) commits its recorded changes (delta against its starting configuration)" | agrees | Different subject; sourced address groups edit via standard config sessions without changing session delta/conflict semantics. |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/resolve/irr/store` | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | Both the `dns` source and the `url` fetcher resolve non-IP hostnames exclusively through the hub DNS resolver (`resolve:dns`, using configured/learned servers only) via a custom HTTP transport `DialContext` for URLs, never calling Go's `net.DefaultResolver` or reading `/etc/resolv.conf`. |
| `docs/architecture/storage-backends.md` | Design decisions | `pkg/zefs` | "Configuration restore uses the active saved filter records in an existing backup" | agrees | A group's stored dataset and pointer are saved filter records; a restore that needs one the backup lacks is refused before publication (AC-23) |
| `docs/architecture/storage-backends.md` | Design decisions | `pkg/zefs` | "stage the selected configuration with its filter inputs" | agrees | Live restore stages the datasets with the configuration, and the firewall switches its complete rules and sets once (AC-23) |
| `docs/architecture/storage-backends.md` | Design decisions | `pkg/zefs` | "Keep the BGP graceful-restart marker beside the database" | agrees | Different subject |
| `docs/architecture/fleet-config.md` | Design decisions | `pkg/zefs` | "installs it on the running listener at that reload" | agrees | Different subject |
| `docs/architecture/fleet-config.md` | Design decisions | `pkg/zefs` | "Allow first provisioning and later edits" | agrees | Different subject |
| `docs/architecture/fleet-alarms.md` | Design decisions | `pkg/zefs` | "After the configured offline grace period from declaration" | agrees | Different subject |
| `docs/architecture/firewall/firewall-domain-group.md` | Design decisions | `internal/component/firewall` | "Replace `firewall domain-group` with an address group" | agrees | AC-10 and AC-11 move the DNS behavior into the policy group and remove both old term leaves. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "A configured object whose name is the word of a child command" | agrees | The group name is selected through the pipe. No child command overrides a configured name. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "is an IP form and only an IP form" | agrees | No change to the BGP RIB command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "is pre-processing: it narrows the command's own data" | agrees | The standard pipe processes the group selection before the view. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "The BGP peers are their own subject, `show bgp peer`, singular as every command is" | agrees | Different subject; `show policy address-group` keeps singular subject naming and default selector. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "`show bgp peer` answers the peer rows themselves, a list, not the overview record" | agrees | Different subject; `show policy address-group` answers structured group rows carrying `name`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "`show bgp \| summary` answers the BGP summary as the summary command of the other NOSes does" | agrees | Different subject; BGP summary and peer view splits are unrelated to `show policy address-group`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "the state cell of each peer of `show bgp \| summary` takes the Junos `State\|#Active/Received/Accepted/Damped` form" | agrees | Different subject; `show bgp \| summary` state-cell formatting is unrelated to `show policy address-group`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | A list containing only empty definitions fails. A feed without stored data also fails verification even beside a prefix. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | A static group can explicitly match nobody. A failed download cannot replace it or a valid dataset. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "whose own address list is the literal `[ none ]` is accepted and blocks nobody" | agrees | A blocking term with literal `none` remains valid. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "a deny, drop or reject rule that names an address group holding `none` is accepted and blocks nobody" | agrees | A blocking term may name a group containing `cidr [ none ]`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "Every named definition a config references by `@name` lives under `policy`" | agrees | The policy registry supplies every named group. The firewall builds the kernel sets in each referring table. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "An address group names each source of its members by the form of its entries" | agrees | The owner registers `dns` and `url` alongside the foundation’s literal `cidr` source. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "A list may name a defined empty group alongside other members" | agrees | A placeholder beside a prefix contributes no members. Missing stored data for a configured source is a separate error. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point

| Entry | Format at entry |
|-------|-----------------|
| Config | `policy { address-group <name> { url <http-or-https-url>; refresh-interval <s>; retry-interval <s>; } }`, `policy { address-group <name> { dns [ ... ]; ttl-floor <s>; } }`, `system { address-group { refresh-interval <s>; retry-interval <s>; } }`; a firewall term naming `@<name>` |
| Timer | The owner's one schedule worker: a URL group at its refresh time or retry time, a DNS name and family at its TTL |
| Operator command | `update policy address-group <name>`, `clear policy address-group <name>`, `show policy address-group` |
| Notice | `address-group/dataset-stored`, received by the firewall |

### Transformation Path

Owner (`internal/plugins/addressgroup`, plugin `address-group`):

1. Load. The `policy` component keeps sole ownership of `policy/address-group` (including static `cidr` and empty placeholder groups). The `address-group` plugin registers source-specific nested autoload paths (`policy/address-group/url`, `policy/address-group/dns`, and `system/address-group`, or an explicit `ConfigNeed` autoload predicate matching only entries carrying a registered live source) and reads `policy` through `ConfigReads: ["policy"]`. A configuration holding only `cidr` or placeholder groups never auto-loads `address-group`. It registers its member sources, `url` and `dns`, in the core leaf's member-source registry from `init()`.
2. Validate the definition. Extend the foundation's scoped group validator to count the literal source and each registered source present. Refuse more than one, including `cidr [ none ]` with `dns` or `url` (C-1). Zero sources is a placeholder. The reference walk checks its uses. Run the same check at commit, reload, start and in `ze config validate`. At start exclude an invalid definition and propagate its cause to every dependent block under the foundation's start rules. Accept both `http://` and `https://` without warnings or an opt-in. Refuse other schemes and out-of-range intervals.
3. Start. `OnStarted` binds the state RPCs, reads every stored pointer and the DNS answers, and arms the schedule except for durable clear tombstones (reconcile withdrawal first and wait for explicit update): a URL group at its stored next refresh, due now when nothing is stored; a DNS name and family at its stored expiry (the domain plugin's `schedule.reset`, moved). No fetch runs before the stored copies were read.
4. Fetch (URL). Require an absolute HTTP or HTTPS URL with a host and no user information. Loopback and local-network targets are intentionally permitted for operator mirrors and test fixtures. Disable environment proxy resolution (`Proxy` nil on the HTTP transport) so environment variables cannot redirect or downgrade fetches. **No `/etc/resolv.conf` resolution:** configure the HTTP transport with a custom `DialContext` that dials IP literals directly and resolves non-IP URL hostnames exclusively through the owner plugin's existing `resolve:dns` hub RPC (using Ze's configured/learned resolvers), dialing the resolved IP address while preserving the original URL hostname for HTTP `Host` and TLS `ServerName` verification, and never falling back to Go's `net.DefaultResolver` or `/etc/resolv.conf`; when `resolve:dns` has no configured/learned servers or returns an error, fail the fetch cleanly and keep any last good dataset (or empty state) per the existing failure rules. For HTTPS verify the certificate chain and hostname with the system trust store. Disable redirects to prevent a downgrade or forwarding validators to another host. Disable automatic transparent decompression on the HTTP transport and reject unexpected `Content-Encoding` (or bound any decoded stream to the same cap) so a compressed response cannot bypass the byte limit as a decompression bomb. Use validators only with a usable dataset from this source. Run one GET under the worker's cancelable 30-second request context with separate dial (10 s), TLS handshake (10 s), and response header (10 s) timeouts inside that budget, carrying the stored entity tag in `If-None-Match` and the stored `Last-Modified` in `If-Modified-Since`, whichever exist (RFC9111-4.3.1-1, -4.3.1-2). Bound the decompressed body read at 64 MiB (reading up to 64 MiB + 1 byte to detect truncation); close the body on every path.
5. Classify. Only a complete 200 enters the parser. Reject partial responses, redirects, transport errors, timeouts, unexpected statuses, unexpected content encodings, and bodies reaching the 64 MiB decompressed cap. Follow RFC 9111 section 4.3.4 for a conditional 304. Require a matching strong validator if any strong validator is present. Otherwise require a matching weak validator. A validator-free 304 cannot identify a stored response that has a validator. On a match refresh the headers and validation time only. On mismatch preserve the stored response, record `revalidate-mismatch` and retry once without preconditions. A 304 to that unconditional GET fails without another immediate retry.
6. Parse. Line by line: blank lines and lines starting with `#` are skipped; the first field, up to whitespace or `;`, is the member; it passes the foundation's member rule (a prefix with no host bits, or a bare host as its /32 or /128). A line whose first field fails is skipped and counted. The members are split by family, deduplicated and sorted.
7. Bound. A family over the core leaf's family bound (500,000 raw prefixes) fails the fetch, naming both counts and the bound. For URL input, zero usable members fails the fetch. Nothing is ever shortened.
8. Resolve (DNS). Moved unchanged from the domain plugin: `resolve:dns` to the hub per name and family, the TTL floor, 64 addresses per name and family, NXDOMAIN empties that name only, a failure keeps the name's last answer; the group's members are the union of its names' addresses. Preserve `domain/cache.go` `enforceableLocked` on a single snapshot. Publish if any address exists or every configured name has a recorded answer for both families. Otherwise wait. A complete negative result publishes two empty sets with an empty raw family bitmap. A failure never supplies a missing answer.
   **Raw storage and single-point inversion:** Store **raw (uninverted)** prefixes together with a **raw family bitmap** (recording whether IPv4 and/or IPv6 were present in the validated raw result) in the binary dataset codec (`internal/core/policygroup`), matching `policygroup`'s contract where member-source resolvers return raw membership before inversion. Never invert before writing the dataset; this eliminates double inversion and prevents CIDR-decomposing inverted IPv6 hosts against the 500,000 cap. A complete DNS negative result has an empty raw family bitmap and remains nobody under `invert yes`. Unavailable or failed-empty URL data never publishes and cannot produce a complement. Keep the last valid same-identity generation on failure. Exercise raw storage, interval complement, full-family cover complement (`0.0.0.0/0` -> empty complement with IPv4 still marked present for Decision 3), DNS complete negative under `invert yes`, polarity-only edits and rollback in `TestInvertedStoredGroup`.
9. Store. On first enforceable result (including the last missing negative answer), or when the raw members or source identity change, discard results from superseded workers and write the raw dataset (`meta/address-group/data/{group}/{digest}`, carrying raw IPv4/IPv6 prefixes and the raw family bitmap), then the pointer (`meta/address-group/set/{group}`, carrying the dataset's digest and the source identity: the source kind and the exact URL or the sorted unique configured DNS names), raise the generation (`meta/address-group/generation`), emit `address-group/dataset-stored` (group, generation, digest, removed), then delete the replaced dataset only if its key differs from the current one. Polarity (`invert`) stays on the group definition rather than invalidating the raw stored dataset, so a polarity-only commit re-lowers the firewall cleanly without re-downloading or losing the last good copy, and rollback restores the previous polarity immediately. Persist the bounded per-group change log in `statestore` under `meta/address-group/history/{group}` (registered in `pkg/zefs`, `ValueMax` 64 KiB, replacing the raw `<config-dir>/firewall-domain-group.dns.jsonl` file and its `fspersistence.go` allowlist entry) via SDK `StatePut` so atomic durable publication works identically in-process and forked with no config-directory discovery. A reader that loses a dataset between reads rechecks the pointer and retries on a newer generation. A missing dataset behind an unchanged pointer is a read failure. Unchanged members from the same source update validation times and response headers only, raise nothing and emit nothing.
10. Schedule. Success: next refresh at the group's `refresh-interval`, else `system address-group refresh-interval`, else 3600 seconds. Failure: the last good copy stays stored and enforced; the next attempt is at `retry-interval` (group, else system, else 60 seconds), doubling with up to 20% jitter on each consecutive failure and never later than the refresh interval.

Consumer (`internal/component/firewall`):

    - **Interval-level inversion for firewall lowering:** When a referenced sourced group carries `invert yes`, the firewall computes the complement directly at the half-open address interval level (`SetFlagInterval` with `RawIntervals` boundary markers) over each family marked present in the dataset's raw family bitmap. Complementing N disjoint raw intervals yields at most N+1 disjoint intervals in nftables rather than CIDR-decomposing IPv6 host addresses into up to 128 prefixes each against the 500,000 cap. An inverted full-family cover (`0.0.0.0/0` or `::/0`) yields an empty interval set for that family while keeping that family marked present in the raw family bitmap (distinct from a missing family under Decision 3). Non-interval consumers calling `policygroup.Resolve` obtain raw membership from the member-source resolver and apply CIDR inversion once there.
    - For any mixed list with a live source, retain its complete expression, including literals, placeholders and all group dependencies. Build one private named interval set per table, term, field and applicable family. Keep the 128 written limit. Merge the sorted interval inputs (after applying per-group interval complement for any `invert yes` group), collapsing overlapping and adjacent intervals. Bound the resulting merged interval count at 500,000 per family, including literals. This extends the static 65,536 path only for live lists. Preserve empty family sets and the inet twin across family changes. Never omit a missing input.
    - At verify and refresh check every nonempty group's raw family bitmap for a compatible family before merging, even beside literals (Decision 3). At verify refuse a missing input, overflow or a nonempty union with no applicable family under the forwarding rules. At refresh recompute from one stable generation, retry if it moved, and replace both families together. On overflow, incompatible family or apply failure retain the previous rules, report the term, cause and fix and retry with backoff even without another notice. Advance the applied generation only after success. On cold start hold back affected tables if no usable union exists.
    - For the container port check in `internal/plugins/container/network`, pass the same resolved destination view from the firewall's applied generation to the check through a read-only firewall command (declare the caller and handler). Recheck on generation changes. With no view or an unavailable table report an indeterminate check with the group and fix. Never treat an unknown destination as a wildcard or proof of a blocked port (AC-28).
11. Parse. A term leaf naming `@g` where the delivered `policy` section gives `g` a registered member source is a sourced group. The firewall lowers it as consumers-1 lowers a written group (one named interval set per table and family, an IPv6 twin in an `inet` table) with the intervals built from `g`'s raw stored dataset (complemented at the interval level when `invert yes` is set) through the shared reader.
12. Verify. Live reloads (`OnConfigVerify`) run after `OnStarted`, when the SDK state client is already bound. For each sourced group a term names, the shared reader compares the pointer's source identity with the one the candidate config gives the group (the core leaf derives it from the group's node); a mismatch reads as nothing stored, so a changed URL, a changed set of DNS names or a group switched to another source never enforces the old source's members. `ErrNotStored` refuses the commit (`address group drop-list has no stored members yet; run 'update policy address-group drop-list', or commit the group alone first and let its first fetch finish`); any other read error refuses it naming the doctor code and the fix (`clear` then `update`). No network I/O.
13. Two-step startup (`OnConfigure` then `OnStarted`). Because the firewall declares `HoldsBoot: true` and downstream plugins depend on it during Stage 2, startup runs in two steps without calling state RPCs during Stage 2:
    - **Step A (`OnConfigure`):** Parse delivered `firewall`, `system/conntrack`, and read-only `policy` sections; validate static structure, backend selection, and group references; load the selected backend; register and apply every table that does not reference a sourced group (plus conntrack helper tables); and emit global-options sysctl defaults. Hold tables that reference any sourced group in a pending sourced-table list rather than calling `StateGet` during `OnConfigure`. Invalid firewall config or backend load still fails `OnConfigure` and holds boot as today.
    - **Step B (`OnStarted`):** Bind the SDK state RPC client under the firewall's read-only grant, read `meta/address-group/generation` and every pointer needed by pending sourced tables, lower and register those sourced tables, and reconcile via `ApplyAll`. Any table naming a sourced group with nothing stored (`ErrNotStored` or source-identity mismatch) remains held back by the firewall with the WARN `dropTablesMissingAProvidedSet` gives today, raised on the report bus and named by `ze doctor`, and is programmed when the first matching data notice arrives.
14. Follow. On a notice: a generation more than one past the last applied means a lost notice, so every pointer is read again; otherwise the named pointer is read. A pointer whose digest equals the enforced one needs no dataset read. A changed dataset re-lowers every table naming the group and applies them through `ApplyAll` in one reconcile. A read that fails with anything but `ErrNotStored` keeps what is enforced and reports it. No read runs under a lock the packet path or a commit holds.
    - Clear serializes updates for that group, cancels in-flight work and records a removal generation. After durable removal and notice the owner calls an internal firewall command with the group and generation, outside the store lock. The handler queues reconciliation even on a missed notice, then acknowledges only once the table withdrawal or absence of affected tables is confirmed. Duplicate requests are idempotent. On failure or a 30-second timeout report the storage and enforcement outcomes separately, retain pending withdrawal for retry, and never claim successful enforcement. A retry can repeat the barrier against the tombstone. Resume polling only on explicit update after clear.

Config engine (`internal/component/config/yang`, `internal/component/policy`):

15. Reference walk. A leaf of the shared member type naming `@g`: the walk hands the source whether the leaf carries the reader extension. The `policy-address-group` source answers a sourced `g` (a group whose node holds a registered member source) on a leaf without it with a refusal naming the group, the leaf, why (its members change without a commit, and this leaf reads only the commit) and the fix (name a group with `cidr` members, or remove the reference). The firewall term leaves carry the extension.

### Boundaries Crossed

| Boundary | How | Verified |
|----------|-----|----------|
| Owner → publisher | HTTP or HTTPS GET with context, timeout, body cap, conditional headers, and custom `DialContext` (IP literals direct; non-IP hostnames resolved via `resolve:dns`, preserving HTTP `Host` and TLS `ServerName`) | No (new) |
| Owner → hub resolver | `resolve:dns` send for both the `dns` member source and non-IP URL hostnames in the URL fetcher's custom `DialContext` (never `/etc/resolv.conf`) | Yes (`register.go` `firewallDomainSends`) |
| Owner → daemon store | SDK state RPCs under the owner's write grant | Precedent (`irr-owner.md` "Who may touch which key") |
| Owner → firewall | `address-group/dataset-stored` notice, declared send and receive | Precedent (`irr/dataset-stored`) |
| Owner → firewall → owner | Internal clear barrier command and correlated reply, declared through command dispatch in both process modes | AC-17 |
| Container → firewall | Read-only destination query keyed by term and applied generation | AC-2 |
| Firewall → daemon store | SDK `StateGet` under a read-only grant, through the shared reader | Precedent (`firewall/plugins/irr/stored.go`) |
| Config engine → policy source | the reference walk hands the leaf's reader extension; the source reads the member-source registry | No (new) |
| Operator → owner | `update`/`clear`/`show policy address-group` through the dispatcher | Precedent (domain commands) |
| Owner → `show firewall ruleset` | the show enricher registry | Yes (`firewall-domain-group.md` "The name beside the address") |

### Changed-Wire Census

**Search evidence:** `git grep -l -I "domain-group\|domain_group\|DomainGroup"` over `test internal cmd pkg docs etc`, 2026-12-11, excluding the plugin's own directory; positive control `internal/component/firewall/config.go` (found). Hits: `docs/architecture/firewall/firewall-domain-group.md`, `table-ownership-and-shutdown-flush.md`, `policyroute/policy-routing.md`, `docs/guide/command-catalogue.md`, `command-reference.md`, `firewall.md`, `policy-routing.md`; `internal/component/command/grammar/checker_test.go`; `internal/component/config/artifact/import_restore_rpc_test.go`; `internal/component/config/storage/cli/data_rpc_test.go`, `filter_restore_test.go`; `internal/component/firewall/config.go`, `config_domain_group_test.go`, `provided_sets.go`, `validate.go`, `validate_test.go`; `internal/component/plugin/all/testdata/wire-methods.snapshot`; `internal/component/resolve/dns/resolver_test.go`; `internal/le/arch/fspersistence/fspersistence.go`; `internal/le/doc/check/retired_selector.go`; `internal/le/site/testdata/published-configuration.md`, `published-yang-config-tree.json`; `internal/plugins/irr/register_test.go`; `internal/plugins/policyroute/sets.go`, `sets_test.go`; `internal/test/fixture/netfilter_fixture_domain_group*.go`, `plugin_fixture_07_irr_refusal_test.go`, `register_domain_group.go`, `storage_restore_filters.go`; `internal/test/mock/dns/zone.go`; `internal/test/runner/runner_validate_test.go`; `pkg/zefs/keys.go`; `test/firewall/firewall-cli-domain-group-show.ci`, `test/parse/firewall-vpp-domain-group-term-refused-at-commit.ci`, `test/plugin/dns-stub-lookup.ci`, `test/plugin/firewall-domain-group-clear.ci`, `test/plugin/firewall-domain-group-restart-keeps-answers.ci` and the two other domain-group `.ci` files. No shell or Python reader matched. The implementation re-runs the search and converts each hit in the same work (pre-release: no alias, no migration code; configs in the repository use the new form).

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Config node `policy address-group <name> url` and `dns` | writer | the operator; new `test/parse/address-group-source-*.ci`; converted domain-group `.ci` configs | this design | New |
| Config node `policy address-group <name> url` and `dns` | reader | the owner's config parse; the policy reference source through the member-source registry; the firewall's parse through the delivered `policy` section | this design | New |
| Config node `firewall domain-group` and the `source-domain-group`/`destination-domain-group` leaves | writer | the operator; the domain-group `.ci` files, fixtures and guide examples in the search above | grep | Removed; every repository user converted to `policy address-group ... dns` and `source-address @<name>` |
| Config node `firewall domain-group` and the `source-domain-group`/`destination-domain-group` leaves | reader | `firewall/plugins/domain/config.go`; `firewall/config.go` `domainSetMatch`; `firewall/provided_sets.go`; `firewall/validate.go`; `policyroute/sets.go` through `ProvidedSetOwner` | read and grep | Removed with the plugin; `provided_sets.go` keeps its IRR rows; `policyroute` refuses a sourced group through the reference walk instead |
| State keys `meta/address-group/data/{group}/{digest}`, `meta/address-group/set/{group}`, `meta/address-group/generation` | writer | the owner | this design | New |
| State keys `meta/address-group/data/{group}/{digest}`, `meta/address-group/set/{group}`, `meta/address-group/generation` | reader | the firewall through the shared reader; the owner; the owner's doctor check; config restore | this design | New |
| State key `meta/firewall/domain-group/{group}/{name}/{family}` | writer | `firewall/plugins/domain/cache.go` | `register.go` read | Renamed `meta/address-group/dns/{group}/{name}/{family}`, written by the owner; no conversion of stored values (pre-release; a box re-resolves) |
| State key `meta/firewall/domain-group/{group}/{name}/{family}` | reader | `firewall/plugins/domain/cache.go`, `doctor.go`, `restore_inputs.go`; `internal/test/fixture/storage_restore_filters.go` | grep | Renamed with the writer |
| Event `address-group/dataset-stored` | writer | the owner | this design | New |
| Event `address-group/dataset-stored` | reader | the firewall | this design | New |
| Commands `show`/`update`/`clear firewall domain-group` | writer | the operator; the domain-group `.ci` files; `docs/guide/command-reference.md` | grep | Removed; `show`/`update`/`clear policy address-group` replace them |
| Commands `show`/`update`/`clear firewall domain-group` | reader | `firewall/plugins/domain/command.go`; `wire-methods.snapshot`; `grammar/checker_test.go` | grep | Removed with the plugin; the snapshot and the checker test regenerated |
| HTTP request `If-None-Match` and `If-Modified-Since` | writer | the owner's fetch | RFC 9110 13.1.2, RFC 9111 4.3.1 | New |
| HTTP request `If-None-Match` and `If-Modified-Since` | reader | the publisher's HTTP server; the functional fixture server and the nginx interop peer | AC-8, explicit peer setup below | New |
| Change log `<config-dir>/firewall-domain-group.dns.jsonl` | writer | `firewall/plugins/domain/changelog.go` | `firewall-domain-group.md` "Two stores" | Replaced by bounded `statestore` key `meta/address-group/history/{group}` (`ValueMax` 64 KiB) written via SDK `StatePut` so forked plugins publish atomically without filesystem discovery |
| Change log `<config-dir>/firewall-domain-group.dns.jsonl` | reader | `show policy address-group \| get history`; `internal/le/arch/fspersistence/fspersistence.go` (its allowed-writer list) | grep | Reads `meta/address-group/history/{group}` via SDK `StateGet`; remove the raw-file exemption from `fspersistence.go` |
| Doctor and event codes `doctor-firewall-domain-group-*` | writer | `firewall/plugins/domain/register.go` `registerDomainDoctor`, `doctor.go`, `unsaved_issue.go`, `changelog_issue.go` | `register.go` read; the others named by `firewall-domain-group.md` source anchors | Renamed `doctor-address-group-*`, registered by the owner, widened to URL groups (stale, none, unreadable, unsaved, change log, fetch failure) |
| Doctor and event codes `doctor-firewall-domain-group-*` | reader | `ze doctor`, `show doctor`, `show warnings`; `firewall-domain-group.md`; `./le arch doctor-coverage check` | read | Renamed with the writer; pages and coverage follow |
| Metrics of the domain plugin (`domainMetrics`: addresses cached, data age, last refresh, refresh outcomes) | writer | `firewall/plugins/domain/domain.go` `setMetricsRegistry` | symbols read | Replaced by `ze_address_group_*` (Integration Checklist), registered by the owner |
| Metrics of the domain plugin (`domainMetrics`: addresses cached, data age, last refresh, refresh outcomes) | reader | Prometheus scrapes; `docs/guide/firewall.md` | grep | Renamed with the writer; no dashboard in the repository reads them |
| Enricher key `domain-group` on `show firewall ruleset` | writer | `firewall/plugins/domain/enrich.go`, declared in `runFirewallDomain` | `domain.go` `runFirewallDomain` read (its `Enrichers` declaration) | Renamed `address-group`, declared by the owner |
| Enricher key `domain-group` on `show firewall ruleset` | reader | the firewall's `show firewall ruleset` through `show.Enrich`; `test/firewall/firewall-cli-domain-group-show.ci` | `firewall-domain-group.md` "The name beside the address" | Renamed with the writer; the `.ci` converted |

### Integration Points
- `internal/core/policygroup`: the codec, the bound, the reader, the notice type, adapters to the foundation’s member-source registry
- `statestore.RegisterPluginKeys` (owner, write) and the read-only grant (firewall)
- `firewall.ApplyAll` from the firewall's own follow path
- The reference walk and the `policy-address-group` source (foundation)
- `show.Enrich` registry for `show firewall ruleset`
- `transaction.RegisterFilterRestoreConfigRoot`, `storage.RegisterRestoreInputSelector`, the restore table builder (moved from the domain plugin)

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers | Yes | The firewall alone programs; the owner only stores and announces |
| No unintended coupling | Yes | Owner and firewall share only `internal/core/policygroup`; the policy component names no source |
| No duplicated functionality | Yes | The seam reuses the IRR owner's design; the bound and the value bound are declared once |
| Zero-copy preserved where applicable | Yes | The dataset is encoded once with `WriteTo` and decoded once per change; the packet path is the kernel set |
| Registration over hardcoding | Yes | Member sources register into the core leaf; the reader extension is declared on the consumer's leaf; commands, enricher, doctor and keys register from the owner's `init()` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The `address-group` plugin can auto-load only on live member sources (`policy/address-group/url`, `policy/address-group/dns`, `system/address-group`) via nested `ConfigRoots` or a `ConfigNeed` autoload predicate while `policy` retains sole ownership of `policy/address-group` | The firewall owns `system/conntrack` under `system`, and `ConfigNeed` gates plugin autoload on concrete config paths | Register an explicit `ConfigNeed` predicate on `policy/address-group` inspecting for registered source leaves while reading `policy` via `ConfigReads` | read `registry.PluginsForConfigPaths` and test that a `cidr`-only config does NOT start `address-group`, while a `url` or `dns` group starts it with no firewall block | validated |
| A-2 | The firewall's runner can take a read-only grant on another plugin's keys and read them with `StateGet` | `firewall-irr` does exactly this for the IRR owner's keys (`irr-owner.md` "Who may touch which key") | The firewall reads through a sub-plugin of its own, as `firewall-irr` is | a unit test reading a stored dataset under the grant | validated |
| A-3 | The reference walk can hand the source an extension of the leaf | `ze:reference` is read from the leaf (`spec-policy-address-group.md` Key insights); the foundation supplies the effective extensions of the accepting type and leaf, including for external schemas | The extension is read by the source from the leaf's schema node it is given | a unit test over a fixture module, `TestReaderExtensionReachesSource` | validated |
| A-4 | The DNS source's behavior is independent of the firewall | `domain.go` reaches the firewall only in `applyTables`, `sets.go` and the enricher | Part of the domain code needs the firewall model and stays a firewall consumer concern | the move itself: the owner imports no firewall package (`./le arch tier check`) | validated |
| A-5 | A publisher serves a validator a conditional request can use | Facts row on `firewall-domain-group.md`, verified 2026-12-11: Spamhaus DROP sends `Last-Modified`, the FireHOL list `ETag` | A publisher with neither costs a full download each interval, which is still correct | the Facts row; the interop scenario against nginx | validated |
| A-6 | 500,000 prefixes per family encode within the value bound | `IRRDatasetValueMax` comment: 11,000,000 bytes for both families at that bound, inside the 16 MiB RPC message | A full list cannot be stored | `TestDatasetAtBoundFitsValueMax` | validated |
| A-7 | `ze config validate` runs the reference walk and in-process verifiers but no live `OnConfigVerify` | `docs/architecture/config/yang-config-design.md` offline validation | The G-4 refusal would differ offline | `test/parse/address-group-source-not-a-reader.ci` run through `ze config validate` | validated |
| A-8 | A consumer can read the stored dataset while the publisher is unavailable | The daemon owns the store and grants read access to the consumer | A missing publisher could leave the firewall without its stored members | AC-13 exercises the stored read without a live publisher | validated |
| A-9 | A source identity in the pointer is enough to tell a changed source | The IRR dataset key carries its server for the same reason (`irr-owner.md` "The dataset value") | The firewall would enforce an old source's members after a change | `TestReaderSourceMismatchIsNotStored`, AC-27 | validated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A list over the bound under-filters if shortened | `failed-oversize` outcome count | Refused whole, last good kept, both counts in the error (AC-4) |
| R-2 | The bound drifts between IRR and groups | two numbers in two packages | One declaration in the core leaf; `DatasetFamilyMax` reads it; AC-16 asserts the IRR value and refusal unchanged |
| R-3 | A group with two sources gives one group two freshness states | a commit accepted with `url` and `cidr` | Refused by the scoped group validator (C-1 (a)), offline too |
| R-4 | A URL is attacker-influenced input deciding what a firewall permits or drops | none at run time | HTTP and HTTPS (C-2), certificate verification for HTTPS, body cap, entry bound, every member through the member rule, a panic recovered per fetch (R-6); the guide says a permit rule sourced from a URL trusts whoever serves it |
| R-5 | Retrying too eagerly hammers the publisher; too slowly leaves the list stale | outcome counters, `next-attempt` in `show` | Retry interval doubling with jitter, capped at the refresh interval (AC-6) |
| R-6 | A panic parsing an untrusted list kills the owner | owner restarts | Recover in the worker so one fetch fails (`panic` outcome); `FailureRestart` as the domain plugin declares |
| R-7 | A table naming a group with nothing stored for its current source is not programmed at start | the held-back WARN, the report-bus issue, `ze doctor` | Reached by a first boot from a config file, a config validated offline (no store), a source changed offline, a `clear`, or a store loss; a commit cannot reach it (AC-12, AC-27). The other tables are programmed, the held-back one is reported under a doctor code with the update command and programmed when the first fetch lands, with no commit (AC-26). Holding the whole table follows the registry's rule for a provided set that has not arrived, an unfiltered port rather than a blackholed one (`dropTablesMissingAProvidedSet`) |
| R-8 | A refresh of a large group re-lowers every table naming it | apply time per notice | A pointer with an unchanged digest is never re-read; only tables naming the group are re-lowered; one reconcile per notice batch |
| R-9 | Removing `firewall domain-group` breaks operator configs | parse refusal of `domain-group` | Pre-release: no stable config exists; every repository user converted in the same work; the guide's migration note shows the new form |
| R-10 | A lost notice leaves the firewall on an old copy | generation gap | Generation-gap recovery (AC-22); a pass at `OnStarted` |
| R-11 | Live restore publishes a configuration without its datasets | restore refusal | The owner's restore inputs and fence follow the IRR owner's (AC-23) |
| R-12 | Sibling specs assume the domain plugin stays | their text | `spec-firewall-dnssec-membership-validation.md` (blocked) moves its target to the owner's DNS source; `spec-firewall-geoip-set.md` designs against the member-source registry; consumers-1 lands first (Depends); the release fix `spec-config-restore-filter-inputs.md` lands first and its restore inputs move with the code |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A sourced group's sets stale or missing (under- or over-filtering), or a firewall table held back. The firewall's own static configuration is untouched by a group it does not name |
| How is it reverted? | Per phase: the core leaf and keys, the owner, the firewall consumer, the domain removal are separate commits |
| Who else touches this path? | `spec-policy-address-group` (closed; the group, resolution), `spec-address-group-consumers-1-forwarding` (closed; static lowering in `internal/component/firewall/policy_group.go`), `spec-config-restore-filter-inputs.md` (restore of the domain inputs this moves), `spec-firewall-dnssec-membership-validation.md`, `spec-firewall-geoip-set.md`, `spec-firewall-dynamic-address-group.md` (no overlap), the IRR owner (the bound) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A committed URL group, then `update policy address-group drop-list` | → | owner fetch, store, notice; firewall follow | `test/plugin/address-group-url-update.ci` |
| A refresh changing the published list, owner forked | → | owner schedule, notice, firewall re-lower | `test/plugin/address-group-url-refresh-followed.ci` |
| A 304 from the server | → | owner classify, validators kept | `test/plugin/address-group-url-not-modified.ci` |
| A fetch failure | → | retry schedule, last good kept | `TestFetchFailureArmsRetry` |
| A daemon restart with stored datasets and the publisher down | → | firewall `OnStarted` read before any fetch | `test/plugin/address-group-restart-keeps-members.ci` |
| A commit naming a sourced group with nothing stored | → | firewall verify | `test/plugin/address-group-unfetched-refused.ci` |
| A policy-route leaf naming a sourced group, `ze config validate` | → | reference walk without the reader extension | `test/parse/address-group-source-not-a-reader.ci` |
| A group with `url` and `cidr` | → | scoped group validator | `test/parse/address-group-two-sources.ci` |
| A DNS-fed group named by a term | → | moved DNS source, store, firewall | `test/plugin/address-group-dns-update.ci` |
| `clear policy address-group drop-list` | → | owner clear, notice, firewall hold-back | `test/plugin/address-group-clear.ci` |
| Tab at `update policy address-group ` | → | owner name completion | `test/ui/address-group-source-completion.ci` |
| `show policy address-group drop-list` | → | default selector, owner show | `test/plugin/address-group-show.ci` |
| `show firewall ruleset` with a DNS-fed group | → | owner enricher | `test/firewall/firewall-cli-address-group-show.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `policy address-group drop-list url https://lists.example.net/drop.txt` committed; the list holds `192.0.2.0/24`, `198.51.100.7` and `2001:db8:bad::/48`; after its first fetch an `inet` table term `source-address @drop-list` with `drop` is committed | `show policy address-group drop-list` shows source `url`, 2 IPv4 and 1 IPv6 members and a `fetched-at`; the kernel table holds an IPv4 set {192.0.2.0/24, 198.51.100.7/32} and an IPv6 set {2001:db8:bad::/48}; a packet from 198.51.100.7 is dropped | Traffic from addresses outside the list passes the term: it matches members only |
| AC-2 | The publisher replaces `192.0.2.0/24` by `203.0.113.0/24`; the refresh interval passes (or `update` runs); run with the owner in process and forked | Without a commit the pointer moves, the generation rises, one notice is emitted, and the firewall's IPv4 set holds {198.51.100.7/32, 203.0.113.0/24}; a packet from 203.0.113.9 is dropped and one from 192.0.2.9 passes Repeat with a literal, empty standby and two feeds. Test 65,537 and 500,000 disjoint members, 500,001 refusing atomically, a covered prefix, family changes, unavailable data, recovery and container checks against the applied generation. | Members present in both copies stay in the set throughout; other tables are not re-lowered |
| AC-3 | A refresh meets a transport error, a timeout or a 5xx | The stored copy and the firewall sets are unchanged; the outcome is counted (`failed-transport`, `failed-status`); a WARN carries the doctor code; `show` gives the last outcome and `stale-since` | The last good members, which stay enforced |
| AC-4 | A list with one more IPv4 entry than the family bound (bound lowered in the test) | The fetch fails naming the IPv4 count and the bound; the previous copy stays stored and enforced; nothing is truncated | The previous members |
| AC-5 | A body that reaches the byte cap before the list ends | The fetch fails (`failed-truncated`); the previous copy stays | The previous members: a body cut short is an error, not a shorter list |
| AC-6 | Three consecutive failures, then a success | Attempts at the retry interval, then about twice, then about four times it, each within 20% jitter and never later than the refresh interval; after the success the next attempt is at the refresh interval | None beyond the schedule shown |
| AC-7 | A stored copy with `ETag` "a"; the server answers 304 with `ETag` "a" and a new `Last-Modified`; later it answers 304 with `ETag` "b" | First: nothing is parsed; only pointer metadata changes, with no dataset or generation change and no notice; the stored `Last-Modified` becomes the new one; `validated-at` moves; outcome `unchanged`. Second: retain the stored response and omit validators on one immediate GET; outcome `revalidate-mismatch` | The stored members, which stay enforced through both |
| AC-8 | A 200 with `ETag` only; another group's 200 with `Last-Modified` only; a third with both | The next request of the first carries `If-None-Match` with the tag byte for byte; of the second `If-Modified-Since` with the date byte for byte; of the third both | A request with no stored validator carries neither header |
| AC-9 | A group with its own `refresh-interval 600`; one without, under `system address-group refresh-interval 86400`; one with neither | Refreshes at 600 s, 86400 s and 3600 s | None |
| AC-10 | `policy address-group partners dns [ api.partner.example ]` named by a term; the DNS answer changes at its TTL | The owner resolves through the hub, stores the union of addresses, and the term's set follows the change without a commit; every behavior listed for `firewall-domain-group.md` holds under the new names (per-name and family schedule, `ttl-floor`, 64 addresses per name and family, NXDOMAIN empties only that name, a failure keeps the last answer, a start asks only for expired answers) | The other names' addresses, which are untouched by one name's change  Test missing answers, one positive, the final negative triggering first publication, restart and transition from complete empty to positive. |
| AC-11 | A config holding `firewall domain-group` or `source-domain-group` | Refused as unknown nodes with the fix naming `policy address-group <name> dns` and `source-address @<name>`; every repository config and test converted commits and enforces the same addresses as before | None: the surface is removed |
| AC-12 | A commit naming `@feed`, a sourced group with nothing stored | Refused at commit naming `feed` and `update policy address-group feed`; no table is held back by that commit | A sourced group that no leaf names commits, and its first fetch starts at once |
| AC-13 | A restart with stored datasets, the publisher unreachable; separately, a consumer reading the store with the publisher stopped in the fixture | Every table naming a sourced group is programmed from the stored copy before any fetch; with the owner stopped the firewall still programs the stored members | None: no member of a stored copy is dropped at start |
| AC-14 | A list with blank lines, `#` comments, `192.0.2.0/24 ; SBL1`, `10.0.0.1/8` and `not-an-address` | Blank and comment lines skipped silently; `192.0.2.0/24` taken; the two others skipped and counted; `show` gives `unparsed-lines 2` and the first offending line; a WARN names the count | The valid members |
| AC-15 | A 200 whose list yields zero usable members | The fetch fails (`failed-empty`); the previous copy stays | The previous members: an empty list is indistinguishable from a broken publisher |
| AC-16 | The IRR plugins after the bound moved | `DatasetFamilyMax` is 500,000, read from the core bound; `oversizedEntryError`'s words and every existing IRR test are unchanged | Every IRR behavior |
| AC-17 | `clear policy address-group drop-list` with members stored; a restart with the source down | The dataset, pointer and validators are removed, a notice is emitted, the firewall holds back the tables naming the group with the WARN naming `update policy address-group drop-list`; after the restart the members do not return; a commit naming it is refused until `update` repopulates it; unrelated groups are unchanged; a store or apply failure is reported, never answered as success | Test lost notice, timeout, apply error, retry and successful withdrawal in both process modes |
| AC-18 | Tab after `update policy address-group `, `clear policy address-group ` and `show policy address-group \| limit name `, after adding, renaming and removing sourced groups | The offered names are the running config's sourced groups, through the owner's registered completion; removed names disappear; no list is wired into core CLI code | Written-only groups are not offered: `update` and `clear` have nothing to fetch for them |
| AC-19 | A leaf that does not carry the reader extension (`policy route ... source-address`, both service lists (`allow-from` and `deny-from`, for DNS and URL sources with and without stored data), a prefix-list entry) names `@drop-list`; a firewall term names it | The first is refused at commit and by `ze config validate`, naming the group, the leaf, why (its members change without a commit and this leaf reads only the commit) and the fix (name a group with `cidr` members, or remove the reference); the firewall term is accepted and follows each refresh | Firewall term leaves, which carry the extension; written groups on every leaf |
| AC-20 | Each pair of `cidr`, `url`, `dns`, including `cidr [ none ]` beside either source | Refused at commit and by `ze config validate`, naming the group and both nodes, with the fix: split into two groups and name both in the leaf | A group with one source |
| AC-21 | Fetch the same fixture over `http://` and `https://`, then try FTP and a bad TLS certificate | Both allowed schemes fetch without a scheme warning or opt-in. Reject FTP at validation. Fail TLS verification without falling back to HTTP. | Preserve the previous valid copy on transport failure. |
| AC-22 | The firewall misses the notice of generation 7 and receives generation 8 | It reads every pointer again and enforces both groups' latest copies | None |
| AC-23 | A live restore of a backup holding a URL group and its dataset; another whose dataset is missing | The first stages the dataset with the configuration, and the firewall switches rules and sets once; the second is refused before publication naming the group | Groups the restore does not touch |
| AC-24 | `show policy address-group`; `show policy address-group drop-list`; `show policy address-group nosuch` | One tree: a row per sourced group with `name`, `source`, `members-ipv4`, `members-ipv6`, `fetched-at`, `validated-at`, `last-outcome`, `next-attempt`, `stale-since`, `unparsed-lines`; the second equals `\| limit name drop-list`; the third is refused with the fix listing the configured groups | Every sourced group in the first answer |
| AC-25 | `show firewall ruleset` with a DNS-fed group | Each address of the group's set carries the DNS name that supplied it, as today's domain enricher does; the owner finds the set by the group-to-set-name rule declared once in the core leaf, which the firewall's lowering calls too | Sets of other owners render unchanged |
| AC-26 | A first boot from a config file whose term names `@feed`, a sourced group never fetched (no verify runs at start, and `ze config validate` cannot see the store) | Ze starts; every table not naming `feed` is programmed; the table naming it is held back with the WARN, a report-bus issue and a `ze doctor` finding naming `update policy address-group feed`; when the owner's first fetch lands, the table is programmed with no commit and the finding clears | Every other table, programmed from the start |
| AC-27 | A commit that changes the `url` of `drop-list`, switches it to `dns`, or replaces a DNS name while a term names it; separately, a start whose config changed the `url` offline | The commit is refused: the new source has nothing stored; the fix names adding a group with the new source, running `update` on it, then moving the references (a source change is a new group, as a rename is); at the start, the table naming it is held back as in AC-26, never programmed with the old source's members | The same commit with no term naming the group, which is accepted and fetched at once |
| AC-28 | Container network port-exposure check (`internal/plugins/container/network`) when a firewall term uses a sourced destination group `@feed` (applied, updated to a new generation, and held-back/unavailable) | The container network check queries the firewall's read-only applied-generation destination view, reflects membership changes after a generation advance, and reports an indeterminate check naming the group and fix when the table is held back or the view is unavailable; it never treats an unknown destination as a wildcard or as proof of a blocked port | Static destination rules continue to evaluate unchanged |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Points a group at a published blocklist and drops it in a firewall term | commit group → owner fetch → store → commit term → firewall verify reads pointer → lower → kernel | `test/plugin/address-group-url-update.ci` |
| 2 | Leaves it running while the publisher changes the list | schedule → fetch → store → notice → firewall re-lower → kernel | `test/plugin/address-group-url-refresh-followed.ci` |
| 3 | Keeps filtering while the publisher is down | fetch fails → retry → stored copy enforced | `TestFetchFailureArmsRetry` |
| 4 | Reboots with the network down | restart → firewall reads stored copies → kernel | `test/plugin/address-group-restart-keeps-members.ci` |
| 5 | Moves a domain group to `policy` | commit `dns` group → owner resolves → firewall | `test/plugin/address-group-dns-update.ci` |
| 6 | Names a feed from a policy route by mistake | reference walk → refusal with the fix | `test/parse/address-group-source-not-a-reader.ci` |
| 7 | Clears a feed it stopped trusting | clear → notice → table held back with the fix | `test/plugin/address-group-clear.ci` |
| 8 | Checks how fresh each feed is | `show policy address-group` | `test/plugin/address-group-show.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestDatasetRoundTrip`, `TestDatasetRefusesOverFamilyBound`, `TestDatasetAtBoundFitsValueMax` | `internal/core/policygroup` | codec, AC-4, A-6 | |
| `TestReaderNotStoredVersusUnusable`, `TestReaderFollowsMovedPointer` | `internal/core/policygroup` | the consumer contract | |
| `TestResolveSourcedGroupFromDataset`, `TestResolveSourcedGroupNothingStoredIsError` | `internal/core/policygroup` | resolution of a sourced group | |
| `TestDatasetFamilyMaxReadsCoreBound` | `internal/component/resolve/irr/store` | AC-16 | |
| `TestParseListSkipsAndCounts`, `TestParseListFirstFieldOnly`, `TestParseListEmptyFails` | `internal/plugins/addressgroup` | AC-14, AC-15 | |
| `TestFetchSendsStoredValidators`, `TestNotModifiedRefreshesMatchingOnly`, `TestWeakAndMissingValidators`, `TestRejectPartialAndRedirect`, `TestSameDigestNewSource`, `TestNotModifiedMismatchFetchesUnconditionally`, `TestBodyAtCapFails` | `internal/plugins/addressgroup` | AC-5, AC-7, AC-8 | |
| `TestReaderSourceMismatchIsNotStored`, `TestSetNamesDeclaredOnce` | `internal/core/policygroup` | AC-27, AC-25 | |
| `TestFirewallFirstBootHoldsBackThenPrograms`, `TestFirewallTwoStepStartupOnConfigureThenOnStarted` | `internal/component/firewall` | AC-26, two-step startup (`HoldsBoot` + `OnStarted` state reads) | |
| `TestInvertedStoredGroup`, `TestIntervalComplementIPv6NoPrefixBlowup` | `internal/core/policygroup`, `internal/component/firewall` | raw storage, interval-level complement, full-family cover, DNS complete negative, polarity-only edit & rollback | |
| `TestContainerNetworkSourcedDestinationView` | `internal/plugins/container/network`, `internal/component/firewall` | AC-28 | |
| `TestFetchProxyDisabledAndDecompressedCap`, `TestFetchURLResolvesHostnameViaResolveDNSNotResolvConf` | `internal/plugins/addressgroup` | AC-5, transport hardening (no env proxy, sub-timeouts, decompressed 64 MiB cap), custom `DialContext` resolving non-IP URL hostnames through `resolve:dns` without reading `/etc/resolv.conf` while preserving HTTP `Host` and TLS `ServerName` | |
| `TestFetchFailureArmsRetry`, `TestRetryBackoffJitterCapped`, `TestIntervalPrecedence` | `internal/plugins/addressgroup` | AC-3, AC-6, AC-9 | |
| `TestStoreWriteOrder`, `TestUnchangedMembersEmitNoNotice` | `internal/plugins/addressgroup` | step 9 | |
| `TestOneSourcePerGroup` | `internal/plugins/addressgroup` | AC-20 | |
| `TestDNSSourceBehaviorsPreserved` (the domain plugin's tests, moved) | `internal/plugins/addressgroup` | AC-10 | |
| `TestFirewallLowersSourcedGroupFromDataset`, `TestFirewallVerifyRefusesNothingStored`, `TestFirewallFollowsNotice`, `TestFirewallGenerationGapReadsAll` | `internal/component/firewall` | AC-1, AC-2, AC-12, AC-22 | |
| `TestReaderExtensionReachesSource`, `TestSourcedGroupRefusedOnNonReaderLeaf` | `internal/component/config/yang`, `internal/component/policy` | AC-19, A-3 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `refresh-interval` | 60..604800 s | 604800 | 59 | 604801 |
| `retry-interval` | 10..86400 s | 86400 | 9 | 86401 |
| `ttl-floor` | 1..86400 s | 86400 | 0 | 86401 |
| members per family | 0..500000 | 500000 | N/A | 500001 (fetch fails) |
| response body | 0..64 MiB | 64 MiB minus one byte | N/A | reaching the cap fails |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `address-group-url-update` | `test/plugin/` | AC-1 | |
| `address-group-url-refresh-followed` | `test/plugin/` | AC-2, owner in process and forked | |
| `address-group-url-not-modified` | `test/plugin/` | AC-7, AC-8, against a fixture server built on Go's `http.ServeContent` | |
| `address-group-restart-keeps-members` | `test/plugin/` | AC-13 | |
| `address-group-unfetched-refused` | `test/plugin/` | AC-12 | |
| `address-group-dns-update` | `test/plugin/` | AC-10 (the domain-group update test, converted) | |
| `address-group-clear` | `test/plugin/` | AC-17 including barrier failures and retry | |
| `address-group-show` | `test/plugin/` | AC-24 | |
| `firewall-cli-address-group-show` | `test/firewall/` | AC-25 | |
| `address-group-url-schemes` | `test/plugin/` | AC-21 actual HTTP and HTTPS requests, silence and invalid certificate. | |
| `address-group-source-not-a-reader`, `address-group-two-sources`, `address-group-url-scheme-refused`, `firewall-domain-group-removed` | `test/parse/` | AC-19, AC-20, AC-21 (FTP / malformed URL scheme refused offline), AC-11 | |
| `address-group-container-destination-view` | `test/plugin/` | AC-28 container network destination view across generation updates and held-back tables | |
| `address-group-source-completion` | `test/ui/` | AC-18 | |

### Interop Tests
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `address-group-url-nginx` | `test/interop/scenarios/address-group-url-nginx/` | Configure nginx over trusted HTTPS with `etag on` and `if_modified_since exact`. Require both validators on the initial GET before testing refresh. Change size and modification time for the replacement | The conditional GET earns a 304 from another HTTP implementation, and a changed file a 200 that the firewall follows | |

## Subsystems changed

- `internal/plugins/container/network` - query applied destinations for the port check.
- `internal/plugins/addressgroup` - new owner plugin `address-group`: the `url` and `dns` member sources of `policy address-group` and the `system address-group` defaults (YANG augments), the fetch, the DNS schedule moved from the domain plugin, the per-group refresh and retry, the stored datasets, pointers and generation it writes, the `address-group/dataset-stored` notice, change log, live restore, doctor checks, metrics, and the `show`/`update`/`clear policy address-group` commands with name completion
- `internal/component/firewall/plugins/domain` - deleted: its DNS source moves into the owner plugin, and its `firewall domain-group` list and `source-domain-group`/`destination-domain-group` leaves are removed
- `internal/component/firewall` - the firewall is a consumer of sourced groups: it reads the stored dataset of each sourced group a term names, lowers the term's sets from it, refuses at verify a sourced group with nothing stored, and re-reads and applies on each notice; the domain-group match path (`domainSetMatch`, `DomainGroupSetNames`, the domain arm of `providedV6Twin`) is removed
- `internal/core/policygroup` - the shared names of the seam: the dataset codec and its per-family bound, the pointer and generation, the notice event type, the shared consumer reader, and the adapters for the member-source registry built by the foundation
- `internal/component/resolve/irr/store` - `DatasetFamilyMax` takes its value from the bound now declared in `internal/core/policygroup`, so one number bounds every stored prefix list
- `internal/component/policy` - the `policy-address-group` reference source refuses a sourced group named by a leaf whose consumer does not read sourced groups
- `internal/component/config/yang` - the extension a consumer leaf carries to declare that its consumer reads sourced groups, handed by the reference walk to the source
- `pkg/zefs` - the owner's key patterns (dataset, pointer, generation, DNS answers, bounded change-log history ring) replace `meta/firewall/domain-group/...`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | the owner's config augment (`url`, `dns`, `ttl-floor`, `refresh-interval`, `retry-interval`, `system address-group`) and its command module |
| YANG validation constraints | Yes | `url` pattern `https?://...` and length 1..2048; interval ranges above; `dns` pattern moved unchanged |
| YANG custom validators | Yes | the one-source rule, in the scoped group validator |
| CLI commands/flags | Yes | `show`, `update`, `clear policy address-group`, owned by the owner plugin |
| CLI grammar (keyword before value) | Yes | `name` leaf after the subject; `\| limit name` with its type |
| Editor autocomplete | Yes | registered completion of sourced group names |
| Functional test for new RPC/API | Yes | the `test/plugin/address-group-*.ci` files |
| Pipe completeness | Yes | `show` answers through the shared renderer and pipes |
| Env var registration | No | configuration only |
| Doctor check for runtime dependencies | Yes | the owner's post-config check over stored data (stale, none, unreadable) and runtime check (unsaved write), moved from the domain plugin and widened to URL groups; codes registered by the owner |
| Prometheus counters/metrics | Yes | `ze_address_group_refresh_outcomes_total{source,outcome}`, `ze_address_group_members{group,family}`, `ze_address_group_data_age_seconds{group}`, replacing the domain plugin's |
| BGP family surface | N-A | no BGP family |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature? | Yes | `docs/features/` entry for sourced address groups, its level from `./le feature report` |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`; `docs/guide/firewall.md` ("DNS-Sourced Address Groups" becomes sourced groups under `policy`) |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`, `docs/guide/command-catalogue.md` |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/process-protocol.md` (the notice in the event table) |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md` (owner added, `firewall-domain` removed) |
| 6 | Has a user guide page? | Yes | `docs/guide/route-policy.md` (`policy` gains sourced groups); `docs/guide/policy-routing.md` (the refusal) |
| 7 | Wire format changed? | No | no protocol wire |
| 8 | Plugin SDK/protocol changed? | No | existing state RPCs and events |
| 9 | RFC behavior implemented? | No | The standard library implements HTTP. Use the reference summaries to test the conditional requests. |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md` (the HTTP fixture server) |
| 11 | Affects daemon comparison? | Yes | `docs/guide/migrating-from-vyos.md`: VyOS `remote-group` and `domain-group` map to `policy address-group` |
| 12 | Internal architecture changed? | Yes | `docs/architecture/firewall/firewall-domain-group.md` becomes the owner's page (renamed with its sections, Facts kept, change-log store updated to `statestore`); `docs/architecture/container/network.md` updates `container-port-blocked` for the firewall destination query; `docs/architecture/irr-owner.md` names the group seam beside it; `table-ownership-and-shutdown-flush.md` and `policyroute/policy-routing.md` drop the domain owner |
| 13 | Route metadata keys? | No | - |
| 14 | Prometheus counters? | Yes | the owner's page |
| 15 | Registered inventory changed? | Yes | `docs/plugin-overview.md`, `docs/features/plugins.md`; generated inventories |
| 16 | Changed source referenced by doc anchors? | Yes | every `source:` anchor naming `firewall/plugins/domain/` |
| 17 | Existing docs show examples for this area? | Yes | the firewall guide's domain-group examples |

## Design presentation

### What changes

An address group can take its members from a URL or from DNS names instead of
writing them. Ze downloads the list (or resolves the names), keeps the last
good copy in its store, asks again on the group's own interval or the system
default, and asks with the validators the server sent, so an unchanged list
costs a 304. A failed download keeps the last good copy enforced and is retried
sooner, backing off; a list over 500,000 prefixes in a family is refused whole,
never cut. A firewall term names the group as `@name`, and its set follows each
refresh with no commit, whether the plugins run in the daemon or forked, and
even when the downloader is stopped. Any other place that names a group refuses
a downloaded one for now, saying why and what to do. `firewall domain-group`
becomes a DNS-fed `policy address-group`.

### Before and after

1. Before: a published blocklist reaches the firewall only by regenerating config. After: `policy { address-group drop-list { url https://lists.example.net/drop.txt; } }` and a term `source-address @drop-list` with `drop`; `show policy address-group drop-list` shows the members, when they were fetched and when they were last confirmed.
2. Before: `firewall { domain-group partners { domain-names [ api.partner.example ]; } }` and `source-domain-group partners`. After: `policy { address-group partners { dns [ api.partner.example ]; } }` and `source-address @partners`; the old form is refused with that fix.
3. After: `policy route web rule 1 from source-address @drop-list` is refused: "address group drop-list takes its members from a URL and they change without a commit, and a policy route reads members only from the commit. Fix: name a group with cidr members, or remove @drop-list".
4. After: the publisher is down for a day: the firewall keeps dropping the last good members; `show policy address-group` gives `last-outcome failed-transport`, `stale-since` and the next attempt.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| A URL source on the firewall's table-local `list set` (the 2026-09-02 placement) | A named address list of its own kind beside `policy address-group`, which the 2026-12-11 row forbids; and a set lives in one table while a group is named from any |
| The owner pushes each member snapshot to consumers in events | Up to 500,000 prefixes per family on every refresh to every consumer, byte-bounded chunks to reassemble, and no copy for a consumer that starts while the owner is stopped; the IRR owner's stored read view already answers all three |
| The firewall fetches the list itself, as `firewall-irr` once did | A second fetcher, cache and schedule for each consumer; the IRR owner replaced exactly that |
| Keep `firewall domain-group` beside the DNS source of `policy address-group` | Two named lists for one idea, and the domain plugin's direct `RegisterTables` path kept beside the seam (layering) |
| The reader extension replaced by a list of reader leaves in the policy component | A central list of consumers; an external plugin's leaf could never be on it |

### Documents departed from

| Document & section | Before | After | Why |
|---|---|---|---|
| `docs/architecture/container/network.md` — *The firewall policy and the port-blocked check* | `container-port-blocked` runs locally with no engine call and does not judge destinations that name a set. | When a forward accepting term names a sourced address group, `container-port-blocked` issues a read-only firewall command query for applied destinations, evaluates concrete applied prefixes, and reports unapplied or indeterminate destinations explicitly (AC-28). | Sourced group members change without a config commit, so reading only the committed firewall config cannot see whether a container's target address is covered. |
| `docs/architecture/firewall/firewall-domain-group.md` — *Two stores, because they are two shapes* | The bounded DNS change log lives on disk at `<config-dir>/firewall-domain-group.dns.jsonl` via staging, fsync, rename, and dir-fsync (requiring a `fspersistence.go` exemption). | The bounded change log for sourced groups lives in the daemon's managed `statestore` at `meta/address-group/history/{group}` via SDK `StatePut` (within `ValueMax` 64 KiB), retiring the raw-disk file and its `fspersistence.go` exemption. | Keeps the `address-group` owner plugin strictly identical internal and forked (`ai/doors/system.md`) with zero direct filesystem path assumptions. |

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Multiple sources | One per populated group. Name several groups in a list for OR. Different match fields use AND. | Decided 2026-12-12, decision 8 |
| C-2 | Download schemes | HTTP and HTTPS without warnings. Verify HTTPS. | Decided 2026-12-12, decision 9 |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** - the core leaf (codec, bound, reader, notice, registrations in the foundation’s member-source registry), the keys, the owner's registration with an empty worker, the firewall's read-only grant and notice subscription, the reader extension on the firewall term leaves; wiring tests red
2. **Phase: URL source** - fetch, classify, parse, bound, store, schedule (AC-1 to AC-9, AC-14, AC-15)
3. **Phase: firewall consumer** - lowering from the dataset, verify, start, follow, generation gap (AC-1, AC-2, AC-12, AC-13, AC-22, AC-26, AC-27)
4. **Phase: reference refusal and one-source rule** - AC-19, AC-20, AC-21
5. **Phase: DNS source moved** - the domain machinery into the owner, keys and change log renamed, the domain plugin, its YANG, its firewall arm and its commands deleted, every repository user converted (AC-10, AC-11, AC-25)
6. **Phase: commands, completion, restore, doctor, metrics** - AC-17, AC-18, AC-23, AC-24
7. **Phase: bound and HTTP fixtures** - AC-16 and conditional requests under AC-7 and AC-8.

Each phase edits the pages its change makes wrong before the next phase starts.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Seam | The owner calls no firewall package; the firewall fetches nothing; both work forked |
| Exact or refuse | No path shortens a list; every refusal names the problem, why and the fix |
| No layering | No `domain-group` name left in code, YANG, tests or docs |
| One bound | One declaration of the family bound and one of the value bound |
| Rule: goroutine lifecycle | One schedule worker in the owner; no goroutine per fetch or per notice |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Owner plugin | `test/plugin/address-group-*.ci` |
| Firewall consumer | `TestFirewallFollowsNotice`, `address-group-url-refresh-followed.ci` |
| Domain removal | `git grep -I domain-group` empty outside history records |
| Conditional requests | AC-7 and AC-8 against the fixture server |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | Every downloaded member through the member rule; 64 MiB decompressed body cap (no transparent decompression bomb); family bound (500,000 raw prefixes); HTTP and verified HTTPS; `ProxyFromEnvironment` disabled; redirects disabled |
| Resource exhaustion | One fetch at a time per group; one worker; retry backoff capped; separate dial/TLS/header sub-timeouts inside the 30 s budget; interval-level complement prevents IPv6 CIDR blowup |
| Fail-open & hold-back blast radius | Nothing stored refuses live commits; a failed fetch keeps the last good copy; an unusable stored value keeps what is enforced. **Honest blast-radius note:** at cold start or after `clear`, holding back an entire table because one term names an unpopulated sourced group leaves all other rules in that same table unprogrammed until the feed lands (matching `dropTablesMissingAProvidedSet`). Document in the operator guide that baseline safety/management rules should live in a separate table from sourced-group rules, and keep the WARN, report-bus issue, and `ze doctor` finding loud |
| Trust & mirror targets | Loopback and local-network URL targets are allowed by design for operator mirrors and test fixtures; the guide states that a permit rule keyed on a URL or DNS name trusts whoever serves it |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| An assumption fails | Back to DESIGN with the judge |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- A downloaded list and a DNS-fed list are the same thing to a consumer: a stored, digest-checked prefix list that changes without a commit. The IRR owner already built that read view; a group is one more owner of it.
- Pushing members to consumers is the wrong direction when a consumer must keep enforcing while the producer is down. A stored copy plus a notice is the shape that survives a forked or stopped producer.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Sourced members are member sources of `policy address-group` | a firewall set with a source | Ruling of 2026-12-11 |
| One owner plugin for URL and DNS sources | two plugins | Directive of 2026-09-02 |
| Stored read view and notice (the IRR owner's design) | member snapshots pushed in events | Survives a stopped or forked owner, no reassembly, cold start from store |
| The firewall reads and lowers sourced groups itself | a firewall sub-plugin registering provided sets | One lowering for written and sourced groups (consumers-1); the registry stays the firewall's |
| The family bound declared once in the core leaf | a second constant | One number bounds every stored prefix list |
| Leaves declare that they read sourced groups | a list of reader leaves | Registration; works for an external plugin's leaf |

## Known Limitations
- Only firewall terms read sourced groups after this spec. Policy routes, WireGuard `allowed-ips`, service lists and prefix-list entries refuse them until their own specs make them readers.
- A stored DNS answer under the old key is not converted: a box re-resolves its names once after the upgrade (pre-release).

## RFC Documentation

The RFC 9110 and 9111 summaries are references under the 2026-12-11 owner decision. Exercise the conditional requests and responses without changing conformance claims.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [x] Metadata table present, with a valid Status, Depends, Phase and Updated
- [x] No code snippets
- [x] Subsystems changed names directories, not files
- [x] AC-N rows carry testable assertions and permitted survivors
- [x] Every assumption has a Basis and a validation method; every failure mode is a risk row

### Goal Gates (MUST pass)
- [x] AC-1..AC-28 all demonstrated
- [x] Every user story has a working path and a passing test
- [x] Wiring Test table complete: every row a concrete test name, none deferred
- [x] The scoped package tests of each changed package (`./le test unit pkg path <dir>/`), the named `.ci` files through their suites, and the `address-group-url-nginx` interop scenario, run by the main thread
- [x] Feature code integrated (`internal/*`), not library-only
- [x] Integration and Documentation checklists answered with evidence
- [x] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [x] Tests written
- [x] Tests FAIL (revert-red walks recorded in Closure)
- [x] Tests PASS (scoped unit, functional `.ci`, UI, web, QEMU, and Docker nginx interop all green)
- [x] Boundary tests for all numeric inputs
- [x] Functional `.ci` tests for end-to-end behavior
- [x] Interop tests for protocol features (`address-group-url-nginx`)

### Closure
- [x] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [x] `/ze-review` gate clean
- [x] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only

## Work Inherited From a Deferral Row

<!-- The deferral directory was deleted on 2026-09-05. A row that named this spec as
     its destination is reproduced here, so the item and the reasoning behind it
     survive the directory. Each row is outstanding work this spec owns. -->

### From `firewall-domain-group.md`, 2026-09-02

Deferred by spec-firewall-domain-group.

The shared sourced-group substrate: disk cache, keeping the last good answer when a source fails, set programming, and the show/update/clear command shape

Owned here: the owner plugin's store and schedule (AC-3, AC-13), the firewall's lowering from the stored copy (AC-1, AC-2), and `show`/`update`/`clear policy address-group` (AC-17, AC-24).

### From `firewall-domain-group.md`, 2026-09-02

Deferred by spec-firewall-domain-group.

A registration path for dynamic CLI value completion, so a plugin's configured names complete without hand-wiring

Owned here: AC-18.

---

## Implementation Summary

### What Was Implemented
- **Core seam (`internal/core/policygroup`, `pkg/zefs`, `internal/component/resolve/irr/store`):** Added v1 binary dataset codec with raw family bitmap and shared `DatasetFamilyMax = 500_000` (imported by `internal/component/resolve/irr/store/dataset.go`), half-open interval merge/complement (`interval.go`), pointer/generation/notice/consumer `StateReader` (`pointer.go`, `notice.go`, `consumer.go`), single-source `SetNames` rule (`setname.go`), `SourceIdentity` registry (`source.go`), and `zefs` keys `KeyAddressGroupDataset`, `KeyAddressGroupSet`, `KeyAddressGroupGeneration`, `KeyAddressGroupDNS`, `KeyAddressGroupHistory` (`ValueMax` 64 KiB) replacing `meta/firewall/domain-group/*`.
- **YANG & Policy G-4 (`internal/component/config/yang`, `internal/component/policy`, `internal/component/plugin/registry`, `internal/component/config`):** Added `ze:sourced-address-group-reader` YANG extension, wired `ReferenceContext.ReadsSourcedAddressGroups`, refused sourced groups on non-reader leaves offline and at commit (AC-19), enforced one member source per populated group (AC-20), added `registry.AnyValue` live-source autoload predicate so `cidr`-only configs never load `address-group` (A-1), and added retired config migration hints for `firewall domain-group` and `source-domain-group`/`destination-domain-group` (AC-11).
- **Owner plugin (`internal/plugins/addressgroup`):** Built the unified `address-group` edge plugin owning `url` and `dns` sources (`ze-address-group-conf.yang`, `ze-address-group-cmd.yang`), HTTP/HTTPS conditional fetch (`ETag`/`Last-Modified`, RFC 9111 §4.3.4 matching & mismatch fallback, custom `DialContext` via hub `resolve:dns` with zero `/etc/resolv.conf`, `Proxy: nil`, redirects disabled, 64 MiB decompressed cap, sub-timeouts), unified single-worker schedule with exponential jitter backoff, moved DNS resolver/cache/schedule, `statestore` bounded change history (`meta/address-group/history/{group}`), synchronous firewall clear-barrier, live filter-input restore, `show firewall ruleset` DNS provenance enricher, doctor checks, Prometheus metrics, and `show`/`update`/`clear policy address-group` (`ze-addressgroup:*`) with dynamic tab completion.
- **Firewall consumer & Container view (`internal/component/firewall`, `internal/plugins/firewall/nft`, `internal/plugins/container/network`):** Implemented two-step startup (`OnConfigure` + `OnStarted` state reads), live verify against stored datasets, notice & generation-gap follow, interval-level complement for `invert yes`, mixed live-list lowering up to 500,000 intervals per family, synchronous clear-barrier (`request firewall address-group clear-barrier`), staged live filter-restore, read-only applied destination view (`show firewall applied-destinations`) queried by `container/network`'s `container-port-blocked` doctor check (AC-28), and deleted `internal/component/firewall/plugins/domain/` cleanly in Commit 1 (`037280e58f`).
- **Fixtures, Functional `.ci` Tests, Live Docker Nginx Interop, & Docs:** Added 18 promoted `.ci` tests (`test/parse/`, `test/plugin/`, `test/firewall/`, `test/ui/`), 5 Go fixture files in `internal/test/fixture/`, the live Docker HTTPS nginx interop scenario (`test/interop/scenarios/address-group-url-nginx/`, `test/interop/Dockerfile.nginx`, `internal/le/interoplab/bgp/*address_group_url_nginx*`), updated all 17 Documentation Checklist areas plus `website/changes/fragments/firewall-remote-address-group.md`, and retired `docs/architecture/firewall/firewall-domain-group.md` and the 5 old `*domain-group*.ci` files with independent `ze-test-judge` approvals.

### Bugs Found/Fixed
- **Daemon-wrapped `rpc.ConfigSection` JSON in `addressgroup/config.go`:** `parseOwnerConfig` originally read root keys directly without unwrapping daemon-delivered `{"policy": ...}` / `{"system": {"address-group": ...}}` envelopes. Fixed via `configvalue.Section(...)` with fallback; covered by `TestParseOwnerConfigUnwrapsDaemonConfigSections` in `internal/plugins/addressgroup/config_test.go`.
- **Standalone (no-BGP) SSH sessions missing `WithArgCompletion` in `cmd/ze/hub/service_ssh.go`:** `standaloneSSHSessionFactory` omitted `APIServer` in `infra.HookParams`, preventing interactive SSH Tab completion of runtime arguments (`update policy address-group <Tab>`) on no-BGP daemons. Fixed by passing `APIServer` into `buildSessionModelFactory` while keeping generic monitors disabled; covered by `TestStandaloneSSHCompletesRuntimeArguments` in `cmd/ze/hub/ssh_standalone_view_test.go` and `test/ui/address-group-source-completion.ci`.
- **Live filter-input restore omitting `ConfigReads` in `internal/component/plugin/server/restore_reload.go`:** `serverFilterRestore.operations` built only `[root]` instead of `registry.ConfigSectionRootsOf(owner)`, causing `firewall` verify during `restore-filter-inputs` to miss `policy/address-group` (`data-restore-config-filter-inputs-live.ci`). Fixed to deliver `ConfigSectionRootsOf(owner)` while preserving the primary-root clear fallback; covered by `TestFilterRestoreOperationsIncludeConfigReads` in `internal/component/plugin/server/restore_reload_test.go` and QEMU `test/plugin/data-restore-config-filter-inputs-live.ci`.
- **Wall-clock timer in `addressgroup/owner.go:330`:** `time.Until(due)` hung synthetic-clock restore fencing tests; replaced with `due.Sub(o.clock())`.
- **Addressgroup parity defects caught by `ze-test-judge`:** Added string-typed integer parsing in `parseUint32Range`, fixed `historyStore` `ClearIssue` on lost ack, dropped `omitempty` on empty `changeRecord.Old`/`New`, and made `refreshGroupNow` refuse empty DNS name lists; covered by 38 parity unit tests in `internal/plugins/addressgroup/`.
- **Wire-method prefix & YANG help shape caught by `doc check all`:** Renamed `ze-address-group:*` to `ze-addressgroup:*` (owned by `internal/plugins/addressgroup`) and gave `request firewall` / `request firewall address-group` distinct `description` vs `ze:help` in `ze-firewall-cmd.yang`; verified by `./le --name spec6 doc yang-contract command-contract` and `help-shape` (0 problems).

### Documentation Updates
- Updated `docs/architecture/address-group-owner.md` (with source anchors for all core, plugin, firewall, container, and 20 functional test files; linked from `docs/architecture/README.md`), `docs/architecture/firewall/{README,backend-command-dispatch,table-ownership-and-shutdown-flush}.md`, `docs/architecture/irr-owner.md`, `docs/architecture/container/network.md`, `docs/architecture/api/process-protocol.md`, `docs/architecture/policyroute/policy-routing.md`, `docs/architecture/plugin/plugin-system.md`, `docs/architecture/config/yang-config-design.md`, `docs/architecture/testing/interop.md`, `docs/DESIGN.md`, `docs/guide/{firewall,route-policy,policy-routing,migrating-from-vyos,configuration,command-reference,command-catalogue,plugins}.md`, `docs/functional-tests.md`, `docs/features/plugins.md`, `docs/plugin-overview.md`, `features/{firewall,policy-address-group}.md`, and added `website/changes/fragments/firewall-remote-address-group.md`. Removed `docs/architecture/firewall/firewall-domain-group.md`.
- `./le --name spec6 doc yang-contract command-contract`: 573 YANG commands, 0 problems; `./le --name spec6 doc yang-contract help-shape`: 0 broken rules; `./le --name spec6 doc check all` confirmed 0 documentation drift, 3189 digest anchors resolved, documentation coverage baseline passed, and all Spec 6 hierarchy/anchor findings resolved (remaining findings in `doc check all` are pre-existing unrelated BGP/editor/host symbols and `firewall-domain-group.md` pending removal on Commit A).

### Deviations from Plan
- **Change-log storage moved from raw disk file to `statestore` (`meta/address-group/history/{group}`, `ValueMax` 64 KiB):** Approved as `departs` row in the spec (2026-12-14 Design decision in `docs/architecture/address-group-owner.md`) so the `address-group` plugin works identically internal and forked without a `fspersistence.go` exemption.
- **Two commits before closure removal:** Phases 1–4 landed in Intermediate Commit 1 (`037280e58f`) and Phase 5 (fixtures, functional `.ci` tests, live Docker nginx interop, docs, news fragment, retired file removals, and bugs found during live verification) lands in Commit A.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `parseOwnerConfig` assumed unwrapped config section maps as unit tests constructed them | Live daemon delivers `rpc.ConfigSection.Data` wrapped under its root (`{"policy": ...}`) | Live SSH `ui/address-group-source-completion` test returned empty `[]` | Unwrapped via `configvalue.Section(...)` + added `TestParseOwnerConfigUnwrapsDaemonConfigSections` |
| approach | `standaloneSSHSessionFactory` omitted `APIServer` for no-BGP daemons | No-BGP SSH sessions need `WithArgCompletion` for live plugin argument completion | `ui/address-group-source-completion` Tab returned only `name` | Wired `APIServer` in `standaloneSSHSessionFactory` + added `TestStandaloneSSHCompletesRuntimeArguments` |
| approach | `serverFilterRestore.operations` delivered only `[root]` to each restore owner | After migrating `firewall domain-group` to `policy address-group`, `firewall` verify during live restore needs its `ConfigReads` (`policy`) | QEMU `test/plugin/data-restore-config-filter-inputs-live.ci` failed verify with `no address group restore is defined` | Delivered `registry.ConfigSectionRootsOf(owner)` + added `TestFilterRestoreOperationsIncludeConfigReads` |
| approach | Initial `addressGroupUpdate` printed `show` JSON without checking directional history entries | `firewall-domain-group-update.ci` verified arrival (`old=[]`) and transition (`old=[first] -> new=[second]`) records | Independent `ze-test-judge` refused `plugin.firewall-domain-group-update` | Added `assertAddressGroupDNSHistory` + `OK: history recorded arrival and transition`, verified in QEMU, re-judged APPROVED |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| URL-sourced `policy address-group` (`url`, `refresh-interval`, `retry-interval`, `system address-group`) | Done | `internal/plugins/addressgroup/yang/ze-address-group-conf.yang`, `fetch.go`, `owner.go`, `schedule.go` | HTTP + verified HTTPS, conditional GET, 64 MiB cap, 500k bound |
| DNS-sourced `policy address-group` (`dns`, `ttl-floor`) moved from `firewall-domain` | Done | `internal/plugins/addressgroup/dns.go`, `dns_cache.go`, `dns_schedule.go`, `changelog.go` | Full parity + `statestore` change history |
| Removal of `firewall domain-group` & `internal/component/firewall/plugins/domain/` | Done | Commit `037280e58f` + Commit A `remove-list` | Retired migration hints in `internal/component/config/retired.go` |
| Shared stored dataset seam & single family bound (500,000) | Done | `internal/core/policygroup/`, `pkg/zefs/keys.go`, `internal/component/resolve/irr/store/dataset.go` | IRR `DatasetFamilyMax` reads core bound |
| Firewall consumer two-step startup, live follow, generation-gap recovery, interval-level inversion, clear barrier | Done | `internal/component/firewall/{engine,sourced_group,sourced_reader,sourced_restore,applied_destinations}.go` | Internal and forked parity verified in QEMU |
| Non-reader leaf refusal (`ze:sourced-address-group-reader`) & one-source rule | Done | `internal/component/config/yang/`, `internal/component/policy/address_group.go` | Verified offline (`ze config validate`) and at commit |
| Container `port-blocked` applied destination view | Done | `internal/component/firewall/applied_destinations.go`, `internal/plugins/container/network/policy.go` | Verified in `test/plugin/address-group-container-destination-view.ci` |
| Live nginx HTTPS interop scenario | Done | `test/interop/scenarios/address-group-url-nginx/`, `internal/le/interoplab/bgp/*address_group_url_nginx*` | Verified live (`1 passed, 0 failed`) |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `test/plugin/address-group-url-update.ci` (QEMU PASS), `TestFirewallLowersSourcedGroupFromDataset` | URL fetch, persist, `pg4_`/`pg6_` nft sets, `show` |
| AC-2 | Done | `test/plugin/address-group-url-refresh-followed.ci` (QEMU PASS internal+forked), `TestFirewallFollowsNotice`, `TestMixedLiveListScaling` | Live follow + 65,537/500,000/500,001 & family changes |
| AC-3 | Done | `TestFetchFailureArmsRetry`, `TestDoctorAddressGroupData`, `test/plugin/address-group-show.ci` (QEMU PASS) | Last good kept, outcome counted, `stale-since`, WARN |
| AC-4 | Done | `TestDatasetRefusesOverFamilyBound`, `TestParseListOverBoundFails` | Refuses >500,000 naming counts & bound, keeps previous |
| AC-5 | Done | `TestBodyAtCapFails`, `TestFetchProxyDisabledAndDecompressedCap` | 64 MiB decompressed cap, `failed-truncated` |
| AC-6 | Done | `TestRetryBackoffJitterCapped` | Exponential backoff with +-20% jitter capped at refresh |
| AC-7 | Done | `test/plugin/address-group-url-not-modified.ci` (QEMU PASS), `TestNotModifiedRefreshesMatchingOnly`, `TestNotModifiedMismatchFetchesUnconditionally` | 304 match updates metadata; mismatch retries unconditional |
| AC-8 | Done | `test/plugin/address-group-url-not-modified.ci` (QEMU PASS), `TestFetchSendsStoredValidators`, `address-group-url-nginx` (Docker PASS) | ETag-only, Last-Modified-only, both, and absent on first GET |
| AC-9 | Done | `TestIntervalPrecedence` | Group > system > 3600 s default |
| AC-10 | Done | `test/plugin/address-group-dns-update.ci` (QEMU PASS), `test/plugin/address-group-restart-keeps-answers.ci` (QEMU PASS), 38 DNS parity unit tests | Full DNS semantics + `statestore` history arrival/transition |
| AC-11 | Done | `test/parse/firewall-domain-group-removed.ci` (PASS), `test/parse/firewall-vpp-sourced-address-group-term-refused-at-commit.ci` (PASS), `TestDomainGroupKeywordsAreRetiredNotSilent` | `domain/` deleted; retired keywords give migration fix |
| AC-12 | Done | `test/plugin/address-group-unfetched-refused.ci` (QEMU PASS), `TestFirewallVerifyRefusesNothingStored` | Unfetched `@feed` refused at commit; unreferenced group commits |
| AC-13 | Done | `test/plugin/address-group-restart-keeps-members.ci` (QEMU PASS), `TestFirewallTwoStepStartupOnConfigureThenOnStarted` | Restart programs stored members offline before any fetch |
| AC-14 | Done | `TestParseListSkipsAndCounts`, `TestParseListFirstFieldOnly`, `test/plugin/address-group-show.ci` (QEMU PASS) | Comments/blanks skipped, bad lines counted & warned |
| AC-15 | Done | `TestParseListEmptyFails` | Zero usable URL members fails (`failed-empty`), keeps previous |
| AC-16 | Done | `TestDatasetFamilyMaxReadsCoreBound`, `./internal/plugins/irr` + `./internal/component/resolve/irr/store` PASS | IRR `DatasetFamilyMax == 500_000` from core bound |
| AC-17 | Done | `test/plugin/address-group-clear.ci` (QEMU PASS), `TestFirewallClearBarrier`, `TestClearGroupBarrierFailureAndRetry` | Durable tombstone, pause, barrier confirmation, resume on update |
| AC-18 | Done | `test/ui/address-group-source-completion.ci` (PASS), `TestStandaloneSSHCompletesRuntimeArguments` | Dynamic Tab completion on `update`/`clear`/`show | limit name` across SIGHUP reload |
| AC-19 | Done | `test/parse/address-group-source-not-a-reader.ci` (PASS + revert-red RED), `TestSourcedGroupRefusedOnNonReaderLeaf` | Non-reader leaves refused offline & at commit; firewall terms accepted |
| AC-20 | Done | `test/parse/address-group-two-sources.ci` (PASS), `TestOneSourcePerGroup` | Every source pair including `cidr [ none ]` refused |
| AC-21 | Done | `test/plugin/address-group-url-schemes.ci` (QEMU PASS), `test/parse/address-group-url-scheme-refused.ci` (PASS) | HTTP & verified HTTPS silent; FTP refused; bad TLS fails without HTTP fallback |
| AC-22 | Done | `TestFirewallGenerationGapReadsAll` | Missed generation triggers full pointer rescan |
| AC-23 | Done | `test/plugin/data-restore-config-filter-inputs-live.ci` (QEMU PASS), `test/plugin/data-restore-config-filter-inputs-offline.ci` (QEMU PASS), `TestFilterRestoreOperationsIncludeConfigReads`, `TestArtifactRestoreCarriesFilterInputs` | Staged live restore + missing-dataset refusal |
| AC-24 | Done | `test/plugin/address-group-show.ci` (QEMU PASS) | All 10 required fields, selector == `| limit name`, unknown refusal |
| AC-25 | Done | `test/firewall/firewall-cli-address-group-show.ci` (QEMU PASS), `TestSetNamesDeclaredOnce`, `TestEnrichShowUsesCoreSetNames` | DNS provenance attached via shared `policygroup.SetNames` |
| AC-26 | Done | `TestFirewallFirstBootHoldsBackThenPrograms`, `test/plugin/address-group-container-destination-view.ci` (QEMU PASS) | Cold boot holds back only affected table, reports doctor code, programs on arrival |
| AC-27 | Done | `TestReaderSourceMismatchIsNotStored`, `TestFirewallVerifyRefusesSourceChanged` | Source URL/DNS change refused at live commit, held back on offline boot |
| AC-28 | Done | `test/plugin/address-group-container-destination-view.ci` (QEMU PASS), `TestContainerNetworkSourcedDestinationView` | Container port check queries applied destinations across generation updates and hold-back |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| Core seam & codec tests (`TestDatasetRoundTrip`, `TestDatasetRefusesOverFamilyBound`, `TestDatasetAtBoundFitsValueMax`, `TestReader*`, `TestResolveSourcedGroup*`, `TestSetNamesDeclaredOnce`, `TestInvertedStoredGroup`) | Done | `internal/core/policygroup/*_test.go` | All PASS |
| IRR bound parity (`TestDatasetFamilyMaxReadsCoreBound`) | Done | `internal/component/resolve/irr/store/` | PASS |
| Address-group owner unit & parity tests (`TestParseList*`, `TestFetch*`, `TestNotModified*`, `TestRetry*`, `TestIntervalPrecedence`, `TestStoreWriteOrder`, `TestOneSourcePerGroup`, 38 DNS/history/doctor/restore parity tests) | Done | `internal/plugins/addressgroup/*_test.go` | All PASS |
| Firewall consumer & container view tests (`TestFirewall*`, `TestIntervalComplementIPv6NoPrefixBlowup`, `TestContainerNetworkSourcedDestinationView`) | Done | `internal/component/firewall/*_test.go`, `internal/plugins/container/network/*_test.go` | All PASS |
| YANG extension & non-reader refusal (`TestReaderExtensionReachesSource`, `TestSourcedGroupRefusedOnNonReaderLeaf`) | Done | `internal/component/config/yang/`, `internal/component/policy/` | All PASS |
| 18 functional `.ci` tests + 3 converted `.ci`/`.wb` tests + nginx interop | Done | `test/{parse,plugin,firewall,ui,web,interop}/` | All PASS (host parse/ui/web + QEMU Linux + Docker nginx HTTPS) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/core/policygroup/{dataset,interval,pointer,notice,consumer,setname,source,resolve}.go` | Done | Core seam, bound, codec, interval complement, consumer reader |
| `internal/plugins/addressgroup/*.go` + `yang/*.yang` | Done | Unified URL/DNS owner plugin |
| `internal/component/firewall/{sourced_group,sourced_reader,sourced_restore,applied_destinations,sourced_doctor,register_doctor_codes}.go` | Done | Firewall consumer & container destination view |
| `internal/component/firewall/plugins/domain/` | Done | Deleted in Commit 1 (`037280e58f`) |
| `internal/test/fixture/*address_group*` & 18 promoted `test/*/*.ci` | Done | Added and verified |
| `test/interop/scenarios/address-group-url-nginx/` & `internal/le/interoplab/bgp/*address_group_url_nginx*` | Done | Live Docker nginx HTTPS interop verified |

### Audit Summary
- **Total items:** 28 ACs, 9 Assumptions, 13 Wiring Test rows, 8 User Stories, 17 Documentation Checklist items
- **Done:** 28/28 ACs, 9/9 Assumptions, 13/13 Wiring rows, 8/8 User Stories, 17/17 Docs
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 1 approved departure (change log moved to `statestore` under `meta/address-group/history/{group}`)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Download published URL blocklists and follow refreshes live into kernel nftables without a commit (internal & forked) | Functional QEMU + Live Docker Interop | `test/plugin/address-group-url-update.ci` (PASS 3.2s), `test/plugin/address-group-url-refresh-followed.ci` (PASS internal+forked), `INTEROP_SCENARIO=address-group-url-nginx ./le --name spec6 test integration interop` (`pass (4m13s)`, `1 passed, 0 failed`: real nginx HTTPS 200 ETag+Last-Modified -> 304 conditional -> 200 replacement -> kernel `pg4_drop-list`/`pg6_drop-list` v1->v2) |
| Conditional HTTP requests (RFC 9110/9111) with mismatch recovery | Functional QEMU + Revert-Red | `test/plugin/address-group-url-not-modified.ci` (PASS 7.4s); Revert-Red #2 disabling `If-None-Match` in `fetch.go:250` failed `TestFetchSendsStoredValidators` (`If-None-Match = "", want "\"v1\""`), restored GREEN |
| Move DNS-fed lists into `policy address-group` and delete `firewall domain-group` | Functional QEMU + Parse + Unit | `test/plugin/address-group-dns-update.ci` (PASS 6.4s, kernel replacement + statestore history arrival/transition), `test/plugin/address-group-clear.ci` (PASS), `test/plugin/address-group-restart-keeps-answers.ci` (PASS), `test/firewall/firewall-cli-address-group-show.ci` (PASS), `test/parse/firewall-domain-group-removed.ci` (PASS), `internal/component/firewall/plugins/domain/` removed (`037280e58f`) |
| Refuse sourced groups on non-reader leaves offline and at commit | Functional Parse + Revert-Red | `test/parse/address-group-source-not-a-reader.ci` (PASS); Revert-Red #1 disabling `!ctx.ReadsSourcedAddressGroups` in `address_group.go:110` failed seq 2 (`expected exit code 1, got 0`, `configuration valid: .../stdin-ssh-allow.conf`), restored GREEN |
| Dynamic CLI completion and live container port checks | Functional UI + QEMU | `test/ui/address-group-source-completion.ci` (PASS 20.9s across live SIGHUP reload), `test/plugin/address-group-container-destination-view.ci` (PASS 15.0s) |
| Survive offline restart and live config restore | Functional QEMU | `test/plugin/address-group-restart-keeps-members.ci` (PASS), `test/plugin/data-restore-config-filter-inputs-live.ci` (PASS 4.1s), `test/plugin/data-restore-config-filter-inputs-offline.ci` (PASS 3.2s) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Country (RIR GeoIP) member source on `policy address-group` | Separate member source owning RIR delegated-extended feeds | `plan/post-release/features/spec-firewall-geoip-set.md` |
| Dynamic packet-filled (`nftables dynset`) member source on `policy address-group` | Separate member source with kernel `dynset` lifecycle | `plan/post-release/features/spec-firewall-dynamic-address-group.md` |
| DNSSEC membership validation for DNS-sourced groups | Separate security enhancement targeting `internal/plugins/addressgroup` | `plan/post-release/features/spec-firewall-dnssec-membership-validation.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/firewall-remote-group-07c24f72-a2e3-454a-bd90-05a536518ff9.md` |
| `./le spec review check` | `review_gate: OK (0 code files, clean, hashes match tmp/review/firewall-remote-group-07c24f72-a2e3-454a-bd90-05a536518ff9.md)` |
| Rounds | 2 (Round 1: FINDINGS 0 BLOCKER / 3 ISSUE; Round 2: CLEAN 0 BLOCKER / 0 ISSUE) |
| Reviewer lenses used | logic+wiring, security+edge-cases, spec-compliance+docs (`5d88899b`) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| 1 | ISSUE | `OnConfigApply` and rollback registered/applied firewall tables outside `sourcedReader.passMu`, allowing a concurrent notice pass to clobber a reload or rollback | `internal/component/firewall/engine.go`, `sourced_reader.go` | Serialized table registration/apply + snapshot install/restore under `r.passMu` via `applyAndInstallVerifiedConfig` & `rollbackAndRestoreSnapshot` + `TestSourcedReloadAndRollbackSerializeWithNoticePass` |
| 2 | ISSUE | `owner.recordProblem` overwrote `o.raisedProb[subject]` on code transition without clearing the prior code on the report bus | `internal/plugins/addressgroup/owner.go` | Cleared `prevCode` via `o.issues.ClearIssue` before raising replacement code + `TestRecordProblemClearsPreviousCodeOnTransition` |
| 3 | ISSUE | 5 untracked leftover 2-line stub `.go` files already deleted from git in `037280e58f` | `internal/component/firewall/config_domain_group_test.go`, `internal/test/fixture/*domain_group*.go` | Verified untracked (`git ls-files` empty), excluded from Commit A, and recorded cleanup in `tmp/delete-spec6-stubs.sh` per `AGENTS.md` |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `test/parse/{address-group-source-not-a-reader,address-group-two-sources,address-group-url-scheme-refused,firewall-domain-group-removed,firewall-vpp-sourced-address-group-term-refused-at-commit}.ci` | Yes | Verified via `./le --name spec6 test bgp parse ...` (5/5 PASS) |
| `test/plugin/address-group-{url-update,url-refresh-followed,url-not-modified,restart-keeps-members,unfetched-refused,dns-update,clear,restart-keeps-answers,show,url-schemes,container-destination-view}.ci` | Yes | Verified via `ls` and QEMU `test qemu all` (11/11 PASS) |
| `test/firewall/firewall-cli-address-group-show.ci`, `test/ui/address-group-source-completion.ci` | Yes | Verified via QEMU (PASS) and `./le --name spec6 test ui address-group-source-completion` (PASS 20.9s) |
| `internal/test/fixture/{register_address_group_url,netfilter_fixture_address_group_url,netfilter_fixture_address_group_url_server,netfilter_fixture_address_group_url_surfaces,ui_fixture_address_group_completion}.go` | Yes | Listed in `git status --short` and linked into `bin/le-spec6/le` |
| `test/interop/Dockerfile.nginx`, `test/interop/scenarios/address-group-url-nginx/{nginx.conf,drop-v1.txt,drop-v2.txt,ze.conf}`, `internal/le/interoplab/bgp/*address_group_url_nginx*.go` | Yes | Listed in `git status --short` and passed live Docker interop (`1 passed, 0 failed`) |
| `website/changes/fragments/firewall-remote-address-group.md` | Yes | Listed in `git status --short` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-9, AC-14, AC-15, AC-21 | URL fetch, refresh follow (internal+forked), conditional GET 304/mismatch, bounds, caps, backoff, schemes | QEMU PASS: `address-group-url-update` (3.2s), `address-group-url-refresh-followed`, `address-group-url-not-modified` (7.4s), `address-group-url-schemes`; Docker PASS: `address-group-url-nginx` (4m13s); unit PASS: `./internal/plugins/addressgroup/...` (2 packages ok) |
| AC-10, AC-11, AC-25 | DNS move, `domain/` removal, `show firewall ruleset` provenance | QEMU PASS: `address-group-dns-update` (6.4s), `address-group-clear`, `address-group-restart-keeps-answers`, `firewall-cli-address-group-show`; parse PASS: `firewall-domain-group-removed`, `firewall-vpp-sourced-address-group-term-refused-at-commit`; 5/5 retired `.ci` approved by independent `ze-test-judge` |
| AC-12, AC-13, AC-22, AC-23, AC-26, AC-27 | Firewall verify refusal, offline restart, generation gap, live restore, cold-boot hold-back, source change | QEMU PASS: `address-group-unfetched-refused`, `address-group-restart-keeps-members`, `data-restore-config-filter-inputs-live` (4.1s), `data-restore-config-filter-inputs-offline` (3.2s); unit PASS: `./internal/component/plugin/server` (`TestReloadFilterRestore|TestFilterRestore`), `./internal/component/firewall` |
| AC-16, AC-17, AC-18, AC-19, AC-20, AC-24, AC-28 | IRR bound, clear barrier, dynamic SSH completion, G-4 refusal, one-source rule, `show`, container view | UI PASS: `address-group-source-completion` (20.9s); web PASS: `test/web/admin-command-posts-argument.wb` (16.1s); parse PASS: `address-group-source-not-a-reader`, `address-group-two-sources`; QEMU PASS: `address-group-show`, `address-group-container-destination-view` (15.0s); unit PASS: `./cmd/ze/hub` (`TestStandaloneSSH`), `./internal/component/plugin/all` (`TestWireMethodsSnapshot|TestPositionalListOrderChangesInFullBuild`) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| URL group fetch & nft lowering | `test/plugin/address-group-url-update.ci` | Yes (QEMU PASS 3.2s) |
| Live refresh follow (internal + forked) | `test/plugin/address-group-url-refresh-followed.ci` | Yes (QEMU PASS) |
| Conditional 304 & mismatch unconditional retry | `test/plugin/address-group-url-not-modified.ci` | Yes (QEMU PASS 7.4s) |
| Restart offline from stored datasets | `test/plugin/address-group-restart-keeps-members.ci` | Yes (QEMU PASS) |
| Unfetched sourced group refused at commit | `test/plugin/address-group-unfetched-refused.ci` | Yes (QEMU PASS) |
| Non-reader leaf refusal (`ze config validate`) | `test/parse/address-group-source-not-a-reader.ci` | Yes (parse PASS + revert-red RED) |
| Two sources on one group refused | `test/parse/address-group-two-sources.ci` | Yes (parse PASS) |
| DNS-sourced update, replacement, statestore history | `test/plugin/address-group-dns-update.ci` | Yes (QEMU PASS 6.4s) |
| `clear policy address-group` tombstone & barrier | `test/plugin/address-group-clear.ci` | Yes (QEMU PASS) |
| Dynamic SSH Tab completion across SIGHUP | `test/ui/address-group-source-completion.ci` | Yes (UI PASS 20.9s) |
| `show policy address-group` fields & selector | `test/plugin/address-group-show.ci` | Yes (QEMU PASS) |
| `show firewall ruleset` DNS provenance | `test/firewall/firewall-cli-address-group-show.ci` | Yes (QEMU PASS) |
| Container `port-blocked` applied destination view | `test/plugin/address-group-container-destination-view.ci` | Yes (QEMU PASS 15.0s) |
| Live nginx HTTPS conditional GET + nft follow | `test/interop/scenarios/address-group-url-nginx/` | Yes (Docker interop PASS 4m13s) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | validated | `registry.AddConfigNeed` with `registry.AnyValue` on `url`/`dns`; `address-group` does not auto-load for `cidr`-only configs (`internal/component/config/optional_provider_test.go`, `internal/plugins/addressgroup/register.go`) |
| A-2 | validated | `firewall` declares read-only grants on `KeyAddressGroupDataset`/`Set`/`Generation` and reads via `StateGet` (`TestFirewallTwoStepStartupOnConfigureThenOnStarted`, QEMU `address-group-url-update.ci`) |
| A-3 | validated | `TestReaderExtensionReachesSource` in `internal/component/config/yang` and `internal/component/policy/address_group_test.go` |
| A-4 | validated | `internal/plugins/addressgroup` imports zero firewall packages; `./le arch tier check` OK |
| A-5 | validated | Facts row on `docs/architecture/address-group-owner.md` + live Docker `address-group-url-nginx` PASS |
| A-6 | validated | `TestDatasetAtBoundFitsValueMax` in `internal/core/policygroup` PASS |
| A-7 | validated | `test/parse/address-group-source-not-a-reader.ci` PASS through `ze config validate` |
| A-8 | validated | `test/plugin/address-group-restart-keeps-members.ci` and `test/plugin/address-group-restart-keeps-answers.ci` PASS in QEMU |
| A-9 | validated | `TestReaderSourceMismatchIsNotStored` and `TestFirewallVerifyRefusesSourceChanged` PASS |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/architecture/address-group-owner.md`, `docs/architecture/README.md`, `docs/architecture/firewall/*`, `docs/architecture/container/network.md`, `docs/architecture/irr-owner.md`, `docs/architecture/api/process-protocol.md`, `docs/architecture/testing/interop.md` | `./le --name spec6 doc yang-contract command-contract` (573 commands, 0 problems), `help-shape` (0 broken rules), `doc check all` (0 doc drift, all Spec 6 anchors & hierarchy clean once `firewall-domain-group.md` removed) | Yes |
| `docs/guide/{firewall,route-policy,policy-routing,migrating-from-vyos,configuration,command-reference,command-catalogue,plugins}.md`, `docs/functional-tests.md`, `docs/plugin-overview.md`, `docs/features/plugins.md`, `features/{firewall,policy-address-group}.md` | Command catalogue regenerated (548 commands with `ze-addressgroup:*`); `features/firewall.md` `Doc review` updated 2026-12-15; `git grep domain-group` clean outside retired hints, immutable Design decisions, VyOS comparison table, and pending-removal files | Yes |
| `website/changes/fragments/firewall-remote-address-group.md` | Release news fragment created for user-facing sourced policy address groups | Yes |
