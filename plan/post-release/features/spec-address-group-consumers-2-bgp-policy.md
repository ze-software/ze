# Spec: address-group-consumers-2-bgp-policy

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | config |
| Priority | P3 |
| Subsystem | bgp |
| Release reason | Extends a post-release capability: `policy address-group` reaches the BGP, route-policy, MRT, CoPP and looking-glass address matches. |
| RFC gaps | - |
| Depends | `spec-policy-address-group` (closed in 8baed458a8) |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-14 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This design applies the rulings in `plan/records/ruling-policy-address-group-everywhere.md` and the shared contracts in `spec-policy-address-group` (closed in 8baed458a8). An operator defines `policy { address-group branches { cidr [ 10.20.0.0/16 2001:db8:20::/48 ]; } }` once. The same `@branches` can select dynamic peers, trusted sources, routes and labels. The policy registry owns the definitions. A BGP prefix-list continues to match routes. Each entry that names a group applies its own length bounds to each prefix in both families.

Every position below uses the foundation's `address-member` type from `ze-policy-conf`. None declares a reader for live member sources. The reference check refuses a group fed by `dns` or `url` here, even if data is cached. These positions require the same membership through validation and application of a configuration. They never turn an unresolved name into an empty result. Port, interface, mark and MAC groups are distinct types and cannot satisfy an address reference.

| # | Config path | Shape | What it gains |
|---|-------------|-------|---------------|
| M5 | `control-plane-protection bgp trusted-source` | leaf-list | `@group` |
| M11 | `bgp group * connection remote range` | leaf-list | `@group`; the bus participants read ranges through the one reader instead of skipping what does not parse |
| M12 | `bgp [group [peer]] blackhole prefixes` | leaf-list | `@group` |
| M13 | `policy statement * rule * when prefix <key> { ge le }` | list key | `@group` as a key: each member becomes a condition entry with the key's `ge` and `le` |
| M14 | `policy statement * rule * when next-hop` | leaf-list | `@group` |
| M15 | `policy prefix-list * entry * prefix` | leaf beside `ge`, `le` | `@group`: each member becomes a route-matching entry with the entry's bounds (ruling 2) |
| M16 | `mrt peer-filter` | leaf-list of addresses | `@group`, and a message matches when a member contains its peer address |
| M23 | `environment looking-glass next-hop-range <key>` | list key with `name` | `@group` as a key: every member is a range carrying that name |

M23 is a membership match: the looking glass tests each next hop for containment in the ranges to choose the label it shows, so the ruling covers it. It sits in this spec, not the services spec the census proposed, because its reader is in `internal/component/config`, which this spec already changes for M11, and the ranges label BGP next hops.

### Prefix lengths and `invert yes`

Apply `policy.ParsePrefixBounds` for every expanded member in both a named list and an inline condition. When a referenced group carries `invert yes`, `policygroup.ResolveStatic` complements the group into disjoint canonical prefixes within each represented family (`HasIPv4`, `HasIPv6`), and `policy.ParsePrefixBounds` validates every resulting complement prefix against the entry's `ge` and `le` bounds. A written bound must be at least the member length and at most its family maximum. With both bounds, `ge` must not exceed `le`. With neither, each prefix matches exactly. With only `ge`, the upper bound is that family's maximum. With only `le`, the lower bound is that member's length.

For `cidr [ 203.0.113.0/24 2001:d00::/24 ]`, `le 26` works for both. For `cidr [ 203.0.113.0/24 2001:db8:c::/48 ]`, no common explicit upper bound works. Similarly, for an inverted group whose complement produces prefixes longer than a written `le` (for example complementing `192.0.2.1/32` produces complement prefixes up to `/32`, which exceeds `le 24`), reject the entire bounded entry. Name the entry, group, offending member and bound, and give a valid repair. Removing the bound means exact matches. To keep different limits, use separate groups with their own entries. Never discard a family, clamp a bound or give just one member exact matching. When an inverted group covers an entire family (`cidr [ 0.0.0.0/0 ]; invert yes;`), `ResolveStatic` reports it in `Resolution.EmptyComplements` with zero prefixes; reversed bounds (`ge > le`) are still refused even when zero prefixes result. This follows the December 11 prefix-list decision in `docs/architecture/core-design.md` and the existing literal rules.

### Empty definitions, explicit nobody and `EmptyComplements`

- Keep an empty definition ready. `range [ @standby 10.20.0.0/16 ]` admits only that range until the operator adds members to `standby`. A missing name always fails. A present empty list and a list of only empty definitions fail even on a deny condition. Adding an unrelated prefix-list entry cannot rescue a sole empty reference in an entry's scalar `prefix`.
- A key list judges its keys together. In `when prefix` or `next-hop-range`, an empty group beside a populated key contributes nothing. Resolve the keys together and retain each expansion's originating key to attach its own bounds or label. A literal `none` cannot be a key. A key naming a group with `cidr [ none ]` or `Resolution.EmptyComplements` contributes no matches.
- On a scalar or leaf-list, literal `none` stands alone. Literal `none`, `NobodyGroups` (`cidr [ none ]`) and `Resolution.EmptyComplements` (an inverted group covering its whole represented family) all match nobody, even in a deny rule, and must NEVER fail open. A group holding `none` or an empty complement beside other groups or prefixes adds no matches. A positive condition with no matches stays a false condition. Removing that condition would make the rule broader. An MRT `peer-filter` resolving to `LiteralNone`, `NobodyGroups` or `EmptyComplements` MUST keep its presence flag set so it matches zero peers (never falling back to matching all peers). Each cumulative blackhole list is resolved at the level where written before merging, so an explicit nobody or empty complement adds no authorization and does not erase inherited prefixes.
- A group with `cidr [ none ]` or `EmptyComplements` is a member for the empty-definition rule. `[ @standby @quarantine ]` with empty `standby` and explicit nobody in `quarantine` matches nobody. The interpretations that need confirmation are in the foundation's choices.

All eight positions refuse explicit prefixes with host bits. Use the shared covered-member predicate for leaf-lists. Delete a redundant covered member, otherwise give the canonical network as the repair. For keys always offer the network rename. Every bare host becomes a /32 or /128. The refusal includes the offending path and value, why it cannot be matched as written and the exact corrective command. Changing a key must preserve its children.

## Startup and transactions

The whole-tree reference walk judges all eight paths, including map keys and the `environment` subtree. The foundation scopes failures by the narrowest service block and passes the cause of an excluded definition to each referring block on the next pass. Original-tree validators run on the same candidate. They leave a member or reference failure to that walk so a second, unscoped error cannot preempt the correct report. They still enforce their own constraints after successful expansion.

| Path | Startup behavior | Registration |
|------|------------------|--------------|
| `bgp/peer[*]`, `bgp/group[*]`, `bgp/group[*]/peer[*]` | Hold the failed peer or group only. For a failure on a group, report its affected peers or dynamic template. For one grouped peer, keep the other peers and the enclosing group. A successful correction starts the held peers without restarting unrelated sessions. | The BGP config owner registers the three service blocks. Extend `service_blocks.go` for nested wildcards: update `entryBlockPrefix` to allow multiple `[*]` segments for service blocks (while keeping definition blocks terminal-wildcard only), update `registerBlock` and `matchWildcardServiceBlock` to match multi-wildcard patterns and return the longest concrete path naming both keys, verify `Tree.RemovePath` removes only the nested keyed entry (including IPv6/CIDR keys) without touching siblings or the enclosing group, and update `excludedAncestor` so a failing `bgp/group[g]` subsumes a failing `bgp/group[g]/peer[p]` in the same pass. |
| Global `bgp/blackhole/prefixes`, `policy/statement`, `policy/prefix-list` | An invalid essential definition refuses the start. Never omit the filter or install a shortened chain. | No service block. `policy` ALREADY sets `HoldsBoot: true` in `internal/component/policy/register.go`, which already covers both `policy/statement` and `policy/prefix-list` under the `policy` root. Do NOT set `HoldsBoot: true` on `bgp`, because `dataplane_start_exclude.go` refuses to prune any path under a `HoldsBoot` root and setting it on `bgp` would break VPP startup pruning of kernel-only `bgp/peer[*]/connection/ttl`, `bgp/group[*]/connection/ttl` and `bgp/group[*]/peer[*]/connection/ttl`. Protect global `bgp/blackhole/prefixes` with a narrow boot-hold root/check on `bgp/blackhole` so `TestEveryAddressMemberLeafHasBlock` passes and startup refuses bad global blackhole authorization without blocking VPP TTL pruning. |
| `mrt` and `control-plane-protection` | Exclude just the affected additional service. A bad BGP range is a group failure, never an independent error that removes CoPP. CoPP derives neighbors from the remaining tree. | MRT and CoPP each register their own root as a service block. MRT also registers an `InProcessConfigVerifier` (or scoped tree validator) so `ze config validate` runs `ResolveStatic` on `mrt peer-filter`. |
| `environment/looking-glass/next-hop-range` | Omit only the label list. Keep the looking glass and its listeners running. | Keep the more specific of the two existing LG blocks and its scoped validator. |

Keep `policy`'s existing `HoldsBoot: true` registration (Decision 6 already protects the entire `policy` root, covering both `policy/statement` and `policy/prefix-list` in `TestEveryAddressMemberLeafHasBlock` and in `dataplane_start_exclude.go`). Do NOT set `HoldsBoot: true` on `bgp`: per-peer and per-group BGP address-member leaves (`bgp/group[*]/connection/remote/range`, `bgp/peer[*]/blackhole/prefixes`, `bgp/group[*]/blackhole/prefixes`, `bgp/group[*]/peer[*]/blackhole/prefixes`) are covered by their registered service blocks, and global `bgp/blackhole/prefixes` is protected by a narrow boot-hold check on `bgp/blackhole` so VPP startup pruning of kernel-only `bgp/.../connection/ttl` continues to work. Test both distinctions explicitly: a bad member in a peer or definition still takes its narrower service or definition block, VPP startup still prunes kernel-only `bgp/.../connection/ttl`, and a failure of RPKI alone still leaves BGP running.

For each exclusion report the concrete path, cause and fix in the startup log and under the same code in `ze doctor`. Preserve the written configuration for repair. Commit, offline validation and reload refuse the same invalid candidate as a whole. Register original-tree validation for the bounds in the owning policy and prefix-list modules, using the same compiler checks as application, even on unattached entries. Reject reversed bounds even when `none` yields no concrete prefix. Do not rely on a plugin verifier alone.

## Required Reading

### Architecture Docs
- [ ] `spec-policy-address-group` (closed in 8baed458a8) - the foundation
  → Constraint: one type, one resolution; an unknown name is an error, never an empty list; the source distinguishes empty definitions, explicit nobody and absent lists
- [ ] `ai/doors/system.md`, `internal/component/bgp/README.md`, `internal/component/plugin/README.md` - process boundary, gates
  → Constraint: a BGP plugin can run forked: it sees a group only in a delivered `policy` section; `ze_bgp` code may not be imported by always-on code, so the range reader stays in the config component
- [ ] `docs/architecture/config/yang-config-design.md` - delivery and validation
  → Constraint: the reference walk reaches `environment` even though the custom-validator section list omits it. M23 also retains its scoped validator for range-specific checks
- [ ] `internal/plugins/copp/README.md`, `internal/plugins/mrt/README.md`, `internal/component/lg/README.md`, `internal/component/config/README.md` - CoPP, MRT, the looking glass, the config tree's system part
  → Constraint: "A leaf-list read as one value" and silent skips are the recurring trap
- [ ] `docs/architecture/core-design.md`, Design decisions
  → Decision: row 2026-12-11, "A BGP prefix-list entry may name an address group": bounds are the entry's own, both families yield entries
- [ ] `docs/architecture/config/yang-config-design.md`, Design decisions
  → Decision: row 2026-12-11, one named list through one shared type

**Key insights:**
- The policy registry already keeps every non-filter list under `policy` as data (`Registry.collect`), and the chain's `InstanceResolver` answers `LookupData`, so a condition compiler reaches a group with `resolve(name, "address-group")` and no new seam.
- `config.BGPRemoteRanges` is already the one reader of `range` for the BGP resolve and CoPP; `dynamicGroupRanges` is a second, lenient copy that skips what it cannot parse.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/copp/config.go` - `parseTrustedSources` parses each `trusted-source` as a prefix; `parseNeighborSources` calls `config.BGPNeighborSources` on the delivered bgp section
- [ ] `internal/component/config/bgp_neighbor_sources.go` - `BGPRemoteRanges` parses `range` entries, refusing one that does not parse; `BGPNeighborSources` adds each dynamic group's ranges and refuses a dynamic group with none
- [ ] `internal/component/bgp/config/bus_participants.go` - `dynamicGroupRanges` parses `range` itself and skips an entry that does not parse
- [ ] `internal/component/bgp/config/resolve.go` - `resolveDynamicGroup` reads ranges through `config.BGPRemoteRanges`
- [ ] `internal/component/bgp/blackholecfg/blackholecfg.go` - `parseLevel` refuses a `prefixes` entry that does not parse and masks host bits
- [ ] `internal/component/policy/match_prefix.go` - `CompilePrefixEntries` reads `when prefix` keys with their bounds through `ParsePrefixBounds`, which masks host bits and checks both bounds against the prefix and its family maximum
- [ ] `internal/component/policy/match_route.go` - `compileRouteNextHop` parses and masks each next-hop prefix; it ignores its `InstanceResolver`
- [ ] `internal/component/bgp/policychain/match_prefix.go` - `compileBGPPrefixCondition` and `compileBGPNextHopCondition`, the BGP twins, ignore their resolver too
- [ ] `internal/component/bgp/plugins/filter_prefix/config.go` - `parsePrefixLists` reads the policy section; `parseOneEntry` reads one `prefix` with `ge`/`le` through the same masking `ParsePrefixBounds`
- [ ] `internal/component/bgp/plugins/filter_prefix/condition.go` - `conditionEntries` resolves the named prefix-list through the resolver and parses its entries
- [ ] `internal/component/policy/registry.go` - `collect` stores every non-filter `policy` list as data; `LookupData` answers it
- [ ] `internal/component/bgp/policychain/chain.go` - `registryResolver` answers `LookupData` first, then filter instances
- [ ] `internal/plugins/mrt/component.go` - `New` builds `peerSet` from `PeerFilter` and drops an entry that is not an address
- [ ] `internal/component/config/lg_next_hop_ranges.go` - `ExtractLGNextHopRanges` refuses a non-prefix key, a mapped range, a duplicate range and more than 256 entries; masks host bits; runs from a scoped validator as well as startup and reload
- [ ] `internal/component/config/validate_sections.go` - `validateCustomSectionsSchema` calls `referenceFailures` over the whole tree independently of `validatedSections`
- [ ] `internal/component/config/service_blocks.go` - `matchWildcardServiceBlock` handles only a terminal wildcard. `groupScopedFailures` fails on an unscoped error and merges nested exclusions into the parent
- [ ] `internal/component/lg/register.go` - registers both the service and its narrower range block. `validateNextHopRanges` checks the latter
- [ ] `internal/component/policy/rib_compile.go` - `compileRouteChain` supplies a resolver over the candidate policy map. It must check that the requested kind exists before indexing its map
- [ ] `internal/component/bgp/plugins/rib/config_tx.go` - `parseRIBConfigSections` reads the policy registry before calling `parseBlackholeConfig` for BGP
- [ ] `internal/component/bgp/plugins/rpki/rpki_config.go` - `parsePeerActions` reads the agreement with `blackholecfg.Parse`. The same plugin's `doctor.go` currently discards its error
- [ ] `internal/component/bgp/config/loader_create.go` - `createTreeReloadFunc` rebuilds the candidate via `TreeFromPluginMap`. `reloadPeersFromTree` resolves the dynamic templates and rebuilds the peer populations
- [ ] `internal/plugins/mrt/register.go` - `runEngine` verifies into a pending configuration, replaces the component on apply and currently does nothing on rollback
- [ ] `internal/component/bgp/plugins/filter_prefix/config_tx.go` - `installPrefixLists` holds no state. The compiled condition decides membership

**Behavior to preserve:**
- Canonical prefixes keep their meaning and existing bare peer addresses match one host. Invalid values get the foundation's common refusal
- A dynamic group with no `range` leaf is refused as today; GTSM publishes one source per resolved range as today
- A prefix-list preserves entry order and matches any entry (`filter_prefix/match.go`, `matchesPrefix`). Statement rules still decide actions in rule order
- MRT state-change records are written for every peer whatever `peer-filter` holds

**Behavior to change:**
- Each leaf above takes the shared type and accepts `@group`
- `dynamicGroupRanges` reads through `config.BGPRemoteRanges`; MRT refuses rather than drops
- Host bits are refused with the member rule's fix in all eight positions. MRT previously accepted only hosts in its runtime reader. The config and CoPP range readers used `netip.ParsePrefix` without a canonical network check

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Shared type, source, resolution | the foundation spec | `@group` completion, commit judgment, per-family prefixes | Extends nothing; every consumer here calls them |
| Policy registry data and `InstanceResolver` | `policy/registry.go` `collect`, `LookupData`; `policychain/chain.go` `registryResolver` | Gives a compiler any `policy` list by type and name | Extends: the condition compilers and the prefix-list parse fetch a group through it |
| One reader of `range` | `config/bgp_neighbor_sources.go` `BGPRemoteRanges` | Shared by the BGP resolve and CoPP | Extends: takes the groups; replaces the lenient copy in `bus_participants.go` |
| Blackhole rule parse | `blackholecfg` `Parse`, `parseLevel` | One parse for the RIB, RPKI, community filter, announcement gate and diagnostics | Extends: takes the groups from each caller |
| `ParsePrefixBounds` | `policy/match_prefix.go` | Validates `ge`/`le` against one prefix | Extends: called once per group member |
| LG tree validator | `config/lg_next_hop_ranges.go`; `lg/register.go` | Refuses bad ranges at commit, validate, start, reload | Extends range-specific validation after the whole-tree reference check |
| `ConfigReads` | `registry.Registration.ConfigReads` | Delivers read roots | Extends: CoPP, filter_community, RPKI, MRT and BGP read `policy`. RIB and filter_prefix already do |
| Reference walk and scoped startup | `validate_sections.go` `referenceFailures`, `service_blocks.go` `excludeInvalidServiceBlocks`, `lg/register.go` | Validate cross-root references and exclude the narrowest failing block at startup | Extend keyed matching for nested peers and register the additional blocks above. Keep the existing LG scope |
| Peer reload | `bgp/config/loader_create.go` `reloadPeersFromTree`, `bgp/plugin/register.go` `runBGPEngine` | Build and reconcile candidate peers with a rollback journal | Resolve memberships from the same candidate on a group-only change |
| Blackhole agreement | `bgp/blackholecfg/blackholecfg.go` `merge`, `rib/config_tx.go` `parseRIBConfigSections`, `rpki/rpki_config.go` `parsePeerActions` | Global, group and peer lists accumulate | Resolve before merging. Use one candidate across readers |
| MRT transaction | `mrt/register.go` `runEngine` | Stages settings and swaps the writer | Restore the last accepted filter on rollback |
| Policy reload | `internal/component/bgp/reactor/policy_reload.go` `reconcileExportFinalKinds` and `policy_reload_reconcile.go` `runExportReconcileWorker` | Reconciles committed export edits. Imports use the next UPDATE. | Feed group-only edits to the existing policy change detection. Preserve the same import and export timing. |
| Route compiler | `policy/rib_compile.go` `compileRouteChain` | Passes its section-backed resolver to the condition compilers | Use the foundation lookup and return an error on absent data |

## Design documents

The pages are DERIVED: `./le spec design documents spec plan/post-release/features/spec-address-group-consumers-2-bgp-policy.md` (run 2026-12-12).

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/bgp/reactor` | "Import-policy edits remain next-update-only" | agrees | AC-14 keeps earlier import decisions until the next UPDATE. Only committed export changes trigger reconciliation. |
| `docs/architecture/hub-architecture.md` | Design decisions | shared policy and firewall contracts | "The three ordering decisions of 2026-12-13 govern configuration apply order" | agrees | Group lookup takes place before the affected configuration is applied. It does not order plugin launches. |
| `docs/architecture/hub-architecture.md` | Design decisions | shared policy and firewall contracts | "Start interfaces first, then configured SSH independently of BGP" | agrees | Management access starts before routing even when a routing reader uses a policy group. |
| `docs/architecture/hub-architecture.md` | Design decisions | shared policy and firewall contracts | "Start eligible routing protocols in ascending order" | agrees | Resolving a group adds no priority override to routing startup. |
| `docs/architecture/hub-architecture.md` | Design decisions | shared policy and firewall contracts | "Start configured SSH without waiting for VPP firewall programming" | agrees | Group validation does not put a VPP readiness check in the SSH path. |
| `docs/architecture/hub-architecture.md` | Design decisions | shared policy and firewall contracts | "Stagger eligible routing protocol starts by one second" | agrees | The group reader does not serialize independent protocol startups. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Order BGP in the routing configuration apply sequence by `rib distance ebgp` (default 20) when any eBGP peer is configured, and by `rib distance ibgp` (default 200) when only iBGP peers are configured." | agrees | Resolving policy address groups in BGP leaves does not change the configured RIB distance or BGP apply ordering. |
| `docs/features/dns-resolver.md` | Design decisions | `internal/component/config` | "Ze itself never reads or uses `resolv.conf` on any platform: it obtains DNS servers exclusively from configured `name-server` entries and dynamically learned sources" | agrees | Extending `internal/component/config` for BGP dynamic ranges and LG next-hop ranges leaves DNS resolver sources and `resolv.conf` handling unchanged. |
| `standards/rfc/short/rfc7999.md` | Compliance Checklist | `internal/component/bgp/blackholecfg` | "[RFC7999-3.3-1] [MUST] BGP speakers in a bilateral peering relationship using the BLACKHOLE community MUST only accept and honor BGP announcements carrying the BLACKHOLE community under the two following conditions: o The announced prefix is covered by an equal or shorter prefix that the neighboring network is authorized to advertise. (§3.3)" | agrees | `blackholecfg.Parse` resolves `@group` authorizations into concrete prefixes before merging, and an explicit `none` or `EmptyComplements` authorizes zero prefixes. |
| `standards/rfc/short/rfc7950.md` | Compliance Checklist | `internal/component/config` | "[RFC7950-8.1-2] [MUST] The running configuration datastore MUST always be valid. (Section 8.1)" | agrees | All eight paths validate group references, host bits and prefix bounds before commit, reload and startup. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | shared policy and firewall contracts | "All firewall tables referencing a dynamic policy group" | agrees | BGP policy reads configured prefixes and cannot consume packet-learned membership. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | shared policy and firewall contracts | "Refresh the shared expiry of a learned address" | agrees | This consumer does not insert learned addresses. Looking up a group never refreshes a learned deadline. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "The 2026-12-13 cross-table row above is narrowed under the Linux `nf_tables` limit: restrict each `dynamic` address group to at most one firewall table, keeping Ze's 1:1 kernel table model." | agrees | Commit-only BGP, policy, MRT, CoPP and LG consumers reject `dynamic` groups and do not share firewall dynamic sets. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads via in-place chain and rule updates; flush and recreate a dynamic set only when its own `size` or `family` changes." | agrees | CoPP builds static interval sets from resolved `cidr` prefixes and carries no learned dynamic entries. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Keep existing plugin failure handling" | agrees | Group validation changes neither plugin selection nor the outcome of startup failures. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Each plugin registers its own implied entry" | agrees | Superseded on 2026-12-14. Group resolution requires no additional plugin registration for failure handling. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/copp` | "Static policy groups hold values without per-entry expiry." | agrees | CoPP reads static values with no timer. BGP prefix bounds apply to each expanded value. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "A BGP prefix-list entry may name an address group" | agrees | M15 is this row: each member becomes an entry with the written `ge`/`le`, or its exact length; both families yield entries; the prefix-list stays the route filter and the group stays a list |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Same shape: group names reach the engine only through the registered source |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze always starts. The configuration of one service never" | agrees | MRT and CoPP failures remove the affected service. LG range failures remove only the names. Each reports the cause and repair under one doctor code |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two rows of 2026-11-26 above hold for the" | agrees | Global BGP and essential policy failures refuse startup. A failure confined to a peer or group follows the more specific December 1 ruling |
| `docs/architecture/core-design.md` | Design decisions | derived | "An incomplete BGP peer definition, an undecodable peer family" | agrees | Hold and report just the failed peer or group. A nested peer failure preserves its siblings and the engine |
| `docs/architecture/core-design.md` | Design decisions | derived | "An accepted configuration commit retries every BGP neighbour whose" | agrees | A group edit that changes a dynamic group's ranges re-resolves that group as a range edit does |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every automatic filter-chain member Ze inserts" | agrees | No member is inserted |
| `docs/architecture/core-design.md` | Design decisions | derived | "A commit fails when it configures a feature that" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | derived | "A configuration that holds such a mismatch is refused" | agrees | Different subject; group refusals are the same at commit, reload, start and validate |
| `docs/architecture/core-design.md` | Design decisions | derived | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every data-plane selector names the plane it programs, `kernel`" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | derived | "BGP egress next-hop rewriting belongs exclusively in the export" | agrees | Different subject: `when next-hop` matches, it rewrites nothing |
| `docs/architecture/core-design.md` | Design decisions | derived | "Egress export chains configure next-hop rewriting through one underlying" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | derived | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | derived | "Within an export chain, explicit next-hop sets (`self`, `unchanged`" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | derived | "Explicit next-hop addresses in" | agrees | Different subject: `set next-hop` takes one address, not a group |
| `docs/architecture/core-design.md` | Design decisions | derived | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | derived | "The rule of 2026-11-23 above, that a configuration which" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | derived | "When a plugin whose `mandatory` value is `yes` fails" | agrees | Superseded on 2026-12-14. Existing service blocks and startup refusals remain in force. |
| `docs/architecture/core-design.md` | Design decisions | derived | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | Keep the export notice's lock rules. In-process conditions are rebuilt from the candidate policy tree independently of the notice |
| `docs/architecture/core-design.md` | Design decisions | derived | "A firewall term's `source-address` and `destination-address` are leaf-lists, so" | agrees | Different consumer; the leaf-lists here are edited one member at a time too |
| `docs/architecture/core-design.md` | Design decisions | derived | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "`policy { address-group <name> }` is Ze's one named" | agrees | The shared type covers all eight positions. Whole-tree reference validation includes the LG key |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit: refuse `invert yes` on `dynamic` address groups at commit, while keeping `invert yes` on `cidr`, `dns`, `url` and `country`." | agrees | Every consumer here resolves static `cidr` groups where `invert yes` is supported (including complement bounds checking and `Resolution.EmptyComplements`); `dynamic` groups are refused at commit. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The settings a client gives feature X (the BFD" | agrees | No client module defines a group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The allow and deny source lists of a service" | agrees | Different subject: `trusted-source` is CoPP's protection list, not a service's socket list |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "WireGuard, whose socket the kernel holds, offers the same" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "we should use/store the hash of the yang we" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A fresh download generates the built-in YANG cache on" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The interactive CLI and config editor follow shell key" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them together" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A session editor (SSH, attached console) offers adoption when" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The adoption offer is by identity (account and origin)" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Adopting requires the `config set` permission, the one typing" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Only the sessions of the same user and the" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The config editor's session verbs are verb first" | agrees | Different subject |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "The short form at the edge of the tree is a screen display only" | agrees | Different subject; `@group` prints as any key or member |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A list the printer groups into one multi-entry block" | agrees | Different subject |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A validation hint whose line is the line that opens" | agrees | Different subject |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A deactivated list entry never shares its key with another" | agrees | A `when prefix @g` or `next-hop-range @g` key is one key; its expansion is internal and never a stored entry |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "`ze config edit -f` refuses a config name the folder's" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "it keeps the line intact and places an inline" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "Everything on the bus is a participant named by its configuration path" | agrees | A dynamic group stays a participant; its ranges are read by the one reader |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "replaces the destinations its messages have by registration" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "limits who may address a participant" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "A send and a receive allow-list of message names" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "compile into one filter per participant" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "The bus does not arbitrate between participants" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "One display shows every registered default beside what the operator wrote" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "Keep allowing plaintext gNMI on loopback" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "goes to a destination peer on the direct rail" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "The dissemination role graph is compiled once per input generation" | agrees | Different subject; a group edit is a config generation like any |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "An API config session (REST, gRPC, gNMI) commits its recorded changes (delta against its starting configuration), never its whole candidate snapshot." | agrees | BGP and policy group edits commit through the standard delta-merging config transaction with no session-commit override. |
| `docs/architecture/resolve.md` | Design decisions | derived | "Ze itself never reads or uses `resolv.conf` on any platform: it obtains DNS servers exclusively from configured `name-server` entries and dynamically learned sources" | agrees | BGP and policy group resolution changes no DNS server lookup or `resolv.conf` behavior. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The pipe wins: a command path names the subject" | agrees | No command is added |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Every pipe operation has a generic implementation that works on any answer" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | derived | "When BGP graceful restart is enabled, reserve storage for" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | derived | "renders its scalar key-value block above" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`show bgp peer` and `show bgp family` are retired" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The shell commands `ze interface up`, `down`, `mtu` and" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Each operational subject owns one rich, logically nested data" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | derived | "are standard pipe commands across subjects" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | derived | "fits the terminal horizontally" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Identity-keyed maps no longer exist in `show bgp*` or" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | derived | "field names across all five" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Uniform route payload shape and pipe lookup" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | derived | "declares one default selector" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | derived | "When the one word typed after a command names" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A word left over after a command's declared grammar" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | derived | "the type of the key's value, and has its default key" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | derived | "is a registered BGP address-family name only" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A command may not register a view (a pipe" | agrees | Different subject |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Every engine operation names the message it carries or" | agrees | No engine operation is added; groups arrive as a config section |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Different subject |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "At boot, a plugin that only an optional dependency" | agrees | Reading `policy` loads no plugin |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Different subject |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "With no daemon running, a command that parses a" | agrees | Offline validation of a group runs in the walk and the in-process verifiers |
| `docs/architecture/cli/command-completion.md` | Design decisions | `internal/component/config` | "completes its value from that declaration" | agrees | Different subject (pipe keys); `@` completion comes from the reference source |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/config` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | Different subject; no scenario is added |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/config` | "End the historical 4.2 api-flow comparison" | agrees | Different subject |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/config` | "Repair the scoped VPN helper startup race in spec #4" | agrees | Different subject |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "No default: refuse to start Looking Glass unless auth-mode" | agrees | Different subject; M23 changes only the range keys |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "Login form + session cookie (matching the web UI)" | agrees | Different subject |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "Gate the JSON API under the same per-user authentication as HTML pages" | agrees | Different subject |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "Enforce each authenticated user's RBAC profile against the underlying show commands" | agrees | Different subject |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "A browser that presents no credential to the web UI" | agrees | Different subject |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "The shared-secret authentication mode, and the leaf that holds its value" | agrees | Different subject |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | Different subject |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | Different subject |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | Different subject |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "The web and looking glass use the shared" | agrees | Different subject |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "A certificate that cannot be presented never stops ze from starting" | agrees | Different subject; a bad next-hop range keeps today's start behavior of the looking glass |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "the RFC 8522 API under `/.well-known/looking-glass/` answers on every listener" | agrees | Different subject |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Configuration restore uses the active saved filter records in an existing backup" | agrees | A restored config resolves its groups at its own commit; no saved record is added |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "During a live configuration restore, stage the selected configuration with its filter inputs" | agrees | Groups are configuration, staged with it |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Keep the BGP graceful-restart marker beside the database" | agrees | Different subject |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/config` | "A reload that changes the certificate a serving hub's" | agrees | Different subject |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/config` | "An authorized operator can commit the first or a later version" | agrees | Different subject |
| `docs/architecture/fleet-alarms.md` | Design decisions | `internal/component/config` | "For a declared device that has never connected" | agrees | Different subject |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/component/config` | "A Ze release is named YY.WW.DR" | agrees | Different subject |
| `docs/architecture/appliance/self-update.md` | Design decisions | `internal/component/config` | "The automatic update is for Linux only" | agrees | Different subject |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/config` | "The BGP RIB resolves next hops against directly connected networks" | agrees | Different subject |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/config` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an" | agrees | Different subject |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/config` | "A condition-flip rebuild of a direct row (`refeed-local`) is" | agrees | Different subject |
| `docs/architecture/meta/role.md` | Design decisions | `internal/component/bgp/config` | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | Different subject |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/component/bgp/config` | "The RIB owes no order between different prefixes it sends together" | agrees | Different subject; tests of filtered output assert content, not cross-prefix order |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/config` | "Graceful Restart and Long-Lived Graceful Restart use symmetric" | agrees | Different subject |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/config` | "Preserve LLGR_STALE on every further advertisement" | agrees | Different subject |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/config` | "Toward an IBGP neighbour without LLGR" | agrees | Different subject |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `internal/component/bgp/policychain` | "Record the exact count, latest reason and time for each peer" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Refuse the commit: a deny, drop or reject rule" | agrees | Refuse a sole empty definition or only empty groups, qualified by the mixed-list exception |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "One keyword, `none`, may stand alone in any address list" | agrees | Accept explicit nobody alone in lists. Reject empty lists and literal nobody as a key |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "whose own address list is the literal `[ none ]`" | agrees | A deny rule with an explicit nobody list is valid and matches no route |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "is superseded where it refuses a blocking rule" | agrees | A deny condition naming a group containing `none` never triggers on that group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Every named definition a config references by `@name`" | agrees | All eight consumers use the one definition lookup over policy. Only address groups may supply these matches |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "An address group names each source of its members" | agrees | The supported source is `cidr`. No live-reader extension is declared for these consumers |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A list may name a defined empty group alongside other members" | agrees | A preconfigured empty definition adds no addresses beside other members. An edit of the group alone updates the consumer |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A configured object whose name is the word of a child command" | agrees | This changes configuration values only, with no new command name |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The one word typed after `show bgp rib` is an IP form" | agrees | Group references are not query arguments |
| `docs/architecture/api/commands.md` | Design decisions | derived | "it narrows the command's own data, in the daemon or the plugin" | agrees | This does not change pipe processing |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The BGP peers are their own subject, `show bgp peer`, singular as every command is" | agrees | Different subject; policy group resolution adds no command or peer selector change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`show bgp peer` answers the peer rows themselves, a list, not the overview record" | agrees | Different subject; peer row field names and bare `show bgp` data stay unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`show bgp \| summary` answers the BGP summary as the summary command of the other NOSes does" | agrees | Different subject; `show bgp \| summary` and per-peer views stay unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derived | "In `\| text` and `\| table`, the state cell of each peer of `show bgp \| summary` takes the Junos `State\|#Active/Received/Accepted/Damped` form" | agrees | Different subject; `show bgp \| summary` peer state cell formatting and counts stay unchanged |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "A peer with `rib from disable` answers a route refresh" | agrees | Different subject; policy group edits leave ExaBGP route-refresh handling unchanged |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Different subject |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "An ExaBGP script is an ordinary bus endpoint that runs" | agrees | Different subject |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "The routes of a migrated ExaBGP script skip the RIB," | agrees | Different subject |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE delivery at Stage" | agrees | Different subject |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support." | agrees | Different subject |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "Interface and neighbor change re-advertisement runs the first flip immediately," | agrees | Different subject; policy-only group edits use export reconciliation, not interface-event reactions |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "The unit of an interface or neighbor change re-advertisement is" | agrees | Different subject |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "A peer's link scope is published by the watch fan-out," | agrees | Different subject |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "The proposed alarm defaults apply together" | agrees | Different subject; hub changes are limited to looking-glass next-hop-range reload |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "Resource high at reconnect" | agrees | Different subject |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "When a critical alarm becomes visible again" | agrees | Different subject |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "For Force complete on a staged rollout" | agrees | Different subject |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "Add the device Alarms tab" | agrees | Different subject |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "Do not build the fleet interface in ze by default" | agrees | Different subject |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Config: a group under `policy`, and a consumer leaf or key holding `@<name>`

### Transformation Path
1. Parse and store. Adopt the shared type, including the M13 and M23 keys. Remove CoPP's competing literal-only `ze:validate` check. Preserve ordered entries and cumulative inheritance. Store references as written and normalize bare hosts through the shared type. The editor completes the address names in the candidate.
2. Validate the references and the consumer-specific constraints described under Startup and transactions. The foundation's `internal/core/policygroup` is the sole member classifier and resolver. The source sees the whole sibling list at each path. For keyed lists, retain the original member identity through resolution so a zero-contribution group never borrows the next entry's bounds or label.
3. Join `policy` via `ConfigReads` on CoPP, MRT, BGP, RPKI and filter_community. Preserve the BFD, PKI and BGP reads those plugins already have. RIB and filter_prefix already read `policy`, and OSPF (`internal/plugins/ospf/register.go`) and IS-IS (`internal/plugins/isis/register.go`) ALREADY declare `ConfigReads: policy` so their `policy statement` and `prefix-list` chains also receive `policy`-only edits. Register an `InProcessConfigVerifier` (or scoped tree validator) on MRT's registration (`internal/plugins/mrt/register.go`) so `ze config validate` executes `ResolveStatic` on `mrt peer-filter`. Parse the policy delivery before dependent sections regardless of order. Distinguish an absent delivery, a delivered empty root and a missing definition. Never retain a removed definition. In `bgp-rib` (`internal/component/bgp/plugins/rib/config_tx.go`), retain the raw BGP blackhole configuration on `ribConfig` (or re-parse `bgp` alongside `policy`) so a `policy`-only delivery re-resolves blackhole prefixes against the updated policy definitions and triggers `reselectAIGPRoutes()` when effective blackhole rules change. The policy plugin owns the root. The looking glass and command gate read the full tree.
4. Build a definition lookup over that section or the compiler's `InstanceResolver`. The latter takes name then type, while `Registry.LookupData` takes type then name. Neither an unavailable root nor an absent type can cause a panic or match another kind. Resolution uses the candidate being verified, including inactive-node pruning, even for an edit of a group alone. All matches use the precomputed result.

| Consumer | Production path | Both families, `invert yes` and overlap | Explicit nobody and `EmptyComplements` |
|----------|-----------------|-----------------------------------------|----------------------------------------|
| CoPP `trusted-source` | `parseCoppSections` passes the lookup to `parseTrustedSources` and `parseNeighborSources` | Deduplicate identical trusted prefixes, including complemented prefixes from `invert yes`. Preserve independent neighbor rules | Adds no trusted term |
| Dynamic `range` | `config.BGPRemoteRanges` from `resolveDynamicGroup`, `BGPNeighborSources` and the bus path resolver | Keep both families, unique ranges (including complemented prefixes), longest-match selection and GTSM publication per prefix | Present, with no eligible address. No new peer, bus target, CoPP neighbor or GTSM source from this group. A missing range is still an error |
| Blackhole `prefixes` | `blackholecfg.Parse` resolves each configured level before `merge` | Keep coverage, session agreement, defaults, complemented prefixes and cumulative inheritance. Run `applyDefaultCommunity` on actual authorized prefixes | Adds no authorization and alone creates no default agreement |
| Inline `when prefix` | `CompilePrefixEntries` for map and array forms, called by BGP, Loc-RIB and IGP export compilers | Validate every expanded prefix (including each complement prefix from `invert yes`) with `ParsePrefixBounds` against its own entry's bounds; any matching prefix matches | No match from that key (positive condition stays false, never omitted); still refuse reversed `ge > le` |
| `when next-hop` | `compileRouteNextHop` and `compileBGPNextHopCondition` | Any containing prefix (including complemented prefixes) matches. No next hop still fails | Always false when nothing else matches |
| Named prefix-list | `parsePrefixListEntries` from `parsePrefixLists` and `conditionEntries` | Validate every expanded prefix (including each complement prefix from `invert yes`) with `ParsePrefixBounds` against the entry's bounds; any matching entry matches | No match from this entry; preserve other entries; still refuse reversed `ge > le` |
| MRT `peer-filter` | `ParseConfig`, `verifyMRTConfig` (`InProcessConfigVerifier`), and `runEngine` stage resolved prefixes and a presence flag. `shouldRecord` tests containment in place of exact `peerSet` lookup | Both directions retain existing direction and stream checks. A match writes once | Presence flag stays set so zero peer messages are recorded (NEVER fails open to all peers). Preserve state changes and the independent RIB dump. An absent filter still selects every peer |
| LG `next-hop-range` | `ExtractLGNextHopRanges` at scoped validation, hub startup and reload | Retain both limits of 256 written keys and 256 expanded ranges (including complemented prefixes), mapped-address refusal, required names, duplicate-range refusal naming both keys and longest-prefix labeling | No label from this key |

5. Preserve the distinction between absent, invalid, explicit nobody (`LiteralNone` / `NobodyGroups`) and `Resolution.EmptyComplements` through each reader. In the dynamic range path replace the length-only refusals in both `resolveDynamicGroup` and `BGPNeighborSources` with the shared result's presence, nobody and empty-complement checks. A valid dormant template still passes the other dynamic-group checks. Any peer previously admitted only by removed ranges must lose eligibility on accepted reconcile. Never emit a wildcard to represent no address.
6. On an edit of `policy` alone, compare the old and new effective memberships for affected consumers. Recompile affected import and export conditions (BGP, Loc-RIB, and OSPF/IS-IS export policies which already read `policy`). Re-resolve `bgp-rib` blackhole authorization from the retained raw BGP blackhole config alongside the updated `policy` section and reselect when effective blackhole rules change. Use the updated import policy on the next UPDATE for each route. Keep earlier import decisions until then. Reconcile existing exports after commit through the current export reconciliation path. A rollback publishes neither UPDATEs nor withdrawals. Include static peers and dynamic templates, including instantiated members. A template whose admission ranges changed must reach the dynamic reconcile even with identical raw BGP text. Use the full candidate in file-backed and fileless transactions. The standalone BGP-only reader cannot resolve a group without the policy section. It refuses such a request.
7. Journal changes through acceptance, including restoring the previous MRT configuration if a later apply fails. Do not restart an unrelated peer. A change to a compiled prefix condition does not depend on the external-filter export notice. Preserve that notice for actual changed plugin definitions. The LG reload re-extracts labels even if the environment block did not change. After a failed transaction every reader keeps or recovers the previous accepted membership.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Policy chain ↔ group | `InstanceResolver` over `Registry.LookupData` | Yes, read |
| Engine ↔ forked BGP plugins | the `policy` section over `ConfigReads` | foundation |
| Always-on config ↔ BGP | the range reader stays in `internal/component/config` | Yes, its header |

### Changed-Wire Census

**Search evidence:** scope `cmd`, `internal`, `test`, `etc`, `docs` (2026-12-12). Terms: `BGPRemoteRanges(`, `BGPNeighborSources(`, `dynamicGroupRanges(`, `blackholecfg.Parse`, `CompilePrefixEntries(`, `compileRouteNextHop`, `compileBGPNextHopCondition`, `parseOneEntry`, `PeerFilter`, `ExtractLGNextHopRanges`. Positive controls: `resolve.go` calling `BGPRemoteRanges` (found), `filter_community/filter_community.go` calling `blackholecfg.Parse` (found). No RPC or plugin message changes; BGP UPDATEs are unchanged in format.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Config `range` holding `@group` | writer | the operator; `test/plugin/bgp-dynamic-range-address-group.ci` | YANG | New |
| Config `range` holding `@group` | reader | `config.BGPRemoteRanges` from `resolve.go`, `BGPNeighborSources` from CoPP, `bus_participants.go` | grep | Changed; `dynamicGroupRanges` replaced by the one reader |
| Config `blackhole prefixes` holding `@group` | writer | the operator | YANG | New |
| Config `blackhole prefixes` holding `@group` | reader | `blackholecfg.Parse` from RIB `parseBlackholeConfig`, RPKI `parsePeerActions`, filter_community `parseBlackholeAgreements`, `cmd/announce/blackhole_agreement.go`, RPKI `collectRPKIPeerConfigDiagnostics` and filter_community `blackholeWithheldFindings` | six callers in production | Every caller supplies the lookup, including both diagnostics from the same pruned tree as BGP. Report parse failures instead of silently substituting no agreements |
| Config `when prefix`/`when next-hop` holding `@group` | writer | the operator; `test/plugin/policy-statement-address-group.ci` | YANG | New |
| Config `when prefix`/`when next-hop` holding `@group` | reader | `policy.CompilePrefixEntries`, `compileRouteNextHop`, `policychain` twins | read | Changed |
| Config prefix-list `prefix @group` | writer | the operator; `test/plugin/prefix-list-address-group.ci` | YANG | New |
| Config prefix-list `prefix @group` | reader | `filter_prefix` `parsePrefixLists`, `conditionEntries` | read | Changed |
| Config `trusted-source`, `peer-filter`, `next-hop-range` holding `@group` | writer | the operator | YANG | New |
| Config `trusted-source`, `peer-filter`, `next-hop-range` holding `@group` | reader | copp `parseTrustedSources`; mrt `New`; `ExtractLGNextHopRanges` | read | Changed |

### Literal inputs and repository conversion

The changed input contract also covers every literal. Search terms for the writers were `trusted-source`, `ip dynamic`, `range`, `blackhole`, `prefixes`, `when`, `next-hop`, `prefix-list`, `prefix`, `peer-filter` and `next-hop-range`. The following positive controls pin the paths. A spelling search alone cannot prove all instances conform. In the implementation phase enumerate the changed schema paths, read the parsed configuration and validate every affected config, example, test fixture and generated input against the shared member rule. Record the discovered paths and dispositions before editing fixtures. Convert all previously positive noncanonical examples in the same phase, keep original negative cases and prove the refusal. Send changed test expectations to the independent test judge.

| Input | Current producer and reader | Disposition |
|-------|-----------------------------|-------------|
| M5 | `test/firewall/copp-trusted.ci`, `ze-copp-conf.yang` string with prefix validator, `parseTrustedSources` | Preserve canonical entries and reject host bits at the shared walk |
| M11 | `test/parse/bgp-dynamic-peer-group.ci`, `ze-bgp-conf.yang` remote range, `appendBGPRange`, `dynamicGroupRanges` | A parsed range with host bits cannot survive as a range or silently disappear |
| M12 | `test/plugin/bgp-blackhole-honor.ci`, `test/interop/scenarios/bgp-rfc7999-blackhole-frr/ze.conf`, `ze-rib.yang` prefix strings, `parseLevel` | Replace masking with refusal at each layer |
| M13 and M15 | `test/parse/prefix-list-config.ci`, `test/parse/policy-statement.ci`, `docs/guide/bgp-policy.md`, `ze-policy-conf.yang` and `ze-filter-prefix.yang` family unions | Both reach `ParsePrefixBounds`. Reject host bits before matching, including standalone calls. Preserve exact and bounded matches |
| M14 | `ze-policy-conf.yang` string list and `docs/guide/route-policy.md` | Replace masking by both next-hop compilers with the shared check |
| M16 | `internal/plugins/mrt/register_test.go` peer-filter array, `ze-mrt-conf.yang` string list | Preserve bare host identity. Replace the runtime skip with a refusal. Accept canonical networks by containment |
| M23 | `test/plugin/lg-named-next-hop.ci` and `docs/guide/looking-glass.md`, `ze-lg-conf.yang` prefix key | Remove masking. `config/lg_next_hop_ranges_test.go` currently expects `203.0.113.9/24` to succeed. Keep the nested-range proof with the network key and add the refusal with the repair. In that file and `lg/nexthop_ranges_test.go`, prove a duplicate with two different keys that expand to the same canonical prefix, and retain a separate refusal for `198.51.100.1/24` |

### Integration Points
- `policy.InstanceResolver` with type `address-group`
- `config.BGPRemoteRanges`, `config.BGPNeighborSources`, `blackholecfg.Parse` - gain a group lookup argument
- `registry.Registration.ConfigReads` - `policy` on CoPP, filter_community, RPKI, MRT and the BGP plugin

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers | Yes | Groups reach readers as config or through the resolver |
| No unintended coupling | Yes | No consumer imports the policy component beyond what it imports today |
| No duplicated functionality | Yes | `dynamicGroupRanges` is removed in favor of the one reader |
| Zero-copy preserved where applicable | Yes | Resolution at compile time; match checks allocate nothing |
| Registration over hardcoding, outbound | Yes | No list of consumer leaves |
| Registration over hardcoding, inbound | Yes | Searched the compilers and parsers above; none learns a group name list |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | A fileless loader can resolve a group from the full candidate | `reactor_api.go` uses the operation's tree loader | Supply both delivered sections on every fallback or refuse a missing lookup | `loadPeersFullOrTree` and `createTreeReloadFunc` inspection | confirmed |
| A-2 | Route conditions accept a resolver | `policy/rib_compile.go` creates one | Add a checked registry lookup | `compileRouteChain` inspection. Also check absence before type assertion | confirmed |
| A-3 | All current examples are canonical | LG tests explicitly accept host bits | Convert the positive fixtures and add refusal tests as listed above | Literal census | broken |
| A-4 | A filter change event recompiles all chains | `onFilterDefinitionChanged` only covers external filter changes on export | Check the next inbound UPDATE against the edited group and verify post-commit export reconciliation separately | Reactor inspection and AC-14 | broken |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A prefix-list group with members longer than `le` | refusal surprises the operator | The refusal names the member, the group, the entry and both fixes (raise `le`, or split the group) |
| R-2 | A present MRT filter selects every peer after a change to `none` | A dump contains updates from any peer | Keep the presence flag independent of the expanded length. Verify AC-8 |
| R-3 | A dynamic range widened by a group admits unintended sources | sessions from unexpected addresses | The range is exactly the group's members; `show bgp` lists the resolved ranges |
| R-4 | Host-bit refusals break configs accepted today | commit refused after upgrade | A-3 conversion; the fix line names the masked prefix |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Routes filtered wrongly, a dynamic peer refused or admitted, a blackhole authorized wrongly |
| How is it reverted? | One commit per consumer phase |
| Who else touches this path? | The foundation supplies the lookup. The forwarding spec supplies the other typed groups. Neither adds a local namespace |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A prefix-list entry `prefix @customers le 24` on a peer's import chain, a peer announcing routes | → | `parsePrefixLists`, the filter | `test/plugin/prefix-list-address-group.ci` |
| `when prefix @customers` and `when next-hop @transit` in a statement | → | `CompilePrefixEntries`, the next-hop compilers | `test/plugin/policy-statement-address-group.ci` |
| A dynamic group `range @branches` | → | `BGPRemoteRanges`, the reactor's dynamic groups | `test/plugin/bgp-dynamic-range-address-group.ci` |
| `blackhole prefixes @victims` | → | `blackholecfg.Parse` | `test/plugin/blackhole-prefixes-address-group.ci` |
| `control-plane-protection bgp trusted-source @noc` | → | `parseTrustedSources`, the CoPP table | `test/firewall/copp-trusted-source-address-group.ci` (needs-linux) |
| `mrt peer-filter @upstreams` | → | MRT `New` | `test/plugin/mrt-peer-filter-address-group.ci` |
| `environment looking-glass next-hop-range @ix name IX` | → | `ExtractLGNextHopRanges` | `test/parse/lg-next-hop-range-address-group.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `customers` contains `203.0.113.0/24` and `2001:d00::/24`. Import accepts matches of list `pl` with entry 10 `prefix @customers` and `le 26`, rejecting the rest | For each family accept the network and contained /25 and /26 into the RIB. Reject a contained /27 and an outside /25 | Literal entries keep the same bounds |
| AC-2 | Replace the IPv6 prefix by `2001:db8:c::/48` and omit both bounds | Match exactly the /24 and /48. Neither a /25 nor a /49 matches | More specifics may match another entry |
| AC-3 | Apply `le 26` to AC-2, then try `ge 48`. Separately try `le 16` on an IPv4 /24, and try `le 24` on an inverted group `cidr [ 192.0.2.1/32 ]; invert yes;` (whose complement includes prefixes longer than /24) | Refuse each entire candidate even when the list is unused. Identify `policy prefix-list pl entry 10`, the group, the offending member (including the offending complement prefix) and bound, and offer separate groups, exact matches, or raising the bound | No partial family expansion |
| AC-4 | Repeat AC-1 through AC-3 with inline `when prefix @customers` and the same bounds in both BGP and route-policy chains | Same positive matches and refusals at the statement path. An adjacent key keeps its own bounds | Literal keys retain their meaning |
| AC-5 | `when next-hop @transit` with `transit` = 192.0.2.0/28 | A route with next hop 192.0.2.5 matches; one with 192.0.2.17 does not | Literal next-hop prefixes |
| AC-6 | Dynamic group `range [ @branches ]`, `branches` = 10.20.0.0/16, 2001:db8:20::/48 | A session from 10.20.3.4 and one from 2001:db8:20::9 are accepted into the group; CoPP's neighbor set holds both prefixes; GTSM publishes one source per prefix | Literal ranges |
| AC-7 | `range [ @empty ]` with no other range | Refused as a dynamic group with no range, naming the group and the fix | A group with members |
| AC-8 | `mrt peer-filter [ @upstreams ]` covers `192.0.2.0/30` and `2001:db8::/64`. Observe messages in both directions from inside and outside. Empty the definition, then set `cidr [ none ]` instead | Only covered messages pass, once per match. Refuse the empty edit and preserve the old selection. Accept explicit nobody and record no peer messages | State changes and RIB dumps remain independent. An absent filter still selects every peer |
| AC-9 | `blackhole prefixes [ @victims ]`, `victims` = 198.51.100.0/24 | A BLACKHOLE route for 198.51.100.7/32 from that peer is honored; one for 203.0.113.1/32 is not authorized | Literal prefixes |
| AC-10 | `trusted-source [ @noc ]` with `noc` = 192.0.2.0/24 | The CoPP table accepts TCP 179 from 192.0.2.10 and keeps dropping 198.51.100.10 (not a neighbor) | The neighbor sources CoPP derives |
| AC-11 | `next-hop-range @ix name IX`, `ix` = 192.0.2.0/24, 2001:db8:ff::/64; another entry `192.0.2.0/24 name Other` | The first alone: the looking glass labels next hops in both ranges `IX`; with the second: refused naming both entries and the shared range | Literal ranges; distinct ranges |
| AC-12 | `next-hop-range @missing name X` plus working LG and another service | Strict paths refuse with the path, name and fix. Startup omits the labels block with `doctor-service-not-started`. LG and the other service still run | Valid keys after correction |
| AC-13 | At every M path try `198.51.100.7/24`, `2001:db8::7/64`, their canonical forms and bare hosts | Refuse the first two with exact repair commands preserving key children. Accept networks and normalize bare hosts to /32 and /128. Exercise direct readers too | No masked or dropped bad inputs |
| AC-14 | Edit only a group used by all eight paths. Repeat on file and fileless reload, then inject a failure after MRT applies | Existing exports, dynamic eligibility, GTSM, bus, CoPP, agreements, MRT and labels reflect the committed change. An already imported route retains its previous decision until its next UPDATE, which must use the edited group. The failed transaction restores the previous policy and emits no UPDATE or withdrawal | Unrelated peers keep their sessions |
| AC-15 | `mrt peer-filter not-an-address` (literal) | Refused at commit | Today it is dropped and the filter silently narrows |

| AC-16 | Each list containing a literal and empty `@standby`, then populated by editing only that group. Repeat for keyed lists and for only empty references | Accept mixed lists before and after. Only literal matches at first, then both. Reject only-empty lists, written empty lists and an empty group alone in a scalar entry even beside another entry | Unused empty definitions survive |
| AC-17 | Explicit `none`, `@quarantine` holding `cidr [ none ]`, and `@empty-cover` holding `cidr [ 0.0.0.0/0 ]; invert yes;` (`Resolution.EmptyComplements`) at each of the eight positions including deny conditions, MRT `peer-filter` and prefix bounds. Try literal keys and mixed literal `none` too | Apply the explicit nobody and `EmptyComplements` column above across all eight consumers so none fails open (MRT records zero peer messages, dynamic range admits zero peers, blackhole authorizes nothing, positive conditions stay false, LG adds no label, reversed `ge > le` still fails). Accept the group beside other entries including empty groups. Refuse literal keys of `none` and mixed literal `none` | Independent neighbor and inherited grants still apply |
| AC-18 | A missing, excluded, or test-fixture wrong-kind / live-source (`policygroup.RegisterSource` test fixture) group at each path. Exercise validation (including `ze config validate` on MRT), commit, reload and cold start; also verify VPP startup pruning of kernel-only `bgp/.../connection/ttl` | All strict paths refuse (with live-source and wrong-kind checks self-contained via registered test fixtures, requiring no undeclared dependency on other consumer specs). Startup follows the table above, preserving the original cause. Verify the three peer scopes separately (including `bgp/group[*]/peer[*]` nested wildcard removal and `excludedAncestor` parent subsumption), global `bgp/blackhole/prefixes` and both essential policy refusals, VPP `connection/ttl` pruning preserved (since `bgp` does not set `HoldsBoot: true`), and isolated MRT, CoPP and label failures. Correcting a held configuration recovers just its dependents | Unaffected peers and services when startup succeeds |
| AC-19 | A group in inherited and peer-specific blackhole authorization. Remove one grant, then apply explicit nobody to the last one without an explicit community | The six readers agree before and after. No default agreement remains without authorized prefixes. A parse error reaches diagnostics | An independent inherited grant survives a local nobody |
| AC-20 | Complete and store a reference in each position, reopen it after a membership edit and inspect the persisted tree | Offer only address groups. Keep the written name and the original key children. Resolve duplicate overlaps once per semantic match. LG still rejects identical expanded ranges | Separate conditions keep their individual bounds |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Filters customer routes by a group with a length bound | config → filter_prefix → chain → RIB | `test/plugin/prefix-list-address-group.ci` |
| 2 | Lets branch routers peer dynamically from a group | config → range reader → reactor | `test/plugin/bgp-dynamic-range-address-group.ci` |
| 3 | Records MRT for upstreams only | config → MRT | `test/plugin/mrt-peer-filter-address-group.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestPrefixListEntryGroupBounds`, `TestPrefixListEntryGroupUnmeetableBound`, `TestPrefixListInvertedGroupBounds` (`filter_prefix`) | AC-1 to AC-3 (including `invert yes` complement prefix bounds and `EmptyComplements`) | |
| `TestCompilePrefixEntriesGroup`, `TestCompilePrefixEntriesInvertedGroupBounds`, `TestRouteNextHopGroup` (`internal/component/policy`); `TestBGPPrefixConditionGroup`, `TestBGPNextHopConditionGroup` (`policychain`) | AC-4, AC-5 (including `invert yes` complement prefix bounds and OSPF/IS-IS policy recompile on `policy`-only edits) | |
| `TestBGPRemoteRangesGroup`, `TestBGPRemoteRangesEmptyGroup` (`internal/component/config`); `TestBusParticipantsUseOneReader` (`bgp/config`) | AC-6, AC-7 | |
| `TestMRTPeerFilterContainment`, `TestMRTPeerFilterEmptyGroup`, `TestMRTPeerFilterEmptyComplementMatchesZeroPeers`, `TestMRTPeerFilterRefusesNonAddress`, `TestMRTInProcessConfigVerifier` | AC-8, AC-15, AC-17, AC-18 | |
| `TestBlackholeGroup`, `TestRIBPolicyOnlyReloadBlackhole` (`blackholecfg`, `bgp/plugins/rib`) | AC-9, AC-14, AC-19 | |
| `TestTrustedSourceGroup` (`copp`) | AC-10 | |
| `TestLGNextHopRangeGroup`, `TestLGNextHopRangeUnknownGroup`, `TestLGNextHopRangeBoundCountsResolved` | AC-11, AC-12 | |
| `TestHostBitsRefusedInFormerlyMaskedLeaves` | AC-13 | |
| `TestAddressGroupSiblingMembership`, `TestAddressGroupNoneByShape`, `TestEmptyComplementBGPPolicy`, `TestAddressGroupKeyRoundTrip` | AC-16, AC-17, AC-20 at all eight paths | |
| `TestAddressGroupStartupScopes`, `TestNestedKeyedServiceBlock`, `TestBGPGlobalBlackholeBootHoldPreservesVPPTTLPruning` | AC-12 and AC-18 (`entryBlockPrefix`, `registerBlock`, `Tree.RemovePath`, `excludedAncestor`, and VPP `connection/ttl` pruning alongside `policy` `HoldsBoot: true`) | |
| `TestBlackholeAgreementReaders`, `TestGroupEditRollback` | AC-19 and AC-14, including diagnostic and command paths | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Written LG keys, expanded ranges independently | 0-256 | 256 | N/A, zero expanded via explicit nobody | 257 |
| Either explicit bound for a member of length L | L to 32 or 128 | 32 IPv4, 128 IPv6 | L minus one when L is positive | 33 or 129 respectively |
| Both bounds | L ≤ ge ≤ le ≤ family maximum | ge equal to le including 0 on /0 | le below ge | ge above le |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `prefix-list-address-group`, `policy-statement-address-group`, `bgp-dynamic-range-address-group`, `blackhole-prefixes-address-group`, `mrt-peer-filter-address-group` | `test/plugin/` | AC-1, AC-4 to AC-9 | |
| `copp-trusted-source-address-group` | `test/firewall/` (needs-linux) | AC-10 | |
| `lg-next-hop-range-address-group`, `bgp-host-bits-refused` | `test/parse/` | AC-11 to AC-13 | |
| `prefix-list-address-group-edit` | `test/reload/` | AC-14 | |
| `bgp-address-group-startup`, `bgp-address-group-siblings` | `test/parse/` | AC-15 to AC-18, AC-20. Run the actual daemon with a healthy control service and check startup and doctor reports | |
| `blackhole-prefixes-address-group`, `lg-next-hop-range-address-group` | `test/plugin/` | AC-19 and AC-11 including actual labels shown | |
| `bgp-address-group-recovery` | `test/reload/` | AC-14, AC-18. Restore held peers and verify membership changes without a daemon restart | |

### Interop Tests (Scope: protocol)
N-A: no protocol encoding, state machine or negotiation changes. The groups change which configured prefixes a filter or a range holds; the filters and the dynamic-group accept path are unchanged, and the functional tests assert the UPDATEs and sessions they produce.

## Subsystems changed
- `internal/plugins/copp` - `trusted-source` resolves `@group`; the CoPP plugin reads the `policy` section
- `internal/component/config` - the one reader of a dynamic group's `range` resolves `@group`; the looking glass's next-hop ranges take a group
- `internal/component/bgp/config` - the dynamic-group resolve and the bus participants read ranges through the one reader
- `internal/component/bgp/blackholecfg` - blackhole `prefixes` resolves `@group`
- `internal/component/bgp/plugins/filter_community` - hands the groups to the blackhole parse
- `internal/component/bgp/plugins/cmd/announce` - hands the groups to the blackhole parse
- `internal/component/policy` - the route-policy `prefix` and `next-hop` conditions resolve `@group`
- `internal/component/bgp/policychain` - the BGP `prefix` and `next-hop` conditions resolve `@group`
- `internal/component/bgp/plugins/filter_prefix` - a prefix-list entry naming a group expands per member
- `internal/plugins/mrt` - `peer-filter` takes groups and matches by containment
- `internal/component/lg` - the next-hop-range key takes the shared member type
- `internal/component/bgp/yang` - `range` takes the shared member type
- `internal/component/bgp/plugins/rib` - `ze-rib.yang` blackhole prefixes and RIB authorization (including retaining raw blackhole config for `policy`-only reloads)
- `internal/component/bgp/plugins/rpki` - RPKI config and diagnostics resolve the same grants
- `internal/component/bgp/plugin` - the BGP plugin adds `policy` to its `ConfigReads`
- `internal/component/bgp/reactor` - policy reload and export reconciliation on `policy`-only group edits
- `cmd/ze/hub` - looking-glass next-hop-range reload re-extraction on `policy`-only group edits

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | the eight leaves and keys take the shared type |
| YANG validation constraints | Yes | the shared type |
| YANG custom validators | Yes | Bounds on expanded members and scoped LG validation after reference checking. Retire the competing CoPP validator |
| CLI commands/flags | No | none |
| CLI grammar (keyword before value) | N-A | no command |
| Editor autocomplete | Yes | `@` offers groups |
| Functional test for new RPC/API | N-A | no RPC |
| Pipe completeness | N-A | no command |
| Env var registration | No | config only; `next-hop-range` has no env form |
| Doctor check for runtime dependencies | N-A | none |
| Doctor code per problem class | Yes | Reuse `doctor-service-not-started` for service exclusions and the existing peer reporting path for held peers. Exercise both agreement diagnostics |
| Prometheus counters/metrics | No | none |
| BGP family surface | N-A | no family |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature? | Yes | the address-group `features/` entry |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md` |
| 3 | CLI command added/changed? | No | - |
| 4 | API/RPC added/changed? | No | - |
| 5 | Plugin added/changed? | Yes | Policy delivery, service exclusions and startup in `docs/architecture/core-design.md` |
| 6 | Has a user guide page? | Yes | `docs/guide/bgp-policy.md`, `docs/guide/route-policy.md`, `docs/guide/mrt-analysis.md` under Daemon MRT Recording, `docs/guide/looking-glass.md`, `docs/guide/firewall.md` |
| 7 | Wire format changed? | No | - |
| 8 | Plugin SDK/protocol changed? | No | - |
| 9 | RFC behavior changed? | No | - |
| 10 | Test infrastructure changed? | No | - |
| 11 | Affects daemon comparison? | Yes | `docs/comparison.md`: named prefix sets in prefix-lists |
| 12 | Internal architecture changed? | Yes | `docs/architecture/core-design.md` (policy filter chain) |
| 13 | Route metadata keys? | No | - |
| 14 | Prometheus counters? | No | - |
| 15 | Registered inventory changed? | No | - |
| 16 | Changed source referenced by doc anchors? | Yes | `./le spec citation anchors spec plan/post-release/features/spec-address-group-consumers-2-bgp-policy.md` per phase |
| 17 | Existing docs show examples for this area? | Yes | prefix-list examples gain a group entry |

## Design presentation

### What changes

A single group can select routes, next hops, dynamic peers, blackhole authorizations, trusted sources, recorded peers and looking-glass labels. Edit the group once to change all its uses together. A mixed-family group works when every member satisfies the written length bounds.

Changing a group follows the usual BGP policy timing. Existing exports
reconcile on commit. Each import uses the changed group on its next UPDATE.

### Before and after

1. Replace repeated entries with `policy { address-group customers { cidr [ 203.0.113.0/24 2001:d00::/24 ]; } prefix-list customers-in { entry 10 { prefix @customers; le 26; } } }`. A /48 cannot satisfy that limit. Split the groups for separate limits or omit the bound for exact matches.
2. Replace copied ranges with `range [ 10.20.0.0/16 @standby ];`. Define `policy { address-group standby { } }` first. Add members later without editing the peers.
3. Change `mrt { peer-filter [ 192.0.2.1 192.0.2.2 ]; }` to `mrt { peer-filter [ @upstreams ]; }`. A typo such as `192.0.2.300` now prevents the change.
4. For a network authorization use `blackhole { prefixes [ 198.51.100.0/24 ]; }`. To authorize a single host write `198.51.100.7`. The ambiguous `198.51.100.7/24` now fails validation.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Expanding groups into stored prefix-list entries | The ruling forbids copying a group into entries by hand or by a converter |
| Bounds carried by the group | The ruling: the bounds are the entry's |
| Keeping masking in the formerly lenient leaves | The shared type's member rule refuses host bits; a silently changed prefix is a wrong value |
| `next-hop-range` left out as a display label | The looking glass matches next hops by containment to pick the label, which is the ruling's address match |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| 1 | Scope of startup protection | `HoldsBoot` protects all of `policy` against data-plane pruning. Invalid definitions still follow their scoped error path. | Decided 2026-12-12, decision 6 |

## Implementation Steps

1. **Phase: Wiring** - add policy reads on CoPP, filter_community, RPKI, MRT and BGP. Write failing startup and transaction tests, add the scoped registrations and check the service matcher (AC-18).
2. **Phase: policy conditions and prefix-lists** (AC-1 to AC-5, AC-14).
3. **Phase: ranges** - the one reader with groups; `dynamicGroupRanges` deleted (AC-6, AC-7).
4. **Phase: blackhole, CoPP, MRT** (AC-8 to AC-10, AC-15).
5. **Phase: looking glass** (AC-11, AC-12).
6. **Phase: host bits** - finish the repository conversion and demonstrate all positions, startup scopes, six agreement callers, edit and rollback together (AC-13 to AC-20).

Each phase edits the pages its change makes wrong before the next starts.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| One resolution | Every group read goes through the core leaf |
| No silent skip | No reader drops a member it cannot read |
| Ruling 2 | Bounds come only from the entry |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Prefix-list groups | `test/plugin/prefix-list-address-group.ci` |
| Ranges | `test/plugin/bgp-dynamic-range-address-group.ci` |
| LG | `test/parse/lg-next-hop-range-address-group.ci` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Fail-open | A present match that resolves to nobody must never become a missing condition, filter, range or grant |
| Input validation | Host bits, unknown groups, unmeetable bounds |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| A-1 or A-2 broken | Back to DESIGN with the judge |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The policy registry already carries every `policy` list to the compilers; a group is one more data list.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Expansion per member with the entry's bounds | group-level bounds | Ruling 2 |
| Containment for MRT | exact addresses only | A member can be a network. Bare hosts retain exact matching |
| LG in scope | display-only exemption | It is a containment match |
| Empty group never widens | read as no filter | Fail-safe and exact |

## Known Limitations
- These positions require configuration-only groups. DNS and URL sources can change without recompiling a policy or reconciling peers, so the reference check refuses them.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present
- [ ] No code snippets
- [ ] Subsystems changed names directories, not files
- [ ] AC-N rows carry testable assertions

### Goal Gates (MUST pass)
- [ ] AC-1..AC-20 all demonstrated
- [ ] `./le test functional plugin`, `./le test functional parse`, `./le test firewall` and the scoped package tests (`-tags ze_bgp`) run by the main thread
- [ ] Every A-N confirmed or broken

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A: no protocol change)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove plan/post-release/features/spec-address-group-consumers-2-bgp-policy.md` only

---

## Implementation Summary

### What Was Implemented
- **Shared `policy:address-member` adoption across all eight BGP/policy/MRT/CoPP/LG paths:**
  - **M5 (`control-plane-protection bgp trusted-source`):** Adopted `policy:address-member`, removed the competing literal-only validator, added `policy` to CoPP's `ConfigReads`, registered CoPP's service block, and deduplicated resolved prefixes (including `invert yes` complements) while preserving independent BGP neighbor sets (`internal/plugins/copp/`).
  - **M11 (`bgp group * connection remote range`):** Adopted `policy:address-member`, extended `config.BGPRemoteRanges` and `config.BGPNeighborSources` with `policygroup.Lookup`, deleted the duplicate lenient `dynamicGroupRanges` reader in `internal/component/bgp/config/bus_participants.go`, added `policy` to BGP's `ConfigReads`, and wired `policy`-only reload reconciliation for dynamic templates, GTSM, bus participants, and CoPP (`internal/component/config/`, `internal/component/bgp/config/`, `internal/component/bgp/plugin/`, `internal/component/bgp/reactor/`).
  - **M12 (`bgp [group [peer]] blackhole prefixes`):** Adopted `policy:address-member`, updated `blackholecfg.Extract`, `Raw.Resolve`, and `Parse` to resolve each inheritance level before merging, added `policy` to `ConfigReads` on `bgp-rpki` and `bgp-filter-community`, retained raw blackhole config on `bgp-rib` for `policy`-only reload reselection, and aligned all six callers (`bgp-rib`, `bgp-rpki`, `bgp-filter-community`, `cmd/announce`, and both RPKI and community-filter doctor checks) to resolve from the same pruned tree and report parse errors (`internal/component/bgp/blackholecfg/`, `internal/component/bgp/plugins/rib/`, `internal/component/bgp/plugins/rpki/`, `internal/component/bgp/plugins/filter_community/`, `internal/component/bgp/plugins/cmd/announce/`).
  - **M13 & M14 (`policy statement * rule * when prefix` and `when next-hop`):** Adopted `policy:address-member` on both inline prefix keys and next-hop leaf-lists; extended `policy.CompilePrefixEntries`, `ExpandPrefixBounds`, `CompileNextHopPrefixes`, and BGP `policychain` twins to resolve `@group` via `InstanceResolver`, check every member and `invert yes` complement against each key's own `ge`/`le` bounds, refuse reversed `ge > le` even on zero-prefix resolutions, keep positive conditions present and false on `none` / `EmptyComplements`, and validate unattached statements via original-tree validation (`internal/component/policy/match_prefix.go`, `internal/component/policy/match_route.go`, `internal/component/policy/validate_statement.go`, `internal/component/bgp/policychain/`).
  - **M15 (`policy prefix-list * entry * prefix`):** Adopted `policy:address-member`, expanded each `@group` entry (including `invert yes` complements) across IPv4 and IPv6 through `ExpandPrefixBounds`, added original-tree validation for unattached prefix-lists (`internal/component/bgp/plugins/filter_prefix/validate.go`), and wired `policy`-only group edits into BGP export reconciliation while retaining next-UPDATE-only import timing and rollback safety (`internal/component/bgp/plugins/filter_prefix/`, `internal/component/bgp/reactor/`).
  - **M16 (`mrt peer-filter`):** Adopted `policy:address-member`, replaced exact `peerSet` lookup and silent invalid-entry dropping with prefix containment over resolved prefixes plus an explicit `PeerFilterSet` presence flag so `none` and `EmptyComplements` fail closed (recording zero peer messages while preserving state changes and RIB dumps), added `policy` to MRT's `ConfigReads`, registered `verifyMRTConfig` (`InProcessConfigVerifier`) and MRT's service block, and moved MRT reloads onto `sdk.ConfigTx` with full rollback restoration (`internal/plugins/mrt/`).
  - **M23 (`environment looking-glass next-hop-range`):** Adopted `policy:address-member` on the list key, expanded `@group` keys into per-member labeled ranges in `ExtractLGNextHopRanges`, enforced the 256-entry ceiling independently on written keys and expanded ranges, refused duplicate canonical ranges naming both keys, refused host bits with key-preserving `rename` fixes, and re-extracted labels on `policy`-only hub reloads (`internal/component/config/lg_next_hop_ranges.go`, `internal/component/lg/`, `cmd/ze/hub/`).
  - **Scoped startup & boot-hold boundaries:** Extended `internal/component/config/service_blocks.go` for multi-wildcard nested service blocks (`bgp/group[*]/peer[*]`), registered `bgp/peer[*]`, `bgp/group[*]`, `bgp/group[*]/peer[*]`, `mrt`, and `control-plane-protection`, kept LG's narrower `next-hop-range` block, kept `policy` `HoldsBoot: true`, and protected global `bgp/blackhole/prefixes` with a narrow boot-hold check without setting `HoldsBoot: true` on `bgp` (preserving VPP startup pruning of kernel-only `bgp/.../connection/ttl`).
- **Final polish:** Unexported three internal helpers flagged by `./le repo check` (`validateRawPrefixBounds` and `compilePrefixEntriesAt` in `internal/component/policy/match_prefix.go`, and `parseConfigWithGroups` in `internal/plugins/mrt/register.go`), cleaned spec citations, and added `website/changes/fragments/address-group-consumers-2-bgp-policy.md`.

### Bugs Found/Fixed
- `dynamicGroupRanges` in `internal/component/bgp/config/bus_participants.go` duplicated `BGPRemoteRanges` and silently skipped unparseable entries; deleted and replaced with `config.BGPRemoteRanges`, covered by `TestBusParticipantsUseOneReader`.
- `internal/plugins/mrt/component.go` silently dropped non-address `peer-filter` entries instead of refusing them, and `internal/plugins/mrt/register.go` did nothing on transaction rollback; replaced with strict `policygroup.ResolveStatic` validation (`verifyMRTConfig`) and `sdk.ConfigTx` rollback restoration, covered by `TestMRTPeerFilterRefusesNonAddress`, `TestMRTInProcessConfigVerifier`, and `TestMRTPeerFilterTransactionRollback`.
- `internal/component/bgp/plugins/rpki/doctor.go` previously discarded `blackholecfg.Parse` errors; updated to read `policy` from the same pruned tree and surface parse errors as diagnostics, covered by `TestDoctorCheckRPKIBlackholeAddressGroupAndParseError` and `TestBlackholeAgreementReaders`.
- `internal/component/config/lg_next_hop_ranges_test.go` previously expected non-canonical host bits (`203.0.113.9/24`) to be masked and accepted; converted to canonical prefix for the nested-range test and added explicit host-bit refusal checks (`TestExtractLGNextHopRangesRefusesHostBits`, `TestNextHopRangeRefusesHostBits`, `test/parse/bgp-host-bits-refused.ci`).

### Documentation Updates
- `features/policy-address-group.md` — updated `Scope gaps`, `Components`, description, and `<!-- source: -->` anchors for all eight BGP/policy/MRT/CoPP/LG consumers.
- `docs/guide/configuration.md` — documented static CIDR `@group` adoption, bare-host normalization, and host-bit refusals across the eight consumer leaves.
- `docs/guide/bgp-policy.md` — documented `@group` in `prefix-list` entries (bounds, `invert yes`, `EmptyComplements`, unattached validation) and blackhole prefixes (`<!-- source: internal/component/policy/match_prefix.go -->`, `<!-- source: internal/component/bgp/plugins/filter_prefix/config.go -->`).
- `docs/guide/route-policy.md` — documented `when prefix` and `when next-hop` `@group` expansion, bounds checking, `invert yes` complements, and `none` / `EmptyComplements` (`<!-- source: internal/component/policy/match_prefix.go -->`, `<!-- source: internal/component/policy/match_route.go -->`).
- `docs/guide/mrt-analysis.md` — documented `mrt peer-filter` `@group` containment, `none` fail-closed semantics, offline verification, and rollback (`<!-- source: internal/plugins/mrt/register.go -->`, `<!-- source: internal/plugins/mrt/component.go -->`).
- `docs/guide/looking-glass.md` — documented `next-hop-range @<group>` keys, 256-entry written/expanded limits, duplicate-range refusal, and host-bit rename repair.
- `docs/guide/firewall.md` — documented CoPP `trusted-source` `@group` support and dynamic BGP range neighbor derivation.
- `docs/comparison.md` — updated named prefix-set support in prefix-lists.
- `docs/architecture/core-design.md` — updated policy delivery, service exclusions, and startup boot-hold boundaries.
- `website/changes/fragments/address-group-consumers-2-bgp-policy.md` — added changelog fragment.
- `./le doc check all` — owed in main thread before closure commit.

### Deviations from Plan
- None in scope or behavior. All 20 acceptance criteria and all 8 consumer positions (M5, M11, M12, M13, M14, M15, M16, M23) match the approved design. Three internal helper functions initially exported during implementation (`ValidateRawPrefixBounds`, `CompilePrefixEntriesAt`, `ParseConfigWithGroups`) were unexported during final polish to satisfy `./le repo check`.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Initially exported three internal helper functions (`ValidateRawPrefixBounds`, `CompilePrefixEntriesAt`, `ParseConfigWithGroups`) used only within their defining packages and tests | Repo export hygiene (`./le repo check`) requires package-internal helpers to stay unexported | `./le repo check` during closure prep | Unexported all three symbols, updated internal callers and doc anchors, and updated `match_prefix_test.go` to exercise exported `policy.CompilePrefixEntries` and `config.ValidateCustomSections` without weakening any assertion |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| M5 `control-plane-protection bgp trusted-source` accepts `@group`, reads `policy`, deduplicates prefixes | Done | `internal/plugins/copp/config.go`, `internal/plugins/copp/register.go`, `internal/plugins/copp/yang/` | Verified by `TestTrustedSourceGroup` and `test/firewall/copp-trusted-source-address-group.ci` |
| M11 `bgp group * connection remote range` accepts `@group` via one reader (`BGPRemoteRanges`); `dynamicGroupRanges` deleted | Done | `internal/component/config/bgp_neighbor_sources.go`, `internal/component/bgp/config/resolve.go`, `internal/component/bgp/config/bus_participants.go`, `internal/component/bgp/yang/` | Verified by `TestBGPRemoteRangesGroup`, `TestBGPRemoteRangesEmptyGroup`, `TestBusParticipantsUseOneReader`, and `test/plugin/bgp-dynamic-range-address-group.ci` |
| M12 `bgp [group [peer]] blackhole prefixes` accepts `@group` across all six callers | Done | `internal/component/bgp/blackholecfg/blackholecfg.go`, `internal/component/bgp/plugins/rib/`, `internal/component/bgp/plugins/rpki/`, `internal/component/bgp/plugins/filter_community/`, `internal/component/bgp/plugins/cmd/announce/` | Verified by `TestBlackholeGroup`, `TestBlackholeAgreementReaders`, `TestRIBPolicyOnlyReloadBlackhole`, and `test/plugin/blackhole-prefixes-address-group.ci` |
| M13 `policy statement * rule * when prefix <key> { ge le }` accepts `@group` with per-key bounds and `invert yes` | Done | `internal/component/policy/match_prefix.go`, `internal/component/policy/validate_statement.go`, `internal/component/bgp/policychain/match_prefix.go` | Verified by `TestCompilePrefixEntriesGroup`, `TestCompilePrefixEntriesInvertedGroupBounds`, `TestUnattachedStatementBoundsValidated`, `TestBGPPrefixConditionGroup`, and `test/plugin/policy-statement-address-group.ci` |
| M14 `policy statement * rule * when next-hop` accepts `@group` | Done | `internal/component/policy/match_route.go`, `internal/component/bgp/policychain/match_prefix.go` | Verified by `TestRouteNextHopGroup`, `TestBGPNextHopConditionGroup`, and `test/plugin/policy-statement-address-group.ci` |
| M15 `policy prefix-list * entry * prefix` accepts `@group` with per-entry bounds and `invert yes` | Done | `internal/component/bgp/plugins/filter_prefix/config.go`, `internal/component/bgp/plugins/filter_prefix/condition.go`, `internal/component/bgp/plugins/filter_prefix/validate.go` | Verified by `TestPrefixListEntryGroupBounds`, `TestPrefixListEntryGroupUnmeetableBound`, `TestPrefixListInvertedGroupBounds`, and `test/plugin/prefix-list-address-group.ci` |
| M16 `mrt peer-filter` accepts `@group`, matches by containment, fails closed on `none`/`EmptyComplements`, refuses invalid literals, rolls back cleanly | Done | `internal/plugins/mrt/register.go`, `internal/plugins/mrt/component.go`, `internal/plugins/mrt/yang/` | Verified by `TestMRTPeerFilterContainment`, `TestMRTPeerFilterEmptyGroup`, `TestMRTPeerFilterEmptyComplementMatchesZeroPeers`, `TestMRTPeerFilterRefusesNonAddress`, `TestMRTInProcessConfigVerifier`, `TestMRTPeerFilterTransactionRollback`, and `test/plugin/mrt-peer-filter-address-group.ci` |
| M23 `environment looking-glass next-hop-range <key>` accepts `@group`, enforces 256 written/expanded limits, refuses duplicate ranges | Done | `internal/component/config/lg_next_hop_ranges.go`, `internal/component/lg/`, `cmd/ze/hub/` | Verified by `TestLGNextHopRangeGroup`, `TestLGNextHopRangeUnknownGroup`, `TestLGNextHopRangeBoundCountsResolved`, `TestNextHopRangeServerWithGroupAndInvert`, `test/parse/lg-next-hop-range-address-group.ci`, and `test/plugin/lg-next-hop-range-address-group.ci` |
| Startup isolation & boot-hold boundaries (`bgp/peer[*]`, `bgp/group[*]`, `bgp/group[*]/peer[*]`, `mrt`, `copp`, `lg`, `bgp/blackhole`, `policy`) | Done | `internal/component/config/service_blocks.go`, `internal/component/bgp/plugin/register.go`, `internal/plugins/mrt/register.go`, `internal/plugins/copp/register.go`, `internal/component/policy/register.go` | Verified by `TestNestedKeyedServiceBlock`, `TestAddressGroupStartupScopes`, `TestBGPGlobalBlackholeBootHoldPreservesVPPTTLPruning`, `test/parse/bgp-address-group-startup.ci`, and `test/reload/bgp-address-group-recovery.ci` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestPrefixListEntryGroupBounds` (`filter_prefix`), `test/plugin/prefix-list-address-group.ci` | Dual-family `@customers` with `le 26` accepts `/24`, `/25`, `/26` and rejects `/27` and outside `/25` in live BGP RIB |
| AC-2 | Done | `TestPrefixListEntryGroupBounds` (`filter_prefix`), `test/plugin/prefix-list-address-group.ci` | Omitted bounds match exact `/24` and `/48` only, rejecting `/25` and `/49` |
| AC-3 | Done | `TestPrefixListEntryGroupUnmeetableBound`, `TestPrefixListInvertedGroupBounds` (`filter_prefix`), `test/plugin/prefix-list-address-group.ci` | Refuses `le 26` on `/48`, `ge 48` on `/24`, `le 16` on `/24`, and `le 24` on inverted `/32` even on unused lists |
| AC-4 | Done | `TestCompilePrefixEntriesGroup`, `TestCompilePrefixEntriesInvertedGroupBounds`, `TestUnattachedStatementBoundsValidated` (`policy`), `TestBGPPrefixConditionGroup` (`policychain`), `test/plugin/policy-statement-address-group.ci` | Same positive/negative bounds behavior on inline `when prefix` in both route-policy and BGP chains |
| AC-5 | Done | `TestRouteNextHopGroup` (`policy`), `TestBGPNextHopConditionGroup` (`policychain`), `test/plugin/policy-statement-address-group.ci` | `when next-hop @transit` matches inside `/28` and rejects outside next hops |
| AC-6 | Done | `TestBGPRemoteRangesGroup` (`config`), `TestResolveBGPTreeDynamicRangeAddressGroup` (`bgp/config`), `TestBusParticipantsUseOneReader` (`bgp/config`), `test/plugin/bgp-dynamic-range-address-group.ci`, `test/firewall/copp-trusted-source-address-group.ci` | Dynamic peer admission, CoPP neighbor interval sets, bus participants, and GTSM sources from `@branches` |
| AC-7 | Done | `TestBGPRemoteRangesEmptyGroup` (`config`), `test/plugin/bgp-dynamic-range-address-group.ci` | Sole empty `range [ @empty ]` refused naming group and fix |
| AC-8 | Done | `TestMRTPeerFilterContainment`, `TestMRTPeerFilterEmptyGroup`, `TestMRTPeerFilterEmptyComplementMatchesZeroPeers` (`mrt`), `test/plugin/mrt-peer-filter-address-group.ci` | Containment filtering in both directions, empty edit refusal, `cidr [ none ]` records zero peer messages while keeping state changes |
| AC-9 | Done | `TestBlackholeGroup` (`blackholecfg`), `TestRIBPolicyOnlyReloadBlackhole` (`rib`), `test/plugin/blackhole-prefixes-address-group.ci` | Covered BLACKHOLE route honored as discard, uncovered left ordinary |
| AC-10 | Done | `TestTrustedSourceGroup` (`copp`), `test/firewall/copp-trusted-source-address-group.ci` (QEMU Linux `CAP_NET_ADMIN`) | `inet ze_copp` installs trusted accept rules before neighbor jump and drop rule |
| AC-11 | Done | `TestLGNextHopRangeGroup`, `TestExtractLGNextHopRangesRefusesOneRangeTwice` (`config`), `TestNextHopRangeServerWithGroupAndInvert` (`lg`), `test/parse/lg-next-hop-range-address-group.ci`, `test/plugin/lg-next-hop-range-address-group.ci` | Live LG HTTP labels both IPv4 and IPv6 `@ix` next hops as `IX` and refuses duplicate ranges naming both keys |
| AC-12 | Done | `TestLGNextHopRangeUnknownGroup` (`config`), `test/parse/lg-next-hop-range-address-group.ci` | Strict validation refuses `@missing`; startup omits only labels block under `doctor-service-not-started` while LG keeps serving |
| AC-13 | Done | `TestParsePrefixBoundsDefaultsAndBoundaries` (`policy`), `TestExtractLGNextHopRangesRefusesHostBits` (`config`), `TestNextHopRangeRefusesHostBits` (`lg`), `test/parse/bgp-host-bits-refused.ci` | Host bits refused across all 8 paths with exact repair commands (preserving key children); bare hosts normalized to `/32` and `/128` |
| AC-14 | Done | `TestDynamicRangePolicyOnlyReloadAndRollback` (`bgp/config`), `TestRIBPolicyOnlyReloadBlackhole` (`rib`), `TestRFC7999PolicyOnlyReloadUpdatesAgreements` (`filter_community`), `TestMRTPeerFilterTransactionRollback` (`mrt`), `test/reload/prefix-list-address-group-edit.ci`, `test/reload/bgp-address-group-recovery.ci` | Group-only edits reconcile exports immediately, keep import next-UPDATE-only, update dynamic/MRT/blackhole/LG state, and roll back cleanly without dropping unrelated sessions |
| AC-15 | Done | `TestMRTPeerFilterRefusesNonAddress`, `TestMRTInProcessConfigVerifier` (`mrt`), `test/parse/bgp-address-group-startup.ci` | `mrt peer-filter not-an-address` refused at validate and commit |
| AC-16 | Done | `TestCompilePrefixEntriesGroup` (`policy`), `TestLGNextHopRangeEmptyNobodyAndComplement` (`config`), `test/parse/bgp-address-group-siblings.ci` | Mixed `@standby` + literal accepted; only-empty lists, written `[ ]`, and sole empty scalar prefix-list entry refused |
| AC-17 | Done | `TestCompilePrefixEntriesInvertedGroupBounds` (`policy`), `TestMRTPeerFilterEmptyComplementMatchesZeroPeers` (`mrt`), `TestLGNextHopRangeEmptyNobodyAndComplement` (`config`), `test/parse/bgp-address-group-siblings.ci`, `test/plugin/mrt-peer-filter-address-group.ci`, `test/plugin/blackhole-prefixes-address-group.ci` | Explicit `none`, `@quarantine`, and `EmptyComplements` fail closed at all 8 positions; literal `none` keys, mixed literal `none`, and reversed `ge > le` refused |
| AC-18 | Done | `TestNestedKeyedServiceBlock` (`config`), `TestAddressGroupStartupScopes` (`policy`), `TestBGPGlobalBlackholeBootHoldPreservesVPPTTLPruning` (`policy`), `test/parse/bgp-address-group-startup.ci`, `test/reload/bgp-address-group-recovery.ci` | Narrow startup exclusions for peer/group/nested-peer/MRT/CoPP/LG; boot halt on global blackhole and policy definitions while preserving VPP TTL pruning; live recovery of held peers |
| AC-19 | Done | `TestBlackholeAgreementReaders` (`blackholecfg`), `TestParseRPKISectionsResolvesBlackholeAddressGroup`, `TestDoctorCheckRPKIBlackholeAddressGroupAndParseError` (`rpki`), `TestRFC7999PolicyOnlyReloadUpdatesAgreements` (`filter_community`), `TestAnnounceBlackholeReadsPolicyAddressGroupAgreement` (`cmd/announce`), `test/plugin/blackhole-prefixes-address-group.ci` | All six blackhole callers agree across inherited/peer grants, explicit `none` clearing default agreement, and parse-error reporting |
| AC-20 | Done | `TestLGNextHopRangeBoundCountsResolved` (`config`), `test/parse/bgp-address-group-siblings.ci`, `TestRepositoryConfigsValidate`, `TestTheConfiguration` | Persisted tree preserves `@group` names and key children; duplicate expanded ranges still refused in LG; corpus sweep clean |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestPrefixListEntryGroupBounds`, `TestPrefixListEntryGroupUnmeetableBound`, `TestPrefixListInvertedGroupBounds` | Done | `internal/component/bgp/plugins/filter_prefix/config_test.go` | Verified in scoped package suite (`-tags ze_bgp`) |
| `TestCompilePrefixEntriesGroup`, `TestCompilePrefixEntriesInvertedGroupBounds`, `TestRouteNextHopGroup`, `TestUnattachedStatementBoundsValidated` | Done | `internal/component/policy/match_prefix_test.go` | Updated in final polish to call exported `policy.CompilePrefixEntries` + `config.ValidateCustomSections` |
| `TestBGPPrefixConditionGroup`, `TestBGPNextHopConditionGroup` | Done | `internal/component/bgp/policychain/match_prefix_group_test.go` | Covers BGP inline prefix & next-hop `@group` conditions |
| `TestBGPRemoteRangesGroup`, `TestBGPRemoteRangesEmptyGroup`, `TestBusParticipantsUseOneReader` | Done | `internal/component/config/bgp_neighbor_sources_test.go`, `internal/component/bgp/config/bus_participants_test.go` | Covers shared range reader and bus participant parity |
| `TestMRTPeerFilterContainment`, `TestMRTPeerFilterEmptyGroup`, `TestMRTPeerFilterEmptyComplementMatchesZeroPeers`, `TestMRTPeerFilterRefusesNonAddress`, `TestMRTInProcessConfigVerifier`, `TestMRTPeerFilterTransactionRollback` | Done | `internal/plugins/mrt/peer_filter_test.go` | Covers containment, `none`/`EmptyComplements`, offline verifier, and rollback |
| `TestBlackholeGroup`, `TestBlackholeAgreementReaders`, `TestRIBPolicyOnlyReloadBlackhole`, `TestParseRPKISectionsResolvesBlackholeAddressGroup`, `TestDoctorCheckRPKIBlackholeAddressGroupAndParseError`, `TestRFC7999PolicyOnlyReloadUpdatesAgreements`, `TestAnnounceBlackholeReadsPolicyAddressGroupAgreement` | Done | `internal/component/bgp/blackholecfg/`, `internal/component/bgp/plugins/{rib,rpki,filter_community,cmd/announce}/` | Covers all six blackhole readers and policy-only reloads |
| `TestTrustedSourceGroup` | Done | `internal/plugins/copp/config_test.go` | Covers CoPP trusted-source `@group` resolution and deduplication |
| `TestLGNextHopRangeGroup`, `TestLGNextHopRangeUnknownGroup`, `TestLGNextHopRangeBoundCountsResolved`, `TestLGNextHopRangeEmptyNobodyAndComplement`, `TestExtractLGNextHopRangesRefusesHostBits`, `TestNextHopRangeRefusesHostBits`, `TestNextHopRangeServerWithGroupAndInvert` | Done | `internal/component/config/lg_next_hop_ranges_test.go`, `internal/component/lg/nexthop_ranges_test.go` | Covers LG `@group` keys, 256 written/expanded boundary, host bits, and duplicates |
| `TestAddressGroupStartupScopes`, `TestNestedKeyedServiceBlock`, `TestBGPGlobalBlackholeBootHoldPreservesVPPTTLPruning` | Done | `internal/component/policy/address_group_startup_scopes_test.go`, `internal/component/config/nested_service_blocks_test.go`, `internal/component/policy/bgp_holds_boot_test.go` | Covers multi-wildcard service blocks, `excludedAncestor`, and VPP TTL pruning preservation |
| 13 promoted `.ci` functional tests (`test/parse/` x4, `test/plugin/` x6, `test/reload/` x2, `test/firewall/` x1 QEMU) | Done | Listed in `### Files Exist (ls)` below | All 13 promoted from draft and verified end-to-end |
| Corpus validation (`TestRepositoryConfigsValidate`, `TestTheConfiguration`) | Done | `internal/component/config/cli`, `internal/component/config` | All repository configs and fixtures conform to strict host-bit refusal |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/plugins/copp/` | Done | M5 `trusted-source` `@group`, `ConfigReads: policy`, service block |
| `internal/component/config/` | Done | M11 `BGPRemoteRanges`/`BGPNeighborSources`, M23 `ExtractLGNextHopRanges`, multi-wildcard `service_blocks.go` |
| `internal/component/bgp/config/`, `internal/component/bgp/yang/`, `internal/component/bgp/plugin/`, `internal/component/bgp/reactor/` | Done | M11 shared reader, `dynamicGroupRanges` removed, `ConfigReads: policy`, peer/group/nested-peer service blocks, narrow `bgp/blackhole` boot-hold, group-only export reconciliation & dynamic reload |
| `internal/component/bgp/blackholecfg/`, `internal/component/bgp/plugins/{rib,rpki,filter_community,cmd/announce}/` | Done | M12 across all six readers, retained raw blackhole config on `bgp-rib`, doctor parse-error reporting |
| `internal/component/policy/`, `internal/component/bgp/policychain/`, `internal/component/bgp/plugins/filter_prefix/` | Done | M13, M14, M15 `@group` resolution, bounds validation, `invert yes` complements, original-tree validators |
| `internal/plugins/mrt/` | Done | M16 prefix containment, fail-closed `none`/`EmptyComplements`, `InProcessConfigVerifier`, `sdk.ConfigTx` rollback |
| `internal/component/lg/`, `cmd/ze/hub/` | Done | M23 `next-hop-range` `@group` key and policy-only hub reload re-extraction |
| `test/{parse,plugin,reload,firewall}/*.ci` (13 files) | Done | End-to-end functional coverage for AC-1..AC-20 |
| `docs/`, `features/policy-address-group.md`, `website/changes/fragments/address-group-consumers-2-bgp-policy.md` | Done | Operator guides, feature card, architecture docs, and changelog fragment |

### Audit Summary
- **Total items:** 20 acceptance criteria (AC-1..AC-20), 8 consumer positions (M5, M11, M12, M13, M14, M15, M16, M23), 16 Go packages, 13 promoted `.ci` functional tests
- **Done:** All 20 ACs, all 8 consumer positions, all 16 Go packages, all 13 promoted `.ci` functional tests
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 0 (three internal helpers unexported during final polish)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Shared `policy address-group` expands across BGP `prefix-list` with entry-owned `ge`/`le` bounds and `invert yes` validation | Functional + Unit | `test/plugin/prefix-list-address-group.ci`, `TestPrefixListEntryGroupBounds`, `TestPrefixListEntryGroupUnmeetableBound`, `TestPrefixListInvertedGroupBounds` |
| Shared `policy address-group` expands in `policy statement` `when prefix` and `when next-hop` across BGP and route-policy chains | Functional + Unit | `test/plugin/policy-statement-address-group.ci`, `TestCompilePrefixEntriesGroup`, `TestCompilePrefixEntriesInvertedGroupBounds`, `TestRouteNextHopGroup`, `TestBGPPrefixConditionGroup`, `TestBGPNextHopConditionGroup` |
| Dynamic BGP group `range` reads `@group` through one shared reader for peer admission, bus participants, GTSM, and CoPP | Functional + Unit | `test/plugin/bgp-dynamic-range-address-group.ci`, `test/firewall/copp-trusted-source-address-group.ci`, `TestBGPRemoteRangesGroup`, `TestBusParticipantsUseOneReader` |
| BGP `blackhole prefixes` resolves `@group` consistently across all six readers without failing open on `none` | Functional + Unit | `test/plugin/blackhole-prefixes-address-group.ci`, `TestBlackholeAgreementReaders`, `TestRIBPolicyOnlyReloadBlackhole`, `TestRFC7999PolicyOnlyReloadUpdatesAgreements` |
| CoPP `trusted-source` resolves `@group` into Linux nftables `inet ze_copp` ahead of neighbor jumps and drop rules | Functional (QEMU Linux) + Unit | `test/firewall/copp-trusted-source-address-group.ci`, `TestTrustedSourceGroup` |
| MRT `peer-filter` matches `@group` by CIDR containment, refuses invalid literals, fails closed on `none`/`EmptyComplements`, and rolls back cleanly | Functional + Unit | `test/plugin/mrt-peer-filter-address-group.ci`, `test/parse/bgp-address-group-startup.ci`, `TestMRTPeerFilterContainment`, `TestMRTPeerFilterEmptyComplementMatchesZeroPeers`, `TestMRTInProcessConfigVerifier`, `TestMRTPeerFilterTransactionRollback` |
| Looking glass `next-hop-range` labels IPv4 and IPv6 `@group` next hops, enforces 256 written/expanded limits, refuses duplicate ranges, and isolates bad keys at startup | Functional + Unit | `test/plugin/lg-next-hop-range-address-group.ci`, `test/parse/lg-next-hop-range-address-group.ci`, `TestLGNextHopRangeGroup`, `TestLGNextHopRangeBoundCountsResolved` |
| Strict host-bit refusal, standby/empty/`none`/`EmptyComplements` semantics, scoped startup isolation, and group-only reload/rollback work end-to-end | Functional + Unit | `test/parse/bgp-host-bits-refused.ci`, `test/parse/bgp-address-group-siblings.ci`, `test/parse/bgp-address-group-startup.ci`, `test/reload/prefix-list-address-group-edit.ci`, `test/reload/bgp-address-group-recovery.ci`, `TestAddressGroupStartupScopes`, `TestNestedKeyedServiceBlock`, `TestBGPGlobalBlackholeBootHoldPreservesVPPTTLPruning`, `TestRepositoryConfigsValidate`, `TestTheConfiguration` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None | All 20 acceptance criteria and all 8 consumer positions are implemented and verified | — |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | Pending main-thread `./le spec review record` after owed final-polish re-runs |
| `./le spec review check` | Pending main-thread run on closure commit population |
| Rounds | Review passes completed prior to final polish; re-check owed after unexporting the 3 internal symbols |
| Reviewer lenses used | Spec conformance, logic+wiring, security+fail-closed edge cases, docs+anchors |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| 1 | ISSUE | Three package-internal helpers newly exported (`ValidateRawPrefixBounds`, `CompilePrefixEntriesAt`, `ParseConfigWithGroups`) flagged by `./le repo check` | `internal/component/policy/match_prefix.go`, `internal/plugins/mrt/register.go` | Unexported all three symbols; updated internal callers, doc anchors, and `match_prefix_test.go` |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/policy/validate_statement.go` | Yes | `ls -l`: 6270 bytes |
| `internal/component/policy/address_group_startup_scopes_test.go` | Yes | `ls -l`: 3904 bytes |
| `internal/component/policy/bgp_holds_boot_test.go` | Yes | `ls -l`: 7306 bytes |
| `internal/component/bgp/plugins/filter_prefix/validate.go` | Yes | `ls -l`: 2106 bytes |
| `internal/component/bgp/policychain/match_prefix_group_test.go` | Yes | `ls -l`: 15128 bytes |
| `internal/component/bgp/blackholecfg/readers_test.go` | Yes | `ls -l`: 15823 bytes |
| `internal/component/bgp/config/dynamic_range_policy_reload_test.go` | Yes | `ls -l`: 9167 bytes |
| `internal/component/config/nested_service_blocks_test.go` | Yes | `ls -l`: 10460 bytes |
| `internal/plugins/mrt/peer_filter_test.go` | Yes | `ls -l`: 20691 bytes |
| `test/parse/bgp-address-group-siblings.ci` | Yes | `ls -l`: 9307 bytes |
| `test/parse/bgp-address-group-startup.ci` | Yes | `ls -l`: 12590 bytes |
| `test/parse/bgp-host-bits-refused.ci` | Yes | `ls -l`: 11701 bytes |
| `test/parse/lg-next-hop-range-address-group.ci` | Yes | `ls -l`: 8806 bytes |
| `test/plugin/bgp-dynamic-range-address-group.ci` | Yes | `ls -l`: 5008 bytes |
| `test/plugin/blackhole-prefixes-address-group.ci` | Yes | `ls -l`: 4743 bytes |
| `test/plugin/lg-next-hop-range-address-group.ci` | Yes | `ls -l`: 7804 bytes |
| `test/plugin/mrt-peer-filter-address-group.ci` | Yes | `ls -l`: 11458 bytes |
| `test/plugin/policy-statement-address-group.ci` | Yes | `ls -l`: 5305 bytes |
| `test/plugin/prefix-list-address-group.ci` | Yes | `ls -l`: 8854 bytes |
| `test/reload/bgp-address-group-recovery.ci` | Yes | `ls -l`: 7208 bytes |
| `test/reload/prefix-list-address-group-edit.ci` | Yes | `ls -l`: 14393 bytes |
| `test/firewall/copp-trusted-source-address-group.ci` | Yes | `ls -l`: 5526 bytes |
| `website/changes/fragments/address-group-consumers-2-bgp-policy.md` | Yes | `ls -l`: 4428 bytes |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-3 | Prefix-list `@group` expansion, exact defaults, and unmeetable/inverted bound refusals | `internal/component/bgp/plugins/filter_prefix/config_test.go` (`TestPrefixListEntryGroupBounds`, `TestPrefixListEntryGroupUnmeetableBound`, `TestPrefixListInvertedGroupBounds`) + `test/plugin/prefix-list-address-group.ci` |
| AC-4..AC-5 | Inline `when prefix` and `when next-hop` `@group` expansion and bounds in route-policy and BGP chains | `internal/component/policy/match_prefix_test.go` (`TestCompilePrefixEntriesGroup`, `TestCompilePrefixEntriesInvertedGroupBounds`, `TestRouteNextHopGroup`, `TestUnattachedStatementBoundsValidated`) + `internal/component/bgp/policychain/match_prefix_group_test.go` + `test/plugin/policy-statement-address-group.ci` |
| AC-6..AC-7 | Dynamic BGP group `range` `@group` admission, CoPP neighbor sets, GTSM, bus participants, and empty-group refusal | `internal/component/config/bgp_neighbor_sources_test.go` (`TestBGPRemoteRangesGroup`, `TestBGPRemoteRangesEmptyGroup`) + `internal/component/bgp/config/bus_participants_test.go` (`TestBusParticipantsUseOneReader`) + `test/plugin/bgp-dynamic-range-address-group.ci` |
| AC-8, AC-15 | MRT `peer-filter` `@group` containment, `none`/`EmptyComplements` fail-closed, invalid literal refusal, rollback | `internal/plugins/mrt/peer_filter_test.go` + `test/plugin/mrt-peer-filter-address-group.ci` + `test/parse/bgp-address-group-startup.ci` |
| AC-9, AC-19 | Blackhole `@group` honoring and parity across all 6 readers including diagnostics | `internal/component/bgp/blackholecfg/readers_test.go` (`TestBlackholeAgreementReaders`) + `internal/component/bgp/plugins/rib/config_tx_reselect_test.go` + `internal/component/bgp/plugins/rpki/` + `internal/component/bgp/plugins/filter_community/` + `internal/component/bgp/plugins/cmd/announce/` + `test/plugin/blackhole-prefixes-address-group.ci` |
| AC-10 | CoPP `trusted-source @noc` in Linux `inet ze_copp` | `internal/plugins/copp/config_test.go` (`TestTrustedSourceGroup`) + `test/firewall/copp-trusted-source-address-group.ci` (QEMU Linux) |
| AC-11..AC-12 | Looking Glass `next-hop-range @ix` labeling, duplicate refusal, and startup label-only omission | `internal/component/config/lg_next_hop_ranges_test.go` + `internal/component/lg/nexthop_ranges_test.go` + `test/parse/lg-next-hop-range-address-group.ci` + `test/plugin/lg-next-hop-range-address-group.ci` |
| AC-13 | Host-bit refusal with key-preserving repairs and bare-host normalization across all 8 paths | `test/parse/bgp-host-bits-refused.ci` + `TestParsePrefixBoundsDefaultsAndBoundaries` + `TestExtractLGNextHopRangesRefusesHostBits` + `TestNextHopRangeRefusesHostBits` |
| AC-14 | Group-only reload export reconciliation, import next-UPDATE-only timing, and rollback across consumers | `test/reload/prefix-list-address-group-edit.ci` + `test/reload/bgp-address-group-recovery.ci` + `TestDynamicRangePolicyOnlyReloadAndRollback` + `TestRIBPolicyOnlyReloadBlackhole` + `TestMRTPeerFilterTransactionRollback` |
| AC-16..AC-17, AC-20 | Standby placeholders, empty-list refusal, `none` & `EmptyComplements` fail-closed, tree round-trip | `test/parse/bgp-address-group-siblings.ci` + `TestRepositoryConfigsValidate` + `TestTheConfiguration` |
| AC-18 | Scoped startup isolation, nested `bgp/group[*]/peer[*]`, boot-hold on global blackhole/policy preserving VPP TTL pruning | `internal/component/config/nested_service_blocks_test.go` + `internal/component/policy/address_group_startup_scopes_test.go` + `internal/component/policy/bgp_holds_boot_test.go` + `test/parse/bgp-address-group-startup.ci` + `test/reload/bgp-address-group-recovery.ci` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `prefix-list` `prefix @customers le 26` and exact omitted bounds on live BGP import | `test/plugin/prefix-list-address-group.ci` | Yes (read in full; live BGP peers + RIB assertions + offline `ze config validate` negative checks) |
| `statement` `when prefix @customers` and `when next-hop [ @transit ]` on live BGP import | `test/plugin/policy-statement-address-group.ci` | Yes (read in full; live IPv4/IPv6 UPDATEs + RIB assertions) |
| Dynamic BGP group `range [ @branches ]` and empty `@empty` refusal | `test/plugin/bgp-dynamic-range-address-group.ci` | Yes (read in full; live inside peer established, outside peer refused with 0 bytes, empty range refused) |
| `blackhole prefixes [ @victims ]` and `[ @nobody ]` into Loc-RIB / `show rib` | `test/plugin/blackhole-prefixes-address-group.ci` | Yes (read in full; covered route honored as blackhole, uncovered and `@nobody` routes remain ordinary) |
| `control-plane-protection bgp trusted-source [ @noc ]` + dynamic `@branches` in Linux `inet ze_copp` | `test/firewall/copp-trusted-source-address-group.ci` | Yes (read in full; QEMU `needs-linux:caps=net-admin` verifies `nft -n list table inet ze_copp` ordering and sets) |
| `mrt peer-filter [ @upstreams ]` containment and `cidr [ none ]` fail-closed binary MRT dumps | `test/plugin/mrt-peer-filter-address-group.ci` | Yes (read in full; parses RFC 6396 BGP4MP dumps for both phases and preserves state changes) |
| `environment looking-glass next-hop-range @ix` validation, startup isolation, and live HTTP labeling | `test/parse/lg-next-hop-range-address-group.ci`, `test/plugin/lg-next-hop-range-address-group.ci` | Yes (read in full; live `/lg/search` and `/lg/graph` verify IPv4/IPv6 `IX` labels and startup `doctor-service-not-started`) |
| Group-only SIGHUP export reconciliation, next-UPDATE-only import, rollback, and held-peer recovery | `test/reload/prefix-list-address-group-edit.ci`, `test/reload/bgp-address-group-recovery.ci` | Yes (read in full; live SIGHUP stages verify export withdrawals, retained imports, rollback, and held-peer establishment with 0 drops on healthy peers) |
| All 8 paths host-bit refusals, sibling/empty/`none`/`EmptyComplements`, and startup exclusions/boot-holds | `test/parse/bgp-host-bits-refused.ci`, `test/parse/bgp-address-group-siblings.ci`, `test/parse/bgp-address-group-startup.ci` | Yes (read in full; exercises `ze config validate`, `show config dump`, `ze start`, `ze doctor`, and boot-halt exit 1) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | File-backed and fileless reload paths pass candidate `policy` alongside `bgp`; standalone BGP-only calls without policy fail closed on `@group` (`internal/component/bgp/plugin/verify_section_test.go`, `internal/component/bgp/config/dynamic_range_policy_reload_test.go`) |
| A-2 | confirmed | `compileRouteChain` supplies a section-backed resolver guarded against missing `address-group` maps (`TestRouteNextHopGroup` in `internal/component/policy/match_prefix_test.go`) |
| A-3 | broken (resolved) | Literal census found non-canonical host bits in LG unit tests (`203.0.113.9/24`); converted positive fixtures to canonical prefixes, added explicit refusal tests across all 8 paths, and verified via `TestRepositoryConfigsValidate` and `TestTheConfiguration` |
| A-4 | broken (resolved) | `onFilterDefinitionChanged` only covers external filter changes on export; wired policy-only edits through config reload export reconciliation while retaining next-UPDATE-only import semantics (`test/reload/prefix-list-address-group-edit.ci`) |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `features/policy-address-group.md` covers all 8 BGP/policy/MRT/CoPP/LG consumers | `git diff --stat -- features/policy-address-group.md` and file read of `Meta` + `Description` | Yes |
| `docs/guide/route-policy.md` documents `when prefix` and `when next-hop` `@group` bounds, `invert yes`, `none`/`EmptyComplements`, and unexported helper anchors | Read `when prefix` and `when next-hop` sections; anchors updated to `compilePrefixEntriesAt` and `validateRawPrefixBounds` | Yes |
| `docs/guide/bgp-policy.md`, `docs/guide/mrt-analysis.md`, `docs/guide/configuration.md`, `docs/guide/looking-glass.md`, `docs/guide/firewall.md`, `docs/comparison.md`, `docs/architecture/core-design.md` | Both unexported helper anchors updated (`validateRawPrefixBounds` in `docs/guide/bgp-policy.md`, `parseConfigWithGroups` in `docs/guide/mrt-analysis.md`), `features/policy-address-group.md` lists all 13 promoted `.ci` tests and touched components, and `./le doc check` passed clean across all Spec 4 docs | Yes |
| `website/changes/fragments/address-group-consumers-2-bgp-policy.md` | Created and verified via `ls -l` (4428 bytes) | Yes |
