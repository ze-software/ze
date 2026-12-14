# Spec: address-group-consumers-1-forwarding

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | config |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Extends a post-release capability: policy groups reach the firewall terms, policy routes and WireGuard peers, and the firewall's own named sets go. |
| RFC gaps | - |
| Depends | `spec-policy-address-group` (closed in 8baed458a8) |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-14 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

<!-- Rewritten 2026-12-12 against the tenth ruling and the rewritten foundation
     (no Go position or local provider). Next: the main session runs
     ze-design-judge, then presents the design. Status stays `design` until
     Thomas approved. -->

## Task

Thomas's rulings that govern this spec are recorded in `plan/records/ruling-policy-address-group-everywhere.md` (all voice-transcribed). In short:

| Ruling | What it settles here |
|--------|----------------------|
| First (2026-12-11) | `policy address-group` is the one named address list, and every leaf that matches addresses accepts `@name` |
| Third, fourth (2026-12-11) | An empty list or a group holding nothing never means anything on its own; `none` is the one spelling for nobody |
| Sixth, seventh (2026-12-11) | A blocking rule whose list is `[ none ]`, or names a group holding `none`, is accepted and blocks nobody |
| Eighth (2026-12-12), "All types move" | The firewall's `table <t> set <name>` list leaves the firewall; every set type becomes a typed policy group, and the firewall builds the kernel set itself in each table that references a group, choosing the flags |
| Ninth (2026-12-12) | An address group's members are written `cidr [ ... ]` (prefixes, hosts, or the lone `none`) and `dns [ ... ]` |
| Tenth (2026-12-12) | "we allow an empty @name with other things .. having it pre-configured allow to only have to edit it when required": a defined empty group may stand beside other members, contributes nothing, and the operator later edits only the group |

The foundation (`spec-policy-address-group` (closed in 8baed458a8), rewritten 2026-12-12) owns, and this spec does not redo:

| Foundation piece | What a consumer here relies on |
|------------------|--------------------------------|
| One definition lookup by kind and name | `internal/core/policygroup` sees the same definitions through `policy.Registry.LookupData` in policy compilation or through the delivered `policy` section. Consumers use this lookup without importing a sibling component or keeping a catalog. |
| The shared `policy:address-member` type and reference mechanism | It judges each address value against its siblings. Unknown names and lists of only empty groups fail. Explicit `none` alone or via a group is valid even on a blocking rule. A group holding `none` contributes nothing beside real members. The same typedef mechanism carries this spec's other kinds. |
| No Go position provider and no local-name provider | A `@name` in any consumer leaf names a policy group and nothing else |
| The member-source registry | A group fed at run time (`dns`, `url`) reaches a consumer only from stored data; a consumer leaf that may read such a group is marked by a YANG reader extension, and every other leaf is commit-only: it accepts only groups whose members the commit holds (`cidr`), and refuses the rest at commit |

This spec owns the following changes under the eighth ruling.

1. **Remove operator-defined sets from firewall tables.** Remove `firewall table <t> set <name>`, its children and its parser. The repository converts its configurations before release. There is no alias or conversion routine.
2. **Converting every user of that list in the repository**: configs, `.ci` tests, compiled test fixtures, Go test configs, published-site test data and docs (census in Data Flow).
3. **Build kernel sets in each referencing table.** The firewall selects the flags.
4. **Define the other four kinds of group.** The policy component adds the lists below and imports no firewall code. Register one member type and one reference source for each kind alongside the address source. The core member rules validate literals, shared by the source and the consuming parser. Move existing literal parsing there where policy and a match need the same rule. A group body holds literals only. No group can name another group.

| List and leaf under `policy` | Entry and check | Reader |
|---|---|---|
| `port-group web { port [ 80 443 8080-8090 ]; }` | One decimal port or inclusive ordered range per entry, endpoints 1 to 65535, no comma-list. Coalesce overlapping and adjacent entries for lookup. The existing scalar port match still accepts comma-lists on literal values (with the existing overlap, adjacency and count checks) while sharing reference resolution for `@name`. | Firewall and policy-route source and destination ports |
| `interface-group uplinks { interface [ eth0 eth1 ]; }` | One exact interface name per entry, 1 to 15 bytes, no NUL and no `*` wildcard. Keep trailing `*` wildcard support on literal firewall match leaves only while sharing reference resolution for `@name`. | Input and output interface matches |
| `mark-group vpn { mark [ 0x10 17 ]; }` | One unsigned 32-bit mark, decimal or 0x hexadecimal, no mask or truncation | Definition only |
| `mac-group printers { mac [ aa:bb:cc:dd:ee:ff ]; }` | Six colon-separated pairs of hexadecimal digits | Definition only |

Each list is keyed by `name` with the address-group name rule. Reuse the foundation's wildcard definition blocks, scoped validators and generic unknown-name, excluded-definition and empty-reference errors. Mirror `ze-policy-conf.yang`'s `address-member` union pattern for `port-member`, `interface-member`, `mark-member` and `mac-member` by including an unrestricted `member-token` string branch so malformed group definitions fail during the reference walk (where `excludeInvalidServiceBlocks` isolates the bad definition block at startup) rather than aborting YANG lexical parse before scoping runs. Distinct match-leaf validation rules allow comma-lists on literal firewall/policy-route port leaves and trailing `*` wildcards on literal firewall interface leaves while forbidding comma-lists inside `policy port-group ... port` and `*` wildcards inside `policy interface-group ... interface`. A name is unique within its kind. In `destination-port @web` only a port group can satisfy the reference, even if an address group also has that name. Each match takes the relevant policy typedef whose reference source completes only names of that kind. A wrong kind names the expected kind and offers the command that creates it. A scalar match needs one nonempty definition. The address keyword `none` carries no special meaning in the other kinds. The definition walk checks unused entries too, including marks and MAC addresses. No unreferenced definition creates kernel state.

And it makes these consumers take groups:

| # | Config path | Group type | What it gains |
|---|-------------|------------|---------------|
| M1, M2 | `firewall table * chain * term * when source-address` / `destination-address` | address | `@group` beside literals and other groups, both families in one term, no 128-member cap on group members |
| M5, M6 | `firewall ... when source-port` / `destination-port` | port | `@group` replaces today's `@set` of type `inet-service` |
| M7, M8 | `firewall ... when input-interface` / `output-interface` | interface | `@group` replaces today's `@set` of type `ifname` |
| M3, M4 | `policy route * rule * when source-address` / `destination-address`, and its two port leaves | address, port | Addresses become ordered lists accepting groups and bare hosts. Ports stay scalar and can name a port group. |
| M20 | `interface wireguard * peer * allowed-ips` | address | `@group` members; one prefix on two peers of one interface is refused |
| reader | the container plugin's port-blocked doctor check | address | judges a group's prefixes instead of skipping every `@` member |

Not consumers here, each with its reason:

| Item | Decision | Why |
|------|----------|-----|
| `mark-group`, `mac-group` in the firewall | This spec defines both under `policy`. No match reads them yet. | The firewall Facts row beginning “Only three match fields read a named set” lists the accepted pairings. No kernel set is built for a definition without a reader. |
| Sourced groups (`dns`, `url`) in the firewall | Every leaf here is commit-only | `spec-firewall-remote-group.md` marks the firewall leaves as readers of stored group data and owns that lowering; this spec builds sets only from the members the commit holds |
| Service `allow-from`/`deny-from`, WireGuard source lists | `spec-service-source-access-lists.md` | Not duplicated |
| `spec-firewall-dynamic-address-group.md` | No overlap in code; its open question moves | It plans a packet-filled set; with no named definition left in a table, where that set lives is its own question (R-9) |
| IRR-provided sets (`source-asn`, `source-as-set`) and contributed tables | Unchanged | They are sets other producers supply, not operator definitions; they keep `ProvidedType` and the IPv6 twin |

## Required Reading

### Architecture Docs
- [ ] `plan/records/ruling-policy-address-group-everywhere.md` - the rulings
  → Decision: a defined empty group beside other members contributes zero members; alone it fails; an unknown name always fails; `none` stays explicit nobody (tenth ruling)
  → Decision: a blocking rule naming `[ none ]` or a group holding `none` is accepted and blocks nobody (sixth, seventh)
  → Decision: every set type moves; the firewall chooses interval, timeout, dynamic and constant itself (eighth)
- [ ] `spec-policy-address-group` (closed in 8baed458a8), Scope split and definition lookup
  → Constraint: every consumer uses the foundation lookup over the delivered policy section. No consumer parses references independently.
  → Constraint: the shared type, not the consumer, refuses an unknown name and a list made only of empty groups; a consumer meets only resolved lists
  → Constraint: commit-only is the default; a leaf here carries no reader extension, so a `dns` or `url` group named here is refused at commit by the foundation
- [ ] `ai/doors/system.md` - process boundary, registration
  → Constraint: a forked plugin uses only delivered values. No reference crosses a process as a pointer.
- [ ] `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` - firewall producers, exact or refuse
  → Constraint: "Exact or refuse, at verify": a backend that cannot lower a group set refuses the commit; no member is dropped or approximated
  → Constraint: "The firewall table registry is process-local": the firewall component builds the group sets inside its own parsed tables; no other producer registers them
- [ ] `docs/architecture/config/yang-config-design.md` - delivery and validation
  → Constraint: `ConfigReads` roots are delivered at Stage 2, at commit and at SIGHUP and never auto-load the reader; `ze config validate` runs the in-process verifiers, so every refusal here lives in the parse those verifiers call
- [ ] `internal/plugins/policyroute/README.md`, `internal/plugins/container/README.md` - policy-route and container plugins
  → Constraint: "A leaf-list read as one value" and silent skips are the recurring trap; `acceptOf` skips `@` members today
- [ ] `internal/le/README.md` - the converted `.ci` tests and fixtures
  → Constraint: a `.ci` that programs the kernel carries `option=needs-linux`; a compiled fixture returns an error when its assertion fails
- [ ] `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, `## Facts`
  → Constraint: every apply deletes and re-adds each Ze table with its sets and elements, so a group set is always programmed whole from the configuration (row "At each apply the nftables backend deletes every Ze table")
  → Constraint: after a three-second timeout expired, the recorded SIGHUP test showed the address again with 2.916 seconds left. A static timeout counts from the most recent apply.
  → Constraint: `flags-dynamic` and `flags-constant` change nothing else in Ze (row "`flags-dynamic` and `flags-constant` are lowered")
  → Constraint: only address, port and interface matches read a named set (row "Only three match fields read a named set")
  → Decision: the firewall already chooses the interval flag for the sets it builds (row "The firewall already chooses the kernel set flags itself")
- [ ] `docs/architecture/core-design.md`, section 14b, section 19 and Design decisions
  → Decision: a term's address leaves are leaf-lists edited one member at a time (row 2026-12-04); a group is one more member
  → Constraint: the firewall holds the boot: a firewall config the parse refuses fails the start (rows of 2026-11-26 and 2026-11-29)
  → Constraint: section 19 permits no new dependency on the policy component here. The core lookup accepts delivered values directly.
- [ ] `docs/architecture/config/yang-config-design.md`, Design decisions
  → Decision: the tenth row (2026-12-12, "A list may name a defined empty group alongside other members") governs every list here
  → Decision: the 2026-12-12 row "Every named definition a config references by `@name` lives under `policy`" forbids a `set` list in a firewall table and a consumer registry

**Key insights:**
- After this spec a `@name` anywhere in the firewall names a policy group. Today it names a set of the same table; that meaning goes with the list.
- The firewall already builds sets it owns from config (literal lists to anonymous interval sets) and already twins a term for IPv6 (domain groups, IRR). A group is static config, so the firewall builds its sets in its own parse; no second owner and no held-back table are involved.
- `acceptOf`, and `allowed-ips` read as raw strings, are the two places a `@` member passes unread today.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/firewall/yang/ze-firewall-conf.yang` - `typedef ip-prefix` (union of prefix, host, `@name` pattern); `typedef port-spec` (ports or `@name`); `input-interface`/`output-interface` plain strings that accept `@name`; `list table` holds `list set` with `type` (six types), the four `flags-*` presence containers and `list element` keyed by `value` with `timeout`
  → Constraint: removing `list set` removes the only operator path to `flags-timeout`, `flags-constant`, `flags-dynamic` and element timeouts (C-1)
- [ ] `internal/component/firewall/config.go` - `ParseFirewallConfig` reads only the `firewall` section; `parseTable` reads `set` through `parseSet`/`parseSetElements` (65536-element cap, sorted elements); `parseAddressMatch` makes a lone `@name` a `MatchInSet` of the same table and hands any other list to `ParseAddressList`; `parsePortMatch` and `parseInterfaceMatch` do the same for `@name`; `domainSetMatch`, `DomainGroupSetNames`, `providedV6Twin`, `expandProvidedTermV6` twin a provided-set term for IPv6
  → Constraint: `expandProvidedTermV6` gates on `ProvidedType`, so a group set the firewall declares in its own table does not pass through it; the group twin is built by the new lowering
- [ ] `internal/component/firewall/address_list.go` - `ParseAddressList`: no member, more than 128 members, `@` beside members, not an address, zone, mixed families, host bits, a covered member, each refused with a fix
  → Constraint: a literal-only list keeps this path, its words and its order
- [ ] `internal/component/firewall/doctor_overlap.go` - the `firewall-set-overlap` doctor check parses the firewall section and warns on overlapping interval elements of each declared set, with a fix that deletes the narrower `firewall table <t> set <s> element <e>`
  → Constraint: its fix names a node this spec removes; it is retargeted to the group (AC-14), not dropped
- [ ] `internal/plugins/policyroute/sets.go` - `parsePolicySections` reads `policy/route` and the `firewall` read root; `resolveSetReferences`/`firewallSetCatalog` resolve `@name` to the one firewall table set of that name and refuse none, several (two tables declaring one name), or a wrong type; `undeclaredSetError` names an IRR or domain owner through `firewall.ProvidedSetOwner`
- [ ] `internal/plugins/policyroute/register.go` - `ConfigReads: firewall`, `Dependencies: firewall`; the read root exists only for set resolution
- [ ] `internal/plugins/policyroute/translate.go` - `referencedSets` copies each resolved set into `ze_pr`; `parseAddressMatch`/`parsePortMatch` turn the resolved set into a `MatchInSet`
- [ ] `internal/plugins/container/network/policy.go` - `acceptOf` keeps destination members that parse as a prefix and skips `@` members without a word
- [ ] `internal/component/iface/config.go` and `yang/ze-iface-conf.yang` - `allowed-ips` is a leaf-list of strings with a pattern that accepts host bits; `parseWireguardPeer` stores the raw strings
- [ ] `internal/component/policy/registry.go` - `BuildRegistry` records every non-filter list entry under `policy` in `data[list][name]`; `LookupData` and `NamesOf` answer by list type and name
  → Constraint: the core lookup accepts both the policy registry and the delivered section. The forwarding readers use the latter.
- [ ] `test/firewall/firewall-set-flags-validate.ci`, `test/firewall/firewall-set-element-timeout.ci` - the operator-facing coverage of flag refusals, element timeouts, and the boot stop when the firewall refuses its config
  → Constraint: the boot-stop assertion is kept with a group-based refusal; the flag and timeout assertions follow C-1

**Behavior to preserve:**
- The firewall preserves the order, wording and fixes of its literal-list checks except the obsolete 129-member fix. Keep the count and direct the operator to define a policy address group and use `@name`. Extend `TestParseAddressListEntryCap` to require that guidance and exclude `flags-interval` while retaining every existing assertion. The old table-set case in `firewall-address-list-rejected.ci` changes under AC-16.
- Literal port specs, literal interface names and wildcards lower as today
- IRR-provided sets, contributed tables and the domain-group path (until `spec-firewall-remote-group.md` removes it) are unchanged
- The kernel-facing model `Set` with its flags and element timeouts stays: CoPP, IRR and policy routes build sets with it, and `TestLowerSetTimeoutFlagAndElementTimeouts`, `TestLowerSetCarriesConstantAndDynamic` and `TestSetValidateFlagsAndElements` keep proving the backend and model behaviour
- A firewall config the parse refuses still stops the boot (essential service)
- A WireGuard peer written with literal prefixes programs the same allowed IPs; `ze init` and `ze interface scan --config` emit kernel prefixes as today

**Behavior to change:**
- `firewall table <t> set <name>` fails as an unknown node. The conversion guide maps the old type and entries to the replacement and shows the `@name` reference. No removed-node parser stays behind.
- Each match uses the corresponding policy typedef. This spec supplies the non-address kinds.
- A term naming a group gets the group's set built in its table; `acceptOf` judges group prefixes
- `allowed-ips` with host bits is refused with the fix; one prefix on two peers of one interface is refused

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Firewall named-set list | `ze-firewall-conf.yang` `list set`; `firewall/config.go` `parseSet`, `parseSetElements` | Operator-declared kernel set per table, six types, four flags, element timeouts | Replaced: removed whole by the eighth ruling; its users convert to typed policy groups (no layering, no alias) |
| Kernel-facing model `Set` | `firewall/model.go` `Set`, `Set.validateFlags`, `Set.validateElements`; `nft/lower_linux.go` `lowerSet` | The value a backend programs, with flags and element timeouts | Extends: the firewall builds a `Set` per referenced group in each table; the model and its validation stay for every producer |
| Policy data lookup and registered reference sources | `policy/registry.go` `BuildRegistry`, `LookupData`, and the foundation design | The registry indexes data by kind and name. The foundation supplies the lookup and address type. | Register four new kinds in policy. Every consumer uses the same lookup over delivered data. |
| Literal address list | `firewall/address_list.go` `ParseAddressList` | Anonymous interval set, 128 members, one family | Kept for literal-only lists; a list naming a group lowers through the group path |
| Provided-set IPv6 twin | `firewall/config.go` `expandProvidedTermV6`, `providedV6Twin` | Twins a term whose match names an IRR or domain set | Extends its shape: a term whose address leaf resolves to both families gets an IPv6 twin built the same way, by the group lowering, named `<term>_v6` |
| Firewall-chosen flags | `nft/lower_linux.go` `lowerAddrListMatch`; CoPP and IRR set builders | The firewall already picks interval (and constant for anonymous literal sets) | Extends: group sets carry interval where members are prefixes or port ranges, and no timeout, dynamic or constant flag |
| Policy-route set copy | `policyroute/sets.go` `resolveSetReferences`; `translate.go` `referencedSets` | Copies one firewall table set into `ze_pr` | Replaced: the plugin resolves the group itself and copies its per-family sets; the firewall read root and the two-tables ambiguity refusal go |
| `ConfigReads` delivery | `registry.Registration.ConfigSectionRoots`, `plugin/server/reload_compensation.go` `reloadConfigSections` | A changed root causes a reader to receive its whole set of requested roots. | Add `policy` to the firewall, policy-route and iface registrations and through `container.RegisterSiblingConfigRead` for the network reader. |
| Interval overlap doctor check | `firewall/doctor_overlap.go` `checkOverlappingIntervalSets` | Warns on overlapping elements of an operator set | Extends: judges each group set the parse builds, and its fix names the group's `cidr` member |
| WireGuard peer apply | `iface/config_apply.go`, `config_apply_held.go`, `plugins/iface/netlink/wireguard_linux.go` `buildWireguardConfig` and `buildPeerConfig` | Replaces peers and reads allowed IPs as CIDR strings | Resolve before comparison and verify that replacing an old list with nobody removes all previous prefixes. |
| Port parser and interval writer | `firewall/config.go` `ParsePortSpec`, `nft/lower_linux.go` `encodeSetElementKey` and `portRangeSetElements` | The named set encoder takes one decimal port. The anonymous port path emits ranges including the upper endpoint 65535. | Share the range emitter with named port groups and keep offline trace and readback consistent. |
| Container forward policy | `network/verify.go` `unwrapSection`, `network/policy.go` `parseForwardChains`, `acceptOf`, `ForwardChain.accepts` | Reads firewall terms and compares a bridge or addressed target against accept matches. | Add the policy input and resolve both destination address and output interface groups. |
| Boot behavior | `config/service_blocks.go` `RegisterServiceBlock`, `registry.Registration.HoldsBoot`, `policy/address_pairing_test.go` | The reference walk scopes failures by registration. The firewall and `policy` already hold boot (`HoldsBoot: true`). Setting `HoldsBoot: true` on `interface` would block VPP startup pruning of kernel-only `interface/.../dhcp` and `interface/tunnel/.../gre/ttl`. | Do NOT set `HoldsBoot: true` on `interface`. Protect WireGuard `allowed-ips` at startup through a dedicated narrow boot-hold root on `interface/wireguard` (so bad WireGuard references halt startup and satisfy the pairing test without blocking VPP pruning of `dhcp`/`gre/ttl`). Policy routes register `policy/route[*]` as a service block. |

## Design documents

The pages are DERIVED: `./le spec design documents spec plan/post-release/features/spec-address-group-consumers-1-forwarding.md`.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/hub-architecture.md` | Design decisions | shared policy and firewall contracts | "The three ordering decisions of 2026-12-13 govern configuration apply order" | agrees | Group lookup takes place before the affected configuration is applied. It does not order plugin launches. |
| `docs/architecture/hub-architecture.md` | Design decisions | shared policy and firewall contracts | "Start interfaces first, then configured SSH independently of BGP" | agrees | Management access starts before routing even when a routing reader uses a policy group. |
| `docs/architecture/hub-architecture.md` | Design decisions | shared policy and firewall contracts | "Start eligible routing protocols in ascending order" | agrees | Resolving a group adds no priority override to routing startup. |
| `docs/architecture/hub-architecture.md` | Design decisions | shared policy and firewall contracts | "Start configured SSH without waiting for VPP firewall programming" | agrees | Group validation does not put a VPP readiness check in the SSH path. |
| `docs/architecture/hub-architecture.md` | Design decisions | shared policy and firewall contracts | "Stagger eligible routing protocol starts by one second" | agrees | The group reader does not serialize independent protocol startups. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Order BGP in the routing configuration apply sequence by `rib distance ebgp` (default 20) when any eBGP peer is configured, and by `rib distance ibgp` (default 200) when only iBGP peers are configured." | agrees | Forwarding group resolution does not alter BGP apply ordering or configured RIB distances. |
| `docs/features/dns-resolver.md` | Design decisions | `internal/component/iface` | "Ze itself never reads or uses `resolv.conf` on any platform: it obtains DNS servers exclusively from configured `name-server` entries and dynamically learned sources" | agrees | WireGuard `allowed-ips` resolution changes no DNS source handling or `resolv.conf` behavior. |
| `docs/architecture/resolve.md` | Design decisions | derived | "Ze itself never reads or uses `resolv.conf` on any platform: it obtains DNS servers exclusively from configured `name-server` entries and dynamically learned sources" | agrees | Forwarding group resolution changes no DNS server lookup or `resolv.conf` behavior. |
| `standards/rfc/short/rfc7950.md` | Compliance Checklist | `internal/component/config` | "[RFC7950-8.1-2] [MUST] The running configuration datastore MUST always be valid. (Section 8.1)" | agrees | Every new group typedef and removed firewall set list is validated before commit, reload and startup. |
| `standards/rfc/short/rfc7950.md` | Compliance Checklist | `internal/component/config` | "[RFC7950-9.12-1] [MUST] The union built-in type represents a value that corresponds to one of its member types. (§9.12)" | agrees | Each typed group member union (`port-member`, `interface-member`, `mark-member`, `mac-member`) carries an explicit member-token branch so malformed tokens reach reference-walk scoping. |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | shared policy and firewall contracts | "When Ze does not believe the host has enough resources" | agrees | The VPP fixture tests forwarding. Group validation adds no host memory threshold. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/site/testdata` | "For Codex CLI, use the in-process adapter and verified reads" | agrees | Forwarding examples leave the adapter and its read checks unchanged. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Keep existing plugin failure handling" | agrees | Group validation changes neither plugin selection nor the outcome of startup failures. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Each plugin registers its own implied entry" | agrees | Superseded on 2026-12-14. Group resolution requires no additional plugin registration for failure handling. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | shared policy and firewall contracts | "All firewall tables referencing a dynamic policy group" | agrees | The forwarding backend lowers static addresses. Packet learning belongs to the dynamic source. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | shared policy and firewall contracts | "Refresh the shared expiry of a learned address" | agrees | This consumer does not insert learned addresses. Looking up a group never refreshes a learned deadline. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "The 2026-12-13 cross-table row above is narrowed under the Linux `nf_tables` limit: restrict each `dynamic` address group to at most one firewall table, keeping Ze's 1:1 kernel table model." | agrees | Static policy groups here still build per-table kernel sets in every referring table; the single-table restriction applies only to `dynamic` groups. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads via in-place chain and rule updates; flush and recreate a dynamic set only when its own `size` or `family` changes." | agrees | Static policy group sets carry no learned runtime entries and continue to lower cleanly alongside in-place dynamic set preservation. |
| `docs/architecture/core-design.md` | Design decisions | derived | "A commit fails when it configures a feature that programs" | agrees | The existing plane checks run after resolution. A kernel-only policy route stays kernel-only, and the VPP verifier must reject unsupported matches before apply. |
| `docs/architecture/core-design.md` | Design decisions | derived | "A configuration that holds such a mismatch is refused at" | agrees | The existing plane checks run after resolution. A kernel-only policy route stays kernel-only, and the VPP verifier must reject unsupported matches before apply. |
| `docs/architecture/core-design.md` | Design decisions | derived | "The VPP firewall verifier, not a YANG annotation, decides whether" | agrees | The existing plane checks run after resolution. A kernel-only policy route stays kernel-only, and the VPP verifier must reject unsupported matches before apply. |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every data-plane selector names the plane it programs, `kernel` or" | agrees | The existing plane checks run after resolution. A kernel-only policy route stays kernel-only, and the VPP verifier must reject unsupported matches before apply. |
| `docs/architecture/core-design.md` | Design decisions | derived | "BGP egress next-hop rewriting belongs exclusively in the export filter" | agrees | Group expansion leaves BGP export chains, next hops and implied steps unchanged. |
| `docs/architecture/core-design.md` | Design decisions | derived | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets`" | agrees | Group expansion leaves BGP export chains, next hops and implied steps unchanged. |
| `docs/architecture/core-design.md` | Design decisions | derived | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled" | agrees | Group expansion leaves BGP export chains, next hops and implied steps unchanged. |
| `docs/architecture/core-design.md` | Design decisions | derived | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`," | agrees | Group expansion leaves BGP export chains, next hops and implied steps unchanged. |
| `docs/architecture/core-design.md` | Design decisions | derived | "Explicit next-hop addresses in" | agrees | Group expansion leaves BGP export chains, next hops and implied steps unchanged. |
| `docs/architecture/core-design.md` | Design decisions | derived | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves" | agrees | Group expansion leaves BGP export chains, next hops and implied steps unchanged. |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every automatic filter-chain member Ze inserts — both built-in BGP" | agrees | Group expansion leaves BGP export chains, next hops and implied steps unchanged. |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze always starts. The configuration of one service never makes" | agrees | The firewall and `policy` hold boot (`HoldsBoot: true`), and WireGuard `allowed-ips` holds boot via its narrow `interface/wireguard` protection without blocking VPP pruning of `interface/.../dhcp` or `gre/ttl`. A policy route failure is scoped to its registered block at start. Failed reloads preserve the running configuration. |
| `docs/architecture/core-design.md` | Design decisions | derived | "The rule of 2026-11-23 above, that a configuration which holds" | agrees | The firewall and `policy` hold boot (`HoldsBoot: true`), and WireGuard `allowed-ips` holds boot via its narrow `interface/wireguard` protection without blocking VPP pruning of `interface/.../dhcp` or `gre/ttl`. A policy route failure is scoped to its registered block at start. Failed reloads preserve the running configuration. |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two rows of 2026-11-26 above hold for the additional" | agrees | The firewall and `policy` hold boot (`HoldsBoot: true`), and WireGuard `allowed-ips` holds boot via its narrow `interface/wireguard` protection without blocking VPP pruning of `interface/.../dhcp` or `gre/ttl`. A policy route failure is scoped to its registered block at start. Failed reloads preserve the running configuration. |
| `docs/architecture/core-design.md` | Design decisions | derived | "When a plugin whose `mandatory` value is `yes` fails at" | agrees | Superseded on 2026-12-14. Existing service blocks and startup refusals remain in force. |
| `docs/architecture/core-design.md` | Design decisions | derived | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without" | agrees | Changing a group updates its readers through config delivery. This design adds no BGP restart or notification path. |
| `docs/architecture/core-design.md` | Design decisions | derived | "An incomplete BGP peer definition, an undecodable peer family or" | agrees | Changing a group updates its readers through config delivery. This design adds no BGP restart or notification path. |
| `docs/architecture/core-design.md` | Design decisions | derived | "An accepted configuration commit retries every BGP neighbour whose effective" | agrees | Changing a group updates its readers through config delivery. This design adds no BGP restart or notification path. |
| `docs/architecture/core-design.md` | Design decisions | derived | "A firewall term's `source-address` and `destination-address` are leaf-lists, so the" | agrees | Both match leaves remain leaf-lists. An operator can insert or remove one reference without changing other members. |
| `docs/architecture/core-design.md` | Design decisions | derived | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in" | agrees | The packet mark rules leave MPLS route installation unchanged. |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze provides the built-in `admin` and `read-only` authorization profiles that" | agrees | The existing authorization profiles still govern configuration edits. |
| `docs/architecture/core-design.md` | Design decisions | derived | "A BGP prefix-list entry may name an address group (" | agrees | The shared address type has no length bounds. The BGP consumer owns prefix-list entry bounds. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The pipe wins: a command path names the subject and" | agrees | Only the set names and members in existing answers change. Command paths, selectors, views, rendering and dispatch stay the same. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Every pipe operation has a generic implementation that works on any answer" | agrees | Only the set names and members in existing answers change. Command paths, selectors, views, rendering and dispatch stay the same. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "When BGP graceful restart is enabled, reserve storage for its" | agrees | Only the set names and members in existing answers change. Command paths, selectors, views, rendering and dispatch stay the same. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "In `\| text` and `\| table` output, a record holding" | agrees | Only the set names and members in existing answers change. Command paths, selectors, views, rendering and dispatch stay the same. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`show bgp peer` and `show bgp family` are retired into" | agrees | Only the set names and members in existing answers change. Command paths, selectors, views, rendering and dispatch stay the same. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration" | agrees | Only the set names and members in existing answers change. Command paths, selectors, views, rendering and dispatch stay the same. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The shell commands `ze interface up`, `down`, `mtu` and `mac`" | agrees | Only the set names and members in existing answers change. Command paths, selectors, views, rendering and dispatch stay the same. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Each operational subject owns one rich, logically nested data tree." | agrees | Only the set names and members in existing answers change. Command paths, selectors, views, rendering and dispatch stay the same. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`\| status` and `\| summary` are standard pipe commands across" | agrees | Only the set names and members in existing answers change. Command paths, selectors, views, rendering and dispatch stay the same. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Human rendering (`\| text` and `\| table`) fits the terminal" | agrees | Only the set names and members in existing answers change. Command paths, selectors, views, rendering and dispatch stay the same. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Identity-keyed maps no longer exist in `show bgp*` or anywhere" | agrees | Only the set names and members in existing answers change. Command paths, selectors, views, rendering and dispatch stay the same. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`peer` vs `address` field names across all five `show bgp`" | agrees | Only the set names and members in existing answers change. Command paths, selectors, views, rendering and dispatch stay the same. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Uniform route payload shape and pipe lookup: Nest" | agrees | Only the set names and members in existing answers change. Command paths, selectors, views, rendering and dispatch stay the same. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Every command that has `\| limit` keys declares one default" | agrees | Only the set names and members in existing answers change. Command paths, selectors, views, rendering and dispatch stay the same. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "When the one word typed after a command names a" | agrees | Only the set names and members in existing answers change. Command paths, selectors, views, rendering and dispatch stay the same. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A word left over after a command's declared grammar, and" | agrees | Only the set names and members in existing answers change. Command paths, selectors, views, rendering and dispatch stay the same. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Every command declares, for each of its `\| limit` keys," | agrees | Only the set names and members in existing answers change. Command paths, selectors, views, rendering and dispatch stay the same. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "On `show bgp` and `show bgp rib`, whose" | agrees | Only the set names and members in existing answers change. Command paths, selectors, views, rendering and dispatch stay the same. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | Only the set names and members in existing answers change. Command paths, selectors, views, rendering and dispatch stay the same. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A command may not register a view (a pipe operation" | agrees | Only the set names and members in existing answers change. Command paths, selectors, views, rendering and dispatch stay the same. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A configured object whose name is the word of a" | agrees | Only the set names and members in existing answers change. Command paths, selectors, views, rendering and dispatch stay the same. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The one word typed after `show bgp rib` is an" | agrees | Only the set names and members in existing answers change. Command paths, selectors, views, rendering and dispatch stay the same. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`\| limit` is pre-processing: it narrows the command's own data," | agrees | Only the set names and members in existing answers change. Command paths, selectors, views, rendering and dispatch stay the same. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The BGP peers are their own subject, `show bgp peer`, singular as every command is" | agrees | Forwarding changes add no BGP command, peer selector, or view. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`show bgp peer` answers the peer rows themselves, a list, not the overview record" | agrees | Forwarding changes leave BGP peer row fields and `show bgp` data unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`show bgp \| summary` answers the BGP summary as the summary command of the other NOSes does" | agrees | Forwarding changes leave BGP summary and per-peer views unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | derived | "In `\| text` and `\| table`, the state cell of each peer of `show bgp \| summary` takes the Junos `State\|#Active/Received/Accepted/Damped` form" | agrees | Forwarding changes leave `show bgp \| summary` rendering and peer state cells unchanged. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Every engine operation names the message it carries or `none`" | agrees | ConfigReads adds input to existing registered participants. No new operation, event, optional dependency or bus privilege is introduced. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Engine-to-plugin event delivery never drops events on queue overflow; endpoints" | agrees | ConfigReads adds input to existing registered participants. No new operation, event, optional dependency or bus privilege is introduced. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "At boot, a plugin that only an optional dependency edge" | agrees | ConfigReads adds input to existing registered participants. No new operation, event, optional dependency or bus privilege is introduced. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Narrow exception to the 2026-11-23 bus-filter profile rule: `process.NewProcess` mints" | agrees | ConfigReads adds input to existing registered participants. No new operation, event, optional dependency or bus privilege is introduced. |
| `docs/architecture/firewall/firewall-domain-group.md` | Design decisions | derived | "Replace `firewall domain-group` with an address group: a list fed" | agrees | The remote-group design owns removal of the DNS plugin and its commands. Its replacement is the policy group's dns source. This change adds no DNS definitions. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "With no daemon running, a command that parses a config" | agrees | The external module query and config validation paths use the shared schema. No query starts a backend. |
| `docs/features/interfaces.md` | Design decisions | derived | "`ze init` claims every discovered device by default, including the" | agrees | Interface discovery and adoption stay unchanged. WireGuard peer changes go through configuration. |
| `docs/features/interfaces.md` | Design decisions | derived | "`ze init --confirm` takes only an explicit answer: `yes`, `y`," | agrees | Interface discovery and adoption stay unchanged. WireGuard peer changes go through configuration. |
| `docs/features/interfaces.md` | Design decisions | derived | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration" | agrees | Interface discovery and adoption stay unchanged. WireGuard peer changes go through configuration. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "we should use/store the hash of the yang we pre-compiled" | agrees | The changed modules go through the existing cache generation and hash check. |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit: refuse `invert yes` on `dynamic` address groups at commit, while keeping `invert yes` on `cidr`, `dns`, `url` and `country`." | agrees | Forwarding consumers here read commit-time `cidr` groups where `invert yes` is supported and handled including `Resolution.EmptyComplements`; `dynamic` inversion is refused at commit. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A fresh download generates the built-in YANG cache on its" | agrees | The changed modules go through the existing cache generation and hash check. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The interactive CLI and config editor follow shell key conventions:" | agrees | The new definitions belong to policy. No BFD ownership, session adoption, permission or editor command changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The settings a client gives feature X (the BFD timers" | agrees | The new definitions belong to policy. No BFD ownership, session adoption, permission or editor command changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them together with" | agrees | The new definitions belong to policy. No BFD ownership, session adoption, permission or editor command changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes: Standardize" | agrees | The new definitions belong to policy. No BFD ownership, session adoption, permission or editor command changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A session editor (SSH, attached console) offers adoption when it" | agrees | The new definitions belong to policy. No BFD ownership, session adoption, permission or editor command changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The adoption offer is by identity (account and origin). It" | agrees | The new definitions belong to policy. No BFD ownership, session adoption, permission or editor command changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Adopting requires the `config set` permission, the one typing the" | agrees | The new definitions belong to policy. No BFD ownership, session adoption, permission or editor command changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Only the sessions of the same user and the same" | agrees | The new definitions belong to policy. No BFD ownership, session adoption, permission or editor command changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The config editor's session verbs are verb first: `show sessions`" | agrees | The new definitions belong to policy. No BFD ownership, session adoption, permission or editor command changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The allow and deny source lists of a service are" | agrees | A service checks its own source lists. These matches are forwarding policy. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "whose socket the kernel holds" | agrees | WireGuard allowed-ips selects peers. The firewall-owned service source lists stay in the service design. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "`policy { address-group <name> }` is Ze's one named list" | agrees | Every address match here takes policy:address-member. All consumers resolve through the foundation lookup. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Refuse the commit: a deny, drop or reject rule that" | agrees | The common source refuses a list of only empty groups. Explicit none and mixed lists follow the later decisions. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "One keyword, `none`, may stand alone in any address list" | agrees | The walk refuses an empty consumer list or literal none beside another entry. The later rows govern blocking rules and empty groups in mixed lists. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A deny, drop or reject rule whose own address list" | agrees | An explicit none on a drop term keeps the rule and matches no packets. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is superseded where it refuses a blocking rule naming a group" | agrees | A group holding none has the same result as literal none on a blocking rule. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Every named definition a config references by `@name` lives under `policy`" | agrees | All six table set types move to five policy lists. Each referencing table gets kernel sets built from the shared lookup. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group names each source of its members by" | agrees | The firewall consumes cidr. The remote-group design adds dns and url through the foundation registry. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A list may name a defined empty group alongside other" | agrees | A standby group may be empty beside a prefix. Editing just the group rebuilds the referring table. |
| `docs/architecture/fleet-config.md` | Design decisions | derived | "A reload that changes the certificate a serving hub's managed" | agrees | Group edits use the existing config transaction. Fleet provisioning and listener reload stay unchanged. |
| `docs/architecture/fleet-config.md` | Design decisions | derived | "Thomas chose “Allow first provisioning and later edits from the" | agrees | Group edits use the existing config transaction. Fleet provisioning and listener reload stay unchanged. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze refuses to run VPP unmanaged. When VPP is external," | agrees | No change to VPP packaging, process ownership or recovery. VPP remains post-release. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze knows how to manage and restart an external VPP:" | agrees | No change to VPP packaging, process ownership or recovery. VPP remains post-release. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "After a failure, when the VPP process is alive, forwarding" | agrees | No change to VPP packaging, process ownership or recovery. VPP remains post-release. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "When VPP could have crashed or stopped forwarding, Ze reflects" | agrees | No change to VPP packaging, process ownership or recovery. VPP remains post-release. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "One timer: the alive test and the loss declaration use" | agrees | No change to VPP packaging, process ownership or recovery. VPP remains post-release. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "As soon as a loss is declared, Ze makes sure" | agrees | No change to VPP packaging, process ownership or recovery. VPP remains post-release. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | ""Recovered" has exactly two forms. (1) Inside the single timer" | agrees | No change to VPP packaging, process ownership or recovery. VPP remains post-release. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Blackholing during the restart is accepted. Routes are withdrawn (VPP-backed" | agrees | No change to VPP packaging, process ownership or recovery. VPP remains post-release. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "systemd configuration: Ze cannot be sure that an OS update" | agrees | No change to VPP packaging, process ownership or recovery. VPP remains post-release. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Two limits. The alive test and the loss declaration use" | agrees | No change to VPP packaging, process ownership or recovery. VPP remains post-release. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Form (1) adopts on the presence of data ("We should" | agrees | No change to VPP packaging, process ownership or recovery. VPP remains post-release. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "A recovery deadline and a crash-loop limit (N restarts inside" | agrees | No change to VPP packaging, process ownership or recovery. VPP remains post-release. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "After a withdrawal Ze keeps retrying recovery with a growing" | agrees | No change to VPP packaging, process ownership or recovery. VPP remains post-release. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "The VPP loss itself triggers no withdrawal: no VPP-backed interface" | agrees | No change to VPP packaging, process ownership or recovery. VPP remains post-release. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "A process on VPP's API socket whose pidfd does not" | agrees | No change to VPP packaging, process ownership or recovery. VPP remains post-release. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze's own VPP build is always installed with Ze: no" | agrees | No change to VPP packaging, process ownership or recovery. VPP remains post-release. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze starts only its own VPP, the one installed with" | agrees | No change to VPP packaging, process ownership or recovery. VPP remains post-release. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Every Ze patch is ported to VPP version 26, and" | agrees | No change to VPP packaging, process ownership or recovery. VPP remains post-release. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Every appliance image carries Ze's VPP, test images included, by" | agrees | No change to VPP packaging, process ownership or recovery. VPP remains post-release. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "The DEB "built the usual Debian way" of the row" | agrees | No change to VPP packaging, process ownership or recovery. VPP remains post-release. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "VPP is post-release. The first release ships the Linux kernel" | agrees | No change to VPP packaging, process ownership or recovery. VPP remains post-release. |
| `docs/architecture/update-building.md` | Design decisions | derived | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit" | agrees | The firewall change sends no BGP updates and leaves refeed unchanged. |
| `docs/architecture/update-building.md` | Design decisions | derived | "A condition-flip rebuild of a direct row (`refeed-local`) is a" | agrees | The firewall change sends no BGP updates and leaves refeed unchanged. |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "When `\| implied` modifies an existing config line (such as" | agrees | The transaction delivers policy through ConfigReads. There is no new bus participant, filter, route distribution or listener change. |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Everything on the bus is a participant named by its" | agrees | The transaction delivers policy through ConfigReads. There is no new bus participant, filter, route distribution or listener change. |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "A `send > to` list written on a participant replaces" | agrees | The transaction delivers policy through ConfigReads. There is no new bus participant, filter, route distribution or listener change. |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "A `receive > from` list limits who may address a" | agrees | The transaction delivers policy through ConfigReads. There is no new bus participant, filter, route distribution or listener change. |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "A send and a receive allow-list of message names (" | agrees | The transaction delivers policy through ConfigReads. There is no new bus participant, filter, route distribution or listener change. |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "What is written on the participant and what is written" | agrees | The transaction delivers policy through ConfigReads. There is no new bus participant, filter, route distribution or listener change. |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "The bus does not arbitrate between participants: no exclusive-role rule," | agrees | The transaction delivers policy through ConfigReads. There is no new bus participant, filter, route distribution or listener change. |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "One display shows every registered default beside what the operator" | agrees | The transaction delivers policy through ConfigReads. There is no new bus participant, filter, route distribution or listener change. |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only," | agrees | The transaction delivers policy through ConfigReads. There is no new bus participant, filter, route distribution or listener change. |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Route distribution that is not normal BGP distribution is controlled" | agrees | The transaction delivers policy through ConfigReads. There is no new bus participant, filter, route distribution or listener change. |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "An origin NLRI that carries an explicit `path-information` (Path Identifier" | agrees | The transaction delivers policy through ConfigReads. There is no new bus participant, filter, route distribution or listener change. |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "The dissemination role graph is compiled once per input generation" | agrees | The transaction delivers policy through ConfigReads. There is no new bus participant, filter, route distribution or listener change. |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "An API config session (REST, gRPC, gNMI) commits its recorded changes (delta against its starting configuration), never its whole candidate snapshot." | agrees | Forwarding policy group definitions and references commit through the standard delta-merging config transaction with no session-commit override. |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | derived | "The RIB owes no order between different prefixes it sends" | agrees | No RIB publication, forwarding refusal count or peer state changes. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | derived | "Record the exact count, latest reason and time for each" | agrees | No RIB publication, forwarding refusal count or peer state changes. |
| `docs/architecture/web-interface.md` | Design decisions | derived | "No default: refuse to start Looking Glass unless auth-mode (open," | agrees | Configuration examples in web test data change. Listeners, authentication, certificates and Looking Glass access stay unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | derived | "Login form + session cookie (matching the web UI), plus" | agrees | Configuration examples in web test data change. Listeners, authentication, certificates and Looking Glass access stay unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | derived | "Gate the JSON API under the same per-user authentication as" | agrees | Configuration examples in web test data change. Listeners, authentication, certificates and Looking Glass access stay unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | derived | "Enforce each authenticated user's RBAC profile against the underlying show" | agrees | Configuration examples in web test data change. Listeners, authentication, certificates and Looking Glass access stay unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | derived | "A browser that presents no credential to the web UI," | agrees | Configuration examples in web test data change. Listeners, authentication, certificates and Looking Glass access stay unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | derived | "The shared-secret authentication mode, and the leaf that holds its" | agrees | Configuration examples in web test data change. Listeners, authentication, certificates and Looking Glass access stay unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | derived | "The looking glass is a public service that needs neither" | agrees | Configuration examples in web test data change. Listeners, authentication, certificates and Looking Glass access stay unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | derived | "The RFC 8522 API follows the same rule as the" | agrees | Configuration examples in web test data change. Listeners, authentication, certificates and Looking Glass access stay unchanged. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "The looking glass may serve plain HTTP, because what it" | agrees | Configuration examples in web test data change. Listeners, authentication, certificates and Looking Glass access stay unchanged. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "The web and looking glass use the shared `listenerTLSMaterial` precedence." | agrees | Configuration examples in web test data change. Listeners, authentication, certificates and Looking Glass access stay unchanged. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "A certificate that cannot be presented never stops ze from" | agrees | Configuration examples in web test data change. Listeners, authentication, certificates and Looking Glass access stay unchanged. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers" | agrees | Configuration examples in web test data change. Listeners, authentication, certificates and Looking Glass access stay unchanged. |
| `docs/architecture/fleet-alarms.md` | Design decisions | derived | "For a declared device that has never connected, Thomas chose" | agrees | No new managed device state or alarms. |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Each Docker interop suite and scenario checks only the kernel" | agrees | Kernel tests declare their own Linux capability needs. Existing interop scenarios and recovery timing stay unchanged. |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "End the historical 4.2 api-flow comparison when the first route" | agrees | Kernel tests declare their own Linux capability needs. Existing interop scenarios and recovery timing stay unchanged. |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Repair the scoped VPN helper startup race in spec #4." | agrees | Kernel tests declare their own Linux capability needs. Existing interop scenarios and recovery timing stay unchanged. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "A peer with `rib from disable` answers a route refresh" | agrees | Forwarding matches use configuration. The change leaves BGP, ExaBGP, route selection and peer reactions unchanged. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Forwarding matches use configuration. The change leaves BGP, ExaBGP, route selection and peer reactions unchanged. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "An ExaBGP script is an ordinary bus endpoint that runs" | agrees | Forwarding matches use configuration. The change leaves BGP, ExaBGP, route selection and peer reactions unchanged. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "The routes of a migrated ExaBGP script skip the RIB," | agrees | Forwarding matches use configuration. The change leaves BGP, ExaBGP, route selection and peer reactions unchanged. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE delivery at Stage" | agrees | Forwarding matches use configuration. The change leaves BGP, ExaBGP, route selection and peer reactions unchanged. |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "Graceful Restart and Long-Lived Graceful Restart use symmetric `short-lived` and" | agrees | Forwarding matches use configuration. The change leaves BGP, ExaBGP, route selection and peer reactions unchanged. |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "Preserve LLGR_STALE on every further advertisement of a route whose" | agrees | Forwarding matches use configuration. The change leaves BGP, ExaBGP, route selection and peer reactions unchanged. |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "Toward an IBGP neighbour without LLGR whose `send-community` suppresses standard" | agrees | Forwarding matches use configuration. The change leaves BGP, ExaBGP, route selection and peer reactions unchanged. |
| `docs/architecture/route-selection.md` | Design decisions | derived | "The BGP RIB resolves next hops against directly connected networks" | agrees | Forwarding matches use configuration. The change leaves BGP, ExaBGP, route selection and peer reactions unchanged. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support." | agrees | Forwarding matches use configuration. The change leaves BGP, ExaBGP, route selection and peer reactions unchanged. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "Interface and neighbor change re-advertisement runs the first flip immediately," | agrees | Forwarding matches use configuration. The change leaves BGP, ExaBGP, route selection and peer reactions unchanged. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "The unit of an interface or neighbor change re-advertisement is" | agrees | Forwarding matches use configuration. The change leaves BGP, ExaBGP, route selection and peer reactions unchanged. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "A peer's link scope is published by the watch fan-out," | agrees | Forwarding matches use configuration. The change leaves BGP, ExaBGP, route selection and peer reactions unchanged. |
| `docs/architecture/meta/role.md` | Design decisions | derived | "Follow the RFC, BIRD and FRR for a private-ASN OTC" | agrees | Forwarding matches use configuration. The change leaves BGP, ExaBGP, route selection and peer reactions unchanged. |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "The short form at the edge of the tree is" | agrees | Group names use ordinary keyed lists. The printer, key uniqueness, hints and editor grammar stay unchanged. |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A list the printer groups into one multi-entry block prints" | agrees | Group names use ordinary keyed lists. The printer, key uniqueness, hints and editor grammar stay unchanged. |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A validation hint whose line is the line that opens" | agrees | Group names use ordinary keyed lists. The printer, key uniqueness, hints and editor grammar stay unchanged. |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A deactivated list entry never shares its key with another" | agrees | Group names use ordinary keyed lists. The printer, key uniqueness, hints and editor grammar stay unchanged. |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "`ze config edit -f` refuses a config name the folder's" | agrees | Group names use ordinary keyed lists. The printer, key uniqueness, hints and editor grammar stay unchanged. |
| `docs/architecture/config/system-update.md` | Design decisions | derived | "A Ze release is named YY.WW.DR: the two-digit ISO 8601" | agrees | Typed groups change neither VPP adoption nor release and appliance updates. |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "D-1, a VPP API loss with the process alive, is" | agrees | Typed groups change neither VPP adoption nor release and appliance updates. |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "When Ze adopts the VPP, retained owners are read back" | agrees | Typed groups change neither VPP adoption nor release and appliance updates. |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "Adoption happens only inside the single VPP loss timer: a" | agrees | Typed groups change neither VPP adoption nor release and appliance updates. |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "D-1 (a VPP API loss with the process alive) resolves" | agrees | Typed groups change neither VPP adoption nor release and appliance updates. |
| `docs/architecture/appliance/self-update.md` | Design decisions | derived | "The automatic update is for Linux only. The appliance is" | agrees | Typed groups change neither VPP adoption nor release and appliance updates. |
| `docs/architecture/storage-backends.md` | Design decisions | derived | "Configuration restore uses the active saved filter records in an" | agrees | Groups are delivered as configuration. No runtime store, restore or restart marker changes. |
| `docs/architecture/storage-backends.md` | Design decisions | derived | "During a live configuration restore, stage the selected configuration with" | agrees | Groups are delivered as configuration. No runtime store, restore or restart marker changes. |
| `docs/architecture/storage-backends.md` | Design decisions | derived | "Keep the BGP graceful-restart marker beside the database: a private" | agrees | Groups are delivered as configuration. No runtime store, restore or restart marker changes. |
| `docs/contributing/running-commands.md` | Design decisions | derived | "Every Go command le starts, a test run included, keeps" | agrees | The existing test runner manages scratch space and caches. |
| `docs/contributing/running-commands.md` | Design decisions | derived | "The age floor below which the store trim and" | agrees | The existing test runner manages scratch space and caches. |
| `docs/architecture/cli/command-completion.md` | Design decisions | derived | "A keyed `\| limit` key that declares a value check" | agrees | Group names complete through schema references. No command selector changes. |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/web` | "The proposed alarm defaults apply together" | agrees | Only the web download fixture changes. Fleet builds, alarms and rollout behavior stay unchanged. |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/web` | "Resource high at reconnect" | agrees | Only the web download fixture changes. Fleet builds, alarms and rollout behavior stay unchanged. |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/web` | "When a critical alarm becomes visible again" | agrees | Only the web download fixture changes. Fleet builds, alarms and rollout behavior stay unchanged. |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/web` | "For Force complete on a staged rollout" | agrees | Only the web download fixture changes. Fleet builds, alarms and rollout behavior stay unchanged. |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/web` | "Add the device Alarms tab" | agrees | Only the web download fixture changes. Fleet builds, alarms and rollout behavior stay unchanged. |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/web` | "Do not build the fleet interface in ze by default" | agrees | Only the web download fixture changes. Fleet builds, alarms and rollout behavior stay unchanged. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/firewall` | "Static policy groups hold values without per-entry expiry." | agrees | Refuse timed table entries during migration. Keep the backend timeout tests with a model fixture. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | `internal/component/firewall` | "Empty named IPv4 and IPv6 interval sets matched no source packets on the Linux test server." | agrees | Verify the empty lookup and a populated control in AC-5. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | `internal/component/firewall` | "At each apply the nftables backend deletes every Ze table it is about to program that the kernel already holds, and adds it again in the same batch with its sets and their elements, so every named set is programmed whole from the configuration at every firewall apply." | agrees | Each table builds its own sets in the existing apply batch. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | `internal/component/firewall` | "A named set element's configured `timeout` reaches the kernel as that element's timeout only when its set carries `flags-timeout`; on a `flags-interval` address set it rides the interval's start element." | agrees | The backend keeps the model flags and per-element timeout path. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | `internal/component/firewall` | "Because each apply adds a set's elements again, a configured element timeout counts from the last firewall apply rather than from the commit that wrote it, and an element the kernel expired is programmed again at the next apply." | agrees | The measured reload behavior explains ruling 11. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | `internal/component/firewall` | "`flags-dynamic` and `flags-constant` are lowered to the kernel set's dynamic and constant flags and change nothing else in Ze: no rule the firewall lowers adds or updates a set element from the packet path, so the elements of a dynamic set come only from the configuration, and Ze never changes a constant set's elements after creation because it adds the whole table again at each apply." | agrees | The firewall chooses the flags. Packet-triggered updates belong to the dynamic-group spec. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | `internal/component/firewall` | "Verify refuses `flags-constant` beside `flags-dynamic` or `flags-timeout`, and refuses an element timeout in a set without `flags-timeout`." | agrees | The model retains its flag checks for internal producers. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | `internal/component/firewall` | "Only three match fields read a named set: an address match reads an `ipv4` or `ipv6` set, a port match an `inet-service` set, and an interface match an `ifname` set. No match reads a `mark` or `ether` set." | agrees | Only address, port and interface matches need conversions. MAC and mark groups have no reader yet. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | `internal/component/firewall` | "The firewall already chooses the kernel set flags itself for the sets it builds: an address match holding more than one prefix is lowered to an anonymous set with the constant and interval flags, and the CoPP neighbor sets and the IRR sets carry the interval flag." | agrees | The existing anonymous set and producer paths continue to own their flags. |
| `docs/architecture/core-design.md` | 14b. Firewall and Traffic Control | `internal/component/firewall` | "a `@set` reference beside other members" | departs | The first and eighth rulings replace table sets with policy groups and allow references beside literals. The literal-only path retains its limits. |
| `docs/architecture/policyroute/policy-routing.md` | A `@set` reference is a copy of a firewall table's set | `internal/plugins/policyroute` | "The firewall section is a read root of the plugin" | departs | Under ruling eight the plugin reads policy definitions and builds its own sets in `ze_pr`. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Config: a typed group under `policy` (`address-group noc { cidr [ ... ]; }`, `port-group web { port [ ... ]; }`, `interface-group uplinks { interface [ ... ]; }`), and a consumer leaf holding `@<name>`, from a file, the editor or an API config session

### Transformation Path
1. Write path and commit: the leaf's shared type (foundation) judges every value against its siblings. Unknown names, a list of empty groups only, and a sourced group at a commit-only leaf are refused there. The consumers below meet only lists the foundation accepted.
2. Delivery: each registration reads `policy` through `ConfigReads`, preserving existing roots except the obsolete policy-route read of `firewall`. The network extension adds the read through `container.RegisterSiblingConfigRead`. `policy/route` stays the sole owning root of policy routing. A policy-only delivery without that owned root never creates a route. Honor an explicit removal of the owned root as deletion. Verify and apply build the same lookup from that transaction, including in forked mode. A group-only edit must recheck all referring rules. Refuse a missing delivery rather than using the previous transaction.
3. Firewall parse: `ParseFirewallConfig` receives the foundation lookup over the delivered `policy` section. The doctor constructs it from the same candidate tree. Per leaf, use these rules.
   - Literals only: today's path, unchanged.
   - A sole `@group` builds one named set per usable family, shared across terms within a table. Use `pg4_`, `pg6_`, `pgp_` and `pgi_` for address families, ports and interfaces. For a name too long for `ValidateName`, use a distinct `pgh_` prefix and the hexadecimal SHA-256 of the kind, family and name. Check generated names for collisions before apply and refuse any conflict with both origins and a rename fix. Keep the group identity for diagnostics.
   - For a mixed list, enforce the existing limit of 128 written members before expanding references. The literal subset keeps its literal checks, including the single-family check. Resolve and collapse covered prefixes for each family. Pass one prefix to the masked comparison path and several to the existing anonymous constant interval set. A group expansion does not count against the written-member limit. Retain the former set input limit of 65,536 members per generated family and reject excess at verify with the group and a split fix.
   - A group holding `none` contributes zero members; a defined empty group contributes zero members.
   - A present address leaf resolving to nobody (`LiteralNone`, `NobodyGroups` alone, or `Resolution.EmptyComplements` alone) uses a named empty set for each applicable family. An empty set lookup is always false. Never erase that predicate or pass an empty list to `PrefixListSetType`. A truly absent leaf alone omits its predicate.
   - Doctor overlap reporting (`firewall-set-overlap`): `diagnoseOverlappingIntervalSets` deduplicates overlap findings per `(group name, wider, narrower)` across tables so referencing one overlapping group in two tables produces one warning naming `policy address-group <name>` and the fix `delete policy address-group <name> cidr <narrower>`. In mixed lists lowered to anonymous sets, overlapping literal members remain refused at commit by `ParseAddressList`, overlaps internal to a referenced group are diagnosed once against the policy group, and cross-source overlaps between a group member and a literal are coalesced without emitting a stale `firewall table ... set` fix.
4. Before union or inversion, check each nonempty reference against the effective family set of the term. The effective family set starts from the table family and is narrowed by any single-family non-address match or action on the term (`icmp-type` restricts to IPv4, `icmpv6-type` and `hop-limit` restrict to IPv6, and IPv4 or IPv6 `snat`/`dnat` restricts to that NAT target's family) and by any single-family peer address predicate (for example, an IPv4 literal `source-address` alongside `destination-address @group`). Reject any nonempty group with zero members in that narrowed family set even when a literal or another compatible group would make the union usable (Decision 3: never silently drop an incompatible group). Name that group, the constraining table, match/action, or peer predicate, and suggest a compatible table/term or adding compatible members. For a mixed-family group (`HasIPv4 && HasIPv6`), narrow to the compatible family (for example, emit only the IPv4 rule when `icmp-type` or IPv4 `snat`/`dnat` is present, or only the IPv6 rule when `icmpv6-type` or `hop-limit` is present). Keep placeholders and explicit nobody distinct. Complement an inverted group in the represented families only. Intersect the narrowed term families with the families of every address predicate, literals included. An absent predicate imposes no restriction. A valid empty complement (`Resolution.EmptyComplements`) retains its original family (`HasIPv4`/`HasIPv6`) for compatibility, then contributes zero prefixes: alone it uses the named empty set; beside a host it matches only the host. A nobody predicate (`LiteralNone` or `NobodyGroups`) keeps the other side's possible families and matches nothing. Refuse disjoint nonempty predicates and an address list with no usable member for its table or narrowed term family, naming both sides and a correction. In `inet` emit the applicable IPv4 and IPv6 rules adjacent, retaining their actions and order. If both apply, use the provided twin naming convention and reject a duplicate generated term name. Coordinate with `expandProvidedTermV6` to split each term only once. Verify compatibility with the other matches and actions before apply. A backend that cannot represent a term exactly refuses it at verify.
5. Use named `inet-service` sets for port groups. Single ports use the scalar encoder. When any entry is a range, apply the interval flag and emit the sorted merged entries with `portRangeSetElements`, including a range ending at 65535. `evalPortSetMatch`, listing and readback must agree on inclusive endpoints. Interface groups use exact `ifname` keys. Static named address sets carry the interval flag. The anonymous literal path keeps its own constant flag.
6. Policy routes: change the two scalar address leaves to ordered leaf-lists of `policy:address-member`, preserving bare single values. `parsePolicyMatch` takes both delivery shapes through `configvalue.LeafList`. Replace the single-set slots in `PolicyMatch` with the resolved family matches. Use the same firewall builders as the term path, including mixed lists, nobody and `Resolution.EmptyComplements`. `referencedSets` deduplicates each needed set in `ze_pr`. `ruleTerms` preserves adjacent per-interface rules within each family. `rules_diff.go` compares resolved membership so a group edit cannot leave an old rule installed. Run the same translation at verify and apply.
7. Container check: `acceptOf` resolves destination prefixes and output interface names over the delivered lookup. Preserve the existing bridge-or-target heuristic for terms that hold usable matches, with one strict AND-condition fix: because nftables ANDs all conditions in a `when` block, a term whose `destination-address` is present and resolves to explicit `none` (`LiteralNone` / `NobodyGroups` alone) or `Resolution.EmptyComplements` (zero effective destination prefixes) matches no packets and MUST be excluded from `ForwardChain.Accepts` (so `ForwardChain.accepts()` never counts it as accepting even when `output-interface` matches the container bridge). Missing or invalid definitions propagate an error.
8. WireGuard: resolve `allowed-ips` before comparing peer state. Preserve the set of prefixes, including distinct more-specific prefixes. Reject identical prefixes on different peers of the same interface. Literal or referenced `none`, as well as `Resolution.EmptyComplements` when no sibling contributes a prefix, replaces the peer's old prefixes with no allowed addresses (clearing allowed addresses rather than failing or retaining stale prefixes). Check actual device readback.
9. At startup preserve the firewall's and `policy`'s `HoldsBoot: true` declarations (`policy` already sets `HoldsBoot: true` in `internal/component/policy/register.go`). Do NOT set `HoldsBoot: true` on `interface`, because `dataplane_start_exclude.go` refuses to prune any path under a `HoldsBoot` root and setting it on `interface` would break VPP startup pruning of kernel-only `interface/.../dhcp` and `interface/tunnel/.../gre/ttl`. Instead, protect WireGuard `allowed-ips` at startup through a dedicated narrow boot-hold root on `interface/wireguard` (satisfying `TestEveryAddressMemberLeafHasBlock` and refusing startup on an invalid WireGuard group reference while keeping VPP pruning of `dhcp` and `gre/ttl` intact). The policy-route plugin registers `policy/route[*]` as a service block, so a bad reference leaves out only the affected policy route and reports the original cause and fix. Test the reference walk, service-block pairing, and VPP `dhcp`/`gre/ttl` pruning on these paths. Failed reloads keep the previous tables, routes and peers.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config engine ↔ consumers | the foundation's shared type and reference source | foundation |
| Firewall, iface ↔ policy definitions | Delivered `policy` section through the core lookup | No new component imports (A-6) |
| Engine ↔ forked policy-route and container plugins | `policy` over `ConfigReads` | `reloadConfigSections` sends whole input on a read-root change (A-2) |

### Changed-Wire Census

**Search evidence:** 2026-12-12, scope `internal`, `test`, `docs`, `etc`, `cmd`; terms `type (ipv4|ipv6|inet-service|ifname|ether|mark)`, `flags-(interval|timeout|constant|dynamic)`, `set <name> {`, `"set":`, `firewall table <t> set `, `ParseFirewallConfig(`, `acceptOf`, `AllowedIPs`. Positive controls: `test/firewall/firewall-match-in-set-addr.ci` (writer, found), `policyroute/sets.go` `firewallSetCatalog` (reader, found). False positives excluded by reading: `iface/netlink/rpf_linux.go` (a comment describing its own nft table), `bgp/reactor/policy_reload_test.go` (a Go `type mark` struct).

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `firewall table * set *` config | writer | `test/firewall/firewall-match-in-set-addr.ci`, `firewall-match-in-set-port.ci`, `firewall-set-interval-cidr.ci`, `firewall-vyos-feedback.ci` (ipv4 and ifname sets), `firewall-set-element-timeout.ci`, `firewall-set-flags-validate.ci`; `test/parse/firewall-address-list-rejected.ci`, `firewall-nft-accepts-basic.ci`, `firewall-prefix-canonical-accepted.ci`, `policy-route-set-reference.ci`, `vyos-guide-example.ci`; `test/policy/policy-set-reference.ci` | grep, each listed file holds a `type` line | Converted to typed groups and `@name`, same members, same assertions on traffic; the two flag and timeout tests follow C-1 |
| Kernel set names in a table | writer | the firewall parse naming each group set (reserved prefix, family, group name); the kernel and VPP backends programming it (`nft/lower_linux.go` `lowerSet`) | `lowerSet` read | New names for sets that were operator-named |
| Term address leaves holding `@group` | writer | the operator; `test/parse/firewall-address-group-*.ci`, the converted census tests; the port and interface leaves likewise | YANG leaves read | New member kind beside literals; the old table-set meaning of `@name` goes with the list |
| Policy-route leaves holding `@group` | writer | the operator; `test/firewall/policy-route-address-group.ci`, the converted `policy-route-set-reference.ci` and `policy-set-reference.ci` | YANG leaves read by grep | Changed meaning: `@name` names a group, no longer a firewall table set |
| `allowed-ips` holding `@group` | writer | the operator; `test/parse/wireguard-allowed-ips-group.ci` | YANG leaf-list read | New member kind; host bits now refused |
| nft ruleset | reader | `nft/readback_linux.go`, `show firewall`, netfilter fixtures | Kernel set key and interval decoding | Check generated names and the inclusive endpoints of port ranges against offline trace. |
| `firewall table * set *` config | writer | Go test configs: `firewall/config_test.go`, `doctor_overlap_test.go`, `engine_test.go`, `ifname_hoplimit_test.go`; `policyroute/sets_test.go`, `config_test.go`; `web/handler_golden_input_test.go` with `web/testdata/handler/get-config-download.txt`; any further hit of the census terms at implementation | grep | Converted; a test whose subject was the set list itself is replaced by the group equivalent and judged (`ze-test-judge`) |
| `firewall table * set *` config | writer | docs: `docs/guide/firewall.md`, `docs/guide/policy-routing.md`, `docs/guide/migrating-from-vyos.md`, `docs/guide/ospf.md`, `docs/architecture/policyroute/policy-routing.md`, `docs/architecture/cli/command-namespacing.md`, `docs/architecture/doctor-and-health-checks.md`; published-site test data `internal/le/site/testdata/published-configuration.md`, `published-yang-config-tree.json` (regenerated from YANG) | grep | Converted; `docs/research/bird-bgp-reference.md` is a research note about BIRD, read at implementation and left if it shows no Ze config |
| `firewall table * set *` config | reader | `firewall/config.go` `parseTable`/`parseSet`; `firewall/doctor_overlap.go`; `policyroute/sets.go` `firewallSetCatalog`; the YANG schema | read | Removed with the list; doctor check retargeted (AC-14); policy routes resolve groups (AC-10) |
| Kernel set names in a table | reader | `internal/test/fixture/netfilter_fixture_firewall.go` (lists set `transient` of `ze_fw10_009`), the `.ci` fixtures that `nft list set` by name, `show firewall`, the web firewall sets page, `firewall/explain.go` | read | The names change to the generated group names; each fixture is updated to the new name and keeps its assertion |
| Term address leaves holding `@group` | reader | `firewall/config.go` `parseAddressMatch` via `ParseFirewallConfig` from `engine.go`, `register_contribution.go` (a contributed section names no group), `doctor_overlap.go`; container `acceptOf` | grep of `ParseFirewallConfig(` | Changed: every caller passes the delivered groups; a contributed section keeps its own path |
| Policy-route leaves holding `@group` | reader | `policyroute/config.go` `parsePolicyMatch`, `sets.go`, `model.go` `PolicyMatch`, `translate.go` `ruleTerms`, `rules_diff.go` | The current match holds a scalar address and one set per field. | Accept one string or several addresses and compare every resolved family before deciding to reinstall. |
| `allowed-ips` holding `@group` | reader | `iface/config.go` `parseWireguardPeer`, then `config_apply.go`, `config_apply_held.go`, `plugins/iface/netlink/wireguard_linux.go`, `plugins/iface/vpp/wireguard.go`, `mtu/cmd/run.go` | read | Changed at the parse only; downstream preserved |
| nft ruleset | writer | nftables firewall backend | `lowerSet` and `portRangeSetElements` | Named intervals and interface keys remain kernel sets. VPP verifies independently and refuses anything it cannot express. |
| Typed policy definitions | writer | `ze-policy-conf.yang` group lists, editor and API config sessions, converted repo configs | The policy module owns the augmented root. | Add the four typed definitions with one member list apiece. |
| Typed policy definitions | reader | policy reference sources, the four consumers above and container `network/verify.go` | `registry.ConfigSectionRoots`, `reloadConfigSections`, `RegisterSiblingConfigRead` | Use the candidate policy section. Reapply when only a definition changes. |

When two tables use the same old name, merge only equal definitions of the same kind. For distinct contents, choose unique policy names and rewrite each old reference according to its table. Keep unrelated policy definitions untouched. Preserve negative fixtures as negative cases with explicit reasons. Convert both source and expected output for generated fixtures. Remove obsolete recommendations to create table sets from diagnostic text, YANG help and tests. A timed set has no equivalent static lifetime under ruling 11. Never convert it silently to a permanent block.

### Integration Points
- `registry.Registration.ConfigReads` - `policy` on four registrations, replacing the policy-route `firewall` read
- `firewall.ParseFirewallConfig` - takes the delivered groups; every caller passes them
- `internal/core/policygroup` - one definition lookup over the delivered `policy` section

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers | Yes | Groups reach consumers only as config |
| No unintended coupling | Yes | Only core value types cross the boundary. No consumer imports the policy component. |
| No duplicated functionality | Yes | One resolver (the foundation's); the firewall's set list, a second definition kind, is removed |
| Zero-copy preserved where applicable | Yes | Resolution runs per commit; no per-packet work |
| Registration over hardcoding, outbound | Yes | Policy registers each additional kind using the foundation mechanisms. |
| Registration over hardcoding, inbound | Yes | Searched `parseAddressMatch`, `parsePortMatch`, `parseInterfaceMatch`, `resolveSetReferences`, `acceptOf`: none gains a name list |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | A read of `policy` alongside ownership of `policy/route` sends both sections without changing auto-load | `registry.go` `ConfigSectionRoots`, `policyroute/register.go` `configRoot` | A policy-only config could incorrectly start a reader | `TestFirewallReadsGroupLists` and `TestPolicyOnlyDeliveryHasNoPolicies` | confirmed |
| A-2 | A group-only commit resends the reader's complete input | `plugin/server/reload_compensation.go` `reloadConfigSections` checks all requested roots for changes when `ConfigReads` is nonempty | Stale kernel state | `test/reload/firewall-address-group-edit.ci` and `test/reload/wireguard-group-replace.ci` | confirmed |
| A-3 | The VPP firewall verifier judges a named group set as it judges an operator set today | `docs/architecture/core-design.md` Design decision on the VPP verifier | A group term is refused on VPP at commit, which exact-or-refuse permits | `TestVerifyRejectsPolicyGroupSets` (`internal/plugins/firewall/vpp/verify_local_test.go`) | confirmed |
| A-4 | Exact names use the existing ifname encoding | `firewall/model.go` `validateIfnameElements`, `nft/lower_linux.go` `encodeSetElementKey` | An unsupported key would match incorrectly | `TestInterfaceGroupSet`, `TestNftIntegration_IfnameSetElements`, `test/firewall/address-group-sets.ci` | confirmed (bug fixed: `KeyByteOrder: NativeEndian` on `SetTypeIfname` and `SetTypeMark` in `lowerSet`) |
| A-5 | Generated names satisfy `ValidateName` including after hashing | `firewall/model.go` `maxNameLen` is 255 | Reject a collision before applying | `TestGroupSetNameLength` (`internal/component/firewall/policy_group_test.go`) | confirmed |
| A-6 | No new component import is needed | The foundation lookup accepts a delivered policy section | A forbidden import would break a gated build | `./le arch tier check` and forked-reader tests (`test/firewall/policy-route-address-group.ci`) | confirmed |
| A-7 | Existing literal peer configs use network addresses | The old pattern permits host bits, including inputs a direct model equality test uses deliberately | Convert any config offenders, retain direct model tests | `TestRepositoryConfigsValidate` and `TestWireguardAllowedIPsHostBits` | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A generated set name collides with a provided set name (IRR, domain) | a duplicate set at apply | The reserved prefix differs from `irr_` and the domain prefix; a test lists both in one table |
| R-2 | A twin term changes the counters or order the operator reads | `show firewall` output | The twin follows the provided-set naming, right after its term; documented in the firewall guide |
| R-3 | Both address leaves name groups whose families do not meet | an empty ruleset term | Refused at commit naming both leaves (AC-7) |
| R-4 | A forked consumer resolves against a stale group list | a rule naming a deleted group | The foundation refuses deleting a group a leaf names; delivery carries the list on each commit (A-2) |
| R-5 | Converting a test loses what it proved | the converted test passes against a stub | Each converted test keeps its traffic or kernel assertion; any test whose subject goes with the list is judged by `ze-test-judge` |
| R-6 | An element timeout an operator relied on disappears | an operator config with `timeout` refused | Refuse conversion, identify each timed member and explain in the migration guide why a permanent entry changes the rule |
| R-7 | The container check still has a `@` member it cannot judge once `spec-firewall-remote-group.md` marks firewall leaves as sourced readers | a skipped sourced group | That spec owns reading stored data; until then every group here is commit-only and judged |
| R-8 | A doc or fixture keeps the old set syntax | `./le doc check all`, the fixture failing on a missing set | The census lists every carrier; the YANG removal makes a stale `.ci` config fail loudly |
| R-9 | `spec-firewall-dynamic-address-group.md` loses the table set it planned to fill | its design still names `firewall table set` | Its open question is named in its own Task by the foundation's sibling list; nothing here removes a packet-fill feature, because none exists |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A firewall table refused or a term lowered wrongly; a WireGuard peer losing a prefix; a converted test that no longer proves its case |
| How is it reverted? | Each phase is its own commit |
| Who else touches this path? | `spec-firewall-remote-group.md` (sourced groups in the firewall, domain-group removal), `spec-service-source-access-lists.md`, `spec-firewall-dynamic-address-group.md` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A config with a term `source-address @noc` through `ze config validate` | → | the shared type, `ParseFirewallConfig` with groups | `test/parse/firewall-address-group-term.ci` |
| The same config started in the daemon | → | the firewall engine applying the group sets | `test/firewall/address-group-sets.ci` (needs-linux) |
| A config holding `firewall table t set x` | → | the schema without the list | `test/parse/firewall-set-list-removed.ci` |
| A term `@standby` beside a literal, then `standby` gains a member | → | the group lowering and delivery on commit | `test/reload/firewall-address-group-edit.ci` (needs-linux) |
| A port term `destination-port @web`, an interface term `input-interface @uplinks` | → | the port and interface lowering | `test/firewall/firewall-match-in-set-port.ci` (converted), `test/firewall/firewall-vyos-feedback.ci` (converted) |
| A policy route `source-address @noc` | → | the plugin's resolution and `translate` | `test/firewall/policy-route-address-group.ci` (needs-linux) |
| A WireGuard peer `allowed-ips [ @branch 10.9.0.0/24 ]` | → | `parseWireguardPeer` resolution | `test/parse/wireguard-allowed-ips-group.ci` |
| A published container port behind a drop chain whose accept term names `@containers` | → | `acceptOf` | `test/container/port-blocked-address-group.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `address-group noc { cidr [ 198.51.100.0/24 192.0.2.7 2001:db8:100::/48 ]; }`; an `inet` table term `source-address @noc; then accept` | Commit accepted; the table holds an IPv4 set with 198.51.100.0/24 and 192.0.2.7/32 and an IPv6 set with 2001:db8:100::/48, both with the interval flag and no timeout, dynamic or constant flag; the term and its twin `<term>_v6` match on them; a packet from 192.0.2.7 is accepted | Literal-only terms keep their anonymous set: their lowering is unchanged |
| AC-2 | Two terms name `@noc` alone. A third uses `[ @noc 203.0.113.0/24 ]`. A fourth resolves two groups to 300 distinct IPv4 prefixes. | The first two share one named set per family. The third gets one anonymous interval set for IPv4 and a single masked compare for the lone IPv6 prefix. The fourth gets one IPv4 interval set containing all 300 members. | The written list still has a 128-entry limit. |
| AC-3 | `address-group standby { }` defined empty; a drop term `source-address [ @standby 10.0.0.0/8 ]` | Accepted; the term drops 10.0.0.0/8. A commit that only adds `cidr [ 192.0.2.7 ]` to `standby` changes the kernel set to hold both, and the next packet from 192.0.2.7 is dropped; the term is not edited | A defined empty group beside other members contributes nothing (tenth ruling) |
| AC-4 | A drop term `source-address @standby` alone, and an accept term `source-address @standby` alone, `standby` empty | Both refused at commit by the shared type, naming the leaf and `standby`, with the fix to add members or write `none` | `@quarantine` holding `none`, alone: AC-5 |
| AC-5 | `address-group quarantine { cidr [ none ]; }`; a drop term `source-address @quarantine`; a drop term `source-address [ none ]` | Both accepted; each lowers to a rule matching an empty set, so no packet is dropped, and the rule keeps its place and counters | In `test/firewall/address-group-sets.ci` (needs-linux), prove delivery and zero drop counters for both families. Populate the group with both senders, reload, and require both drops and a hit per family |
| AC-6 | A drop term `source-address [ @quarantine 10.0.0.0/8 ]` | Accepted; the term drops 10.0.0.0/8 only | The `none` group contributes zero members to a mixed list (foundation) |
| AC-7 | Group `mixed` (both families) and group `v6only` named in a table of family `ip`; an `inet` term combining `icmp-type`, `icmpv6-type`, `hop-limit`, or IPv4 `snat`/`dnat` (or a single-family peer address predicate) with `@mixed` or an incompatible single-family group; a term with a v4-only source group and a v6-only destination group | `mixed` lowers its compatible family only (both in `ip` tables and in `inet` terms narrowed by a single-family match/action such as `icmp-type` or `hop-limit`); refuse `@v6only` alone, in `[ @v6only 10.0.0.0/8 ]`, beside `@mixed`, and in an `inet` term constrained to IPv4 by `icmp-type`, IPv4 `snat`/`dnat`, or an IPv4-only peer predicate (and symmetrically IPv4-only groups alongside `icmpv6-type` or `hop-limit`), including under inversion (no member of the required family, naming the group and constraining match/table with a fix); the term whose leaves share no family is refused naming both leaves. Invert `0.0.0.0/0` in an IPv4 group and verify no packet matches it alone and only 192.0.2.7 matches with that host beside it | The other family never reaches an `ip` table or a single-family match/action, so narrowing a mixed group is exact while refusing an incompatible group obeys Decision 3 |
| AC-8 | `port-group web { port [ 80 443 8080-8090 ]; }`; a term `destination-port @web`; `interface-group uplinks { interface [ eth0 eth1 ]; }`; a term `input-interface @uplinks` | The table holds an `inet-service` interval set with the three entries and an `ifname` set with both names; a TCP packet to 8085 and a packet in on eth1 match | Literal port specs and literal interface names and wildcards lower as today |
| AC-9 | A config holding `firewall table t set x { type ipv4; element 192.0.2.1 {} }` | `ze config validate` and startup refuse the removed node at its path. The guide replaces the block with `policy address-group x { cidr [ 192.0.2.1 ]; }` and keeps `@x`. | None. The list is removed. |
| AC-10 | A policy route rule `source-address @noc` (both families) `then table 100`; a rule `destination-port @web` | Accepted; `ze_pr` holds the group's sets and one term per family; a packet from 198.51.100.9 is marked and routed by table 100. The two-tables ambiguity refusal no longer exists; a name that holds no group is refused by the shared type | None of the firewall-set copy survives: policy routes no longer read the firewall section |
| AC-11 | Container network 10.88.0.0/24, a published port, a forward drop chain whose accept term reads `destination-address @containers` holding 10.88.0.0/24; also a forward accept term combining `output-interface` matching the container bridge with `destination-address [ none ]`, `@quarantine`, or `@empty-comp` (`cidr [ 0.0.0.0/0 ]; invert yes;`) | No port-blocked finding when `@containers` holds 10.88.0.0/24; with `@containers` holding 10.99.0.0/24 or when `destination-address` resolves to explicit `none` or `EmptyComplements` (even beside a matching `output-interface`), `port-blocked` reports the finding naming the container, the chain and the fix | A term naming a sourced group is out of this spec's reach (commit-only, R-7) |
| AC-12 | WireGuard peer `allowed-ips [ @branch 10.9.0.0/24 ]`, `branch` = 10.1.0.0/24, 2001:db8:1::/48; a second peer with `allowed-ips [ @standby 10.20.0.0/24 ]` | The first kernel peer holds the three resolved prefixes. The second holds only 10.20.0.0/24. Verify by device readback | Literal-only peers program as today |
| AC-13 | Two peers of `wg0` reaching 10.1.0.0/24 (one through a group); a peer with `allowed-ips 10.0.0.1/24` | The first refused naming both peers and the prefix, fix: remove it from one peer; the second refused with the member rule's fix `set ... allowed-ips 10.0.0.0/24` | The same prefix on peers of different interfaces: separate cryptokey tables; `10.0.0.1` alone stored as /32 |
| AC-14 | Group `g` with `10.0.0.0/8` and `10.1.0.0/16`, named alone by terms in two different firewall tables, and also named beside a literal in a mixed list | Accepted; each kernel set holds the coalesced range; `ze doctor` reports exactly one deduplicated `firewall-set-overlap` warning for `(g, 10.0.0.0/8, 10.1.0.0/16)` naming the group and the fix `delete policy address-group g cidr 10.1.0.0/16` (never duplicated per table and never emitting a stale `firewall table ... set` fix for anonymous mixed sets) | Groups whose members do not overlap: no finding |
| AC-15 | The boot-stop case of `test/firewall/firewall-set-flags-validate.ci`, written with a term naming an unknown group | `ze -` exits 1 naming the leaf and the name, with the fix; no firewall table is applied | Defined groups boot |
| AC-16 | Firewall literal-list tests and the old mixed set refusal | `TestParseAddressListRefusals`, `TestParseAddressListRefusesNoMember`, `TestParseAddressListEntryCap` and the existing host-bit and mixed-family checks retain their assertions. In `firewall-address-list-rejected.ci` keep the negative test for an unknown reference beside a literal, add acceptance and membership checks for the defined group beside that literal, and submit the altered third case to `ze-test-judge`. | The old refusal of a valid reference beside a literal contradicts ruling ten. The foundation alone keeps it until this consumer migrates. |
| AC-17 | The repository carriers in the census, including duplicate names with different contents in two tables | Converted positive configurations match the same packet populations. Each negative test still asserts its failure and fix or has an independently judged replacement. Each kernel-listing fixture checks the new name and members. | Timeout behavior has a separate decision in AC-18. |
| AC-18 | Removal of static per-entry expiry in `firewall-set-element-timeout.ci` and `firewall-set-flags-validate.ci` | Preserve the model and backend tests and functional kernel readback of a timed element through a fixture using the existing kernel set model. Exercise invalid flag combinations on the same model and retain the startup refusal in AC-15. Submit every changed assertion to `ze-test-judge` with C-1 and the governing ruling. | Only the operator's syntax and explicitly approved behavior may change. |
| AC-19 | Define all four typed groups, a same-name group of a different kind, malformed marks and MACs, a nested reference and a wrong-kind reference | The editor offers only names in the right kind. Wrong kinds and malformed entries fail with their path and fix. Unused valid definitions do not produce kernel sets. Deleting or emptying a referenced scalar group fails. | No mark or MAC field exists to consume those groups yet. |
| AC-20 | Change only a group while a forked reader runs, then reference a missing group at startup from the firewall, WireGuard `allowed-ips`, or a policy route; separately start on VPP with kernel-only `interface/.../dhcp` and `interface/tunnel/.../gre/ttl` | Commit, reload and offline validation agree. Reload refuses invalid changes and retains the last installed state. A bad firewall or WireGuard `allowed-ips` reference stops startup. VPP startup still prunes kernel-only `interface/.../dhcp` and `gre/ttl` because `HoldsBoot` is NOT set on the broad `interface` root. A bad policy route is excluded with its own diagnostic. | Other valid policy routes remain installed. |
| AC-21 | A policy route names a group beside a literal, an output interface group contains a container bridge, and a WireGuard peer changes from prefixes to `none` or an empty complement (`cidr [ 0.0.0.0/0 ]; invert yes;`) | Packets from either source take the policy route. The bridge check recognizes the interface unless `destination-address` on the same term resolves to `none` or `EmptyComplements`. Kernel readback shows no allowed addresses left for the peer in both clearing cases. | Other peers retain their own prefixes. |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Allows the NOC prefixes of both families in one firewall term by name | config → shared type → firewall parse → nft sets and twin | `test/firewall/address-group-sets.ci` |
| 2 | Pre-configures an empty standby group in a drop rule, later fills it | config → firewall parse → commit of the group only → nft set changes | `test/reload/firewall-address-group-edit.ci` |
| 3 | Routes the NOC by policy | config → policy route → `ze_pr` | `test/firewall/policy-route-address-group.ci` |
| 4 | Gives a WireGuard branch its prefixes by group | config → iface parse → kernel peer | `test/parse/wireguard-allowed-ips-group.ci` and `test/reload/wireguard-group-replace.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestParseTermGroupSetsPerFamily` (`internal/component/firewall/policy_group_test.go`) | AC-1: per-family named sets and their flags | PASS |
| `TestGroupSetSharedAcrossTerms`, `TestMixedLeafAnonymousSet` (`internal/component/firewall/policy_group_test.go`) | AC-2 | PASS |
| `TestStandbyGroupBesideLiteral` (`internal/component/firewall/policy_group_test.go`) | AC-3 | PASS |
| `TestNoneLowersToEmptySet`, `TestNoneGroupInMixedList` (`internal/component/firewall/policy_group_test.go`) | AC-5, AC-6 | PASS |
| `TestGroupFamilyInIPTable`, `TestGroupFamiliesDoNotMeet`, `TestWrongFamilyBesideUsableMember`, `TestInetSingleFamilyMatchWithGroup` (`internal/component/firewall/policy_group_test.go`) | AC-7 (including `icmp-type`, `icmpv6-type`, `hop-limit`, `snat`/`dnat`, and single-family peer predicates) | PASS |
| `TestPortGroupSet`, `TestInterfaceGroupSet` (`internal/component/firewall/policy_group_test.go`), `TestPortAndInterfaceGroupGrammarVsMatchLeaf` (`internal/component/policy/typed_group_test.go`) | AC-8, AC-19 (group forbids comma-list/wildcard; literal match keeps them; malformed tokens reach reference walk) | PASS |
| `TestRemovedSetListRefused` (`internal/component/firewall/policy_group_test.go`) | AC-9 | PASS |
| `TestGroupSetNameLength` (`internal/component/firewall/policy_group_test.go`) | A-5 | PASS |
| `TestOverlapNamesGroup`, `TestOverlapDeduplicatedAcrossTables` (`internal/component/firewall/doctor_overlap_test.go`) | AC-14 (deduplication across tables and mixed-list behavior) | PASS |
| `TestFirewallReadsGroupLists` (`internal/component/firewall/policy_read_test.go`) | A-1 | PASS |
| `TestPolicyRouteGroupSets` (`internal/plugins/policyroute/groups_test.go`) | AC-10 | PASS |
| `TestAcceptOfGroup`, `TestAcceptsRejectsUnmatchableDestinationBesideBridge` (`internal/plugins/container/network/policy_test.go`) | AC-11, AC-21 (explicit `none` and `EmptyComplements` prevent `accepts()` even when `output-interface` matches) | PASS |
| `TestTypedPolicyGroups`, `TestTypedGroupCompletion`, `TestGroupDefinitionScope` (`internal/component/policy/typed_group_test.go`), `TestWireguardBootHoldPreservesVPPInterfacePruning` (`internal/component/policy/wireguard_holds_boot_test.go`) | AC-19, AC-20, including same spelling for two kinds and VPP pruning of `dhcp`/`gre/ttl` | PASS |
| `TestGroupPortRangeTraceAndReadback` (`internal/plugins/firewall/nft/readback_linux_test.go`), `TestGroupMixedWithProvidedTwin` (`internal/component/firewall/policy_group_test.go`) | AC-7, AC-8, including 65535 and generated-name conflicts | PASS |
| `TestWireguardAllowedIPsGroup`, `TestWireguardAllowedIPsEmptyComplement`, `TestWireguardPrefixOnTwoPeersRefused`, `TestWireguardAllowedIPsHostBits` (`internal/component/iface/wireguard_test.go`) | AC-12, AC-13, AC-21 | PASS |
| `TestNftIntegration_IfnameSetElements` (`internal/plugins/firewall/nft/integration_linux_test.go`), `TestVerifyRejectsPolicyGroupSets` (`internal/plugins/firewall/vpp/verify_local_test.go`), `TestBuildDiffSectionsParentAndNestedBothDeclared` (`internal/component/plugin/server/reload_test.go`) | A-3, A-4 (`KeyByteOrder: NativeEndian` fix), and nested `interface/wireguard` reload routing fix | PASS |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Written members of one address leaf | 1-128 | 128 | 0 | 129 |
| Generated set name | 255 bytes before fallback | 251-byte name plus prefix | empty name rejected | 252 bytes triggers hashing |
| Expanded family | 0 to 65536 | 65536 | 0 for explicit nobody or a valid empty complement | 65537 |
| Port and range endpoints | 1 to 65535 | 65535 | 0 or reversed | 65536 |
| Exact interface name | 1 to 15 bytes | 15 | empty | 16 |
| Mark | 0 to 4294967295 | 0xffffffff | -1 | 0x100000000 |
| MAC address | 6 hexadecimal bytes | ff:ff:ff:ff:ff:ff | 5 bytes | 7 bytes |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `firewall-address-group-term`, `firewall-set-list-removed`, `firewall-address-group-empty-alone`, `firewall-address-group-none` | `test/parse/` | AC-4, AC-5, AC-9 | PASS |
| `address-group-sets`, `policy-route-address-group` | `test/firewall/` (needs-linux) | AC-1, AC-8, AC-10 | PASS |
| `firewall-address-group-edit` | `test/reload/` (needs-linux) | AC-3 | PASS |
| `wireguard-allowed-ips-group`, `wireguard-allowed-ips-duplicate` | `test/parse/` | AC-12, AC-13 | PASS |
| `port-blocked-address-group` | `test/container/` | AC-11 | PASS |
| `typed-policy-groups`, `group-definition-start`, `policy-route-mixed-group` | `test/parse/`, `test/reload/`, `test/firewall/` | AC-19 to AC-21, including the forked delivery and refusal checks | PASS |
| `wireguard-group-replace` | `test/reload/` (needs-linux) | AC-12 and AC-21, read back both families before and after clearing a peer | PASS |
| The twelve converted `.ci` files of the census | `test/firewall/`, `test/parse/`, `test/policy/` | AC-15 to AC-18 | PASS |

### Interop Tests (Scope: protocol)
N-A: no wire protocol changes. The firewall and policy routes program the local kernel; WireGuard peers never see the other side's allowed IPs.

## Subsystems changed
- `internal/component/policy` - four typed lists, their source registrations, definition blocks, validation and completion
- `internal/core/policygroup` - shared member rules for typed groups and resolution over the foundation lookup
- `internal/plugins/firewall/nft` - interval encoding for named port ranges and readback
- `internal/component/web` - converted config download test and its expected output
- `internal/le/site/testdata` - regenerate the published schema fixture and convert its examples
- `internal/component/firewall` - the `set` list removed from the YANG and the parser; address, port and interface leaves take the corresponding shared typed reference; per-table group sets and twins; the overlap doctor check names the group
- `internal/plugins/policyroute` - resolves groups itself and builds their sets in `ze_pr`; the firewall read root goes
- `internal/plugins/container/network` - the port-blocked check reads a group's prefixes
- `internal/component/iface` - WireGuard `allowed-ips` takes the typed reference; resolution and the two-peer refusal
- `test/firewall` - the firewall functional tests that declared a set, converted; the group set and policy-route group tests
- `test/parse` - the parse tests that declared a set, converted; the group, removal, empty, `none` and WireGuard tests
- `test/policy` - `policy-set-reference.ci` converted
- `test/reload` - the group edit test
- `test/container` - the port-blocked group test
- `internal/test/fixture` - the netfilter fixtures that list a set by name

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `ze-firewall-conf.yang` loses `list set` and its typedef `@` patterns; `ze-iface-conf.yang` `allowed-ips`; the policy-route leaves |
| YANG validation constraints | Yes | Shared address type and typed port, interface, mark and MAC member rules |
| YANG custom validators | Yes | Each additional definition registers its reference source and scoped member checks. Policy-route match leaves take the corresponding type. |
| CLI commands/flags | No | none |
| CLI grammar (keyword before value) | N-A | no command |
| Editor autocomplete | Yes | `@` offers the groups of the leaf's type (foundation's source) |
| Functional test for new RPC/API | N-A | no RPC |
| Pipe completeness | N-A | no command |
| Env var registration | No | config only |
| Doctor check for runtime dependencies | N-A | no runtime dependency |
| Doctor code per problem class | Yes | the overlap finding keeps `codeDoctorFirewallSetOverlap` and names the group; every other refusal is a commit-time refusal |
| Prometheus counters/metrics | No | set counters as today |
| BGP family surface | N-A | none |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature? | Yes | the address-group `features/` entry gains the firewall, policy-route and WireGuard consumers |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`; the firewall `set` list removal |
| 3 | CLI command added/changed? | No | - |
| 4 | API/RPC added/changed? | No | - |
| 5 | Plugin added/changed? | Yes | `docs/architecture/policyroute/policy-routing.md` and `docs/guide/firewall.md` explain the policy read and the removal of table-local definitions. |
| 6 | Has a user guide page? | Yes | `docs/guide/firewall.md`, `docs/guide/policy-routing.md`, `docs/features/interfaces.md` (WireGuard), `docs/guide/migrating-from-vyos.md` (WireGuard peer examples), `docs/guide/ospf.md` |
| 7 | Wire format changed? | No | - |
| 8 | Plugin SDK/protocol changed? | No | - |
| 9 | RFC behavior changed? | No | - |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/runner-architecture.md` describes the compiled fixture proving kernel timeout and flag behavior. |
| 11 | Affects daemon comparison? | Yes | `docs/guide/migrating-from-vyos.md`: a VyOS `address-group`, `port-group` and `interface-group` map to the typed policy groups |
| 12 | Internal architecture changed? | Yes | `docs/architecture/core-design.md` 14b; `docs/architecture/policyroute/policy-routing.md`; `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` Facts; `docs/architecture/doctor-and-health-checks.md`; `docs/architecture/cli/command-namespacing.md` |
| 13 | Route metadata keys? | No | - |
| 14 | Prometheus counters? | No | - |
| 15 | Registered inventory changed? | Yes | `docs/architecture/config/yang-config-design.md` lists typed reference sources and scoped definition checks. |
| 16 | Changed source referenced by doc anchors? | Yes | found per phase with `./le spec citation anchors spec plan/post-release/features/spec-address-group-consumers-1-forwarding.md` |
| 17 | Existing docs show examples for this area? | Yes | every `set` example in the guides becomes a group example |

## Design presentation

### What changes

The firewall stops keeping named lists of its own. What an operator wrote as `firewall table filter set blocked { type ipv4; flags-interval; element 192.0.2.0/24 {} }` becomes `policy address-group blocked { cidr [ 192.0.2.0/24 ]; }`, and the term keeps writing `@blocked`. Port and interface sets become `port-group` and `interface-group`. The firewall builds each group's kernel set itself, in every table whose terms name it, choosing the interval flag where the members need it and no other flag.

A firewall term, a policy route and a WireGuard peer can name groups beside literal prefixes. One group may hold both families: an `inet` term naming it gets a twin for IPv6. A pre-configured empty group beside other members contributes nothing, so the operator later edits only the group. An explicit `none`, alone or through a group, is accepted even on a drop rule and matches nobody.

### Before and after

1. Before: `set blocked { type ipv4; flags-interval; element 192.0.2.0/24 {} }` in table `filter`, and `source-address @blocked`. After: `policy { address-group blocked { cidr [ 192.0.2.0/24 ]; } }`, the same term; the kernel table `ze_filter` holds the group's set. The old block is refused with the conversion described in the guide.
2. Before: `source-address [ 198.51.100.0/24 2001:db8:100::/48 ]` is refused (two families in one term). After: `source-address @noc` with both prefixes in `noc` is accepted and matches both families.
3. Before, a named set beside a prefix fails. After, `policy { address-group standby { } }` and `when { source-address [ @standby 10.0.0.0/8 ]; } then { drop; }` drop 10.0.0.0/8. Adding `cidr [ 192.0.2.7 ]` to `standby` drops that host too.
4. Before: `policy route pbr rule 1 when source-address @noc-set` copies one firewall table's set and is refused when two tables declare that name. After: `@noc` names the group and works on both families.
5. Before, the peer parser stores strings without checking other peers. After, `allowed-ips 10.1.0.0/24` on two peers of `wg0` fails with both peer names and the command to remove one assignment.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep `firewall table set` beside groups | Forbidden by the 2026-12-12 decision row (no named definition inside a consumer block) |
| A config conversion that rewrites old `set` blocks | Pre-release: the infrastructure for format conversion stays, but the per-change conversion code is written only after a stable release; the repository's configs are converted instead |
| Expand every group into the literal anonymous set | Keeps the 128-member and one-family limits the group exists to lift, and loses the shared named set `show firewall` lists |
| One named set per term leaf even for mixed lists | Generated names from table, chain, term and leaf can exceed the 255 limit in `internal/component/firewall/model.go` `ValidateName`. An anonymous set needs no name |
| Policy routes keep reading the firewall section | Nothing left there to read once the set list goes |

### Documents departed from

`docs/architecture/core-design.md`, 14b. Firewall and Traffic Control, describes the refusal of a table set beside another member. Before, `source-address [ @noc 192.0.2.7 ]` fails. After, `@noc` names a policy group and the rule takes the union. The first, eighth and tenth rulings require this change. Update section 14b with the removal and conversion.

`docs/architecture/policyroute/policy-routing.md`, A `@set` reference is a copy of a firewall table's set. Before, `source-address @noc` copies a set from a single firewall table. After, it resolves `policy address-group noc` directly. The eighth ruling removes the firewall read and the ambiguity refusal. Replace the section when policy routes migrate.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Per-entry expiry in static policy groups | Values only. Keep timeout support in the kernel model and reject timed entries during migration. | Decided 2026-12-12, ruling 11 |
| C-2 | Incompatible family in a mixed list | Refuse the incompatible reference before combining alternatives. Keep mixed-family groups with a usable family. | Decided 2026-12-12, decision 3 |

## Implementation Steps

1. **Phase: wiring and typed definitions** - add the four typed lists and reference sources. Register `policy` reads, preserving existing reads needed before migration. Exercise validation, completion and invalid definition scoping (AC-19, AC-20).
2. **Phase: forwarding migration** - switch the match types, lower firewall and policy-route groups, update the container check, remove `list set` and its parser, drop the policy-route firewall read and convert all users in one coherent change. Test both named and mixed matches, family splits, overlap checks, forked delivery and every converted fixture (AC-1 to AC-11 and AC-14 to AC-21). Follow ruling 11 (C-1): static policy groups hold values only while retaining kernel-model timeout tests.
3. **Phase: WireGuard** - add the shared type, resolution, boot and two-peer checks. Convert config examples with host bits and verify the kernel state after group edits (AC-12, AC-13, AC-20 and AC-21).

Each phase edits the pages its change makes wrong before the next starts.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| One resolution | No independent name lookup outside `internal/core/policygroup` |
| Exact or refuse | No group member dropped or approximated in any lowering |
| Preservation | The AC-16 literal assertions and model and backend tests remain. Changed acceptance cases have independent judgments. |
| No layering | No code path accepts the old `set` list |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Firewall groups | `test/firewall/address-group-sets.ci` |
| Set list removed and repository converted | `test/parse/firewall-set-list-removed.ci`; the converted census tests |
| Policy-route groups | `test/firewall/policy-route-address-group.ci` |
| WireGuard groups | `test/parse/wireguard-allowed-ips-*.ci` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Fail-open | An unknown group refuses; a group of only empty members refuses alone; `none` matches nobody; no member is skipped |
| Silent loss | A removed set leaf is refused, never ignored |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| A-1, A-2 or A-6 broken | Back to DESIGN with the judge |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- A group in a term is a set the firewall builds from config: the provided-set shape without a second owner.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Lone group lowers to a shared named set, mixed list to an anonymous set | one named set per leaf | Names stay short and the shared set is visible |
| Table family selects members | refuse a mixed group in `ip` | Exact: the other family never reaches the table |
| Explicit nobody lowers to an empty set | omit the rule | The rule keeps its place and counters, and a later edit fills it |
| Two peers, one prefix refused | silent last-wins | A silently wrong value must not be reachable |

## Known Limitations
- Sourced groups (`dns`, `url`) are refused at every leaf here until `spec-firewall-remote-group.md` marks them as readers.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [x] Metadata table present
- [x] No code snippets
- [x] Subsystems changed names directories, not files
- [x] AC-N rows carry testable assertions

### Goal Gates (MUST pass)
- [x] AC-1..AC-21 all demonstrated
- [x] The scoped package tests of each changed package, `./le test firewall`, `./le test functional parse`, `./le test policy`, run by the main thread
- [x] Every A-N confirmed or broken

### TDD
- [x] Tests written
- [x] Tests FAIL (red phase verified before implementation across Phases 1-3)
- [x] Tests PASS (all unit, userns kernel, QEMU kernel, web golden, site, integration compile, and `TestRepositoryConfigsValidate` runs PASS with exit 0)
- [x] Boundary tests for all numeric inputs
- [x] Functional `.ci` tests for end-to-end behavior
- [x] Interop tests for protocol features (N-A: no wire protocol)

### Closure
- [x] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [x] `/ze-review` gate clean
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove plan/post-release/features/spec-address-group-consumers-1-forwarding.md` only

---

## Implementation Summary

### What Was Implemented
- **Phase 1 (Typed policy groups and `ConfigReads` wiring):**
  - Added `port-group`, `interface-group`, `mark-group`, and `mac-group` lists and corresponding `port-member`, `interface-member`, `mark-member`, and `mac-member` union typedefs (each with an unrestricted `member-token` branch so malformed definitions reach reference-walk scoping) in `internal/component/policy/yang/ze-policy-conf.yang`.
  - Added shared literal parsing, coalescing, and typed group resolution in `internal/core/policygroup/typed.go` (`KindPort`, `KindInterface`, `KindMark`, `KindMAC`, `ParsePortGroupEntry`, `CoalescePortRanges`, `ResolvePort`, `ResolveInterface`, `ParseMark`, `ParseMAC`) and wired `policygroup.Lookup` (`source.go`) over delivered `policy` sections.
  - Registered reference sources, wildcard definition blocks, scoped member validators, and per-kind tab completion in `internal/component/policy/typed_group.go` and `register_reference.go`.
  - Wired `ConfigReads: ["policy"]` on `firewall`, `policyroute`, `iface`, and `container/network` (`RegisterSiblingConfigRead`), and registered `policy/route[*]` as a service block (`internal/plugins/policyroute/register.go`).
- **Phase 2 (Forwarding migration, table-local set removal, and census conversion):**
  - Removed `list set` and table-local set typedef patterns from `internal/component/firewall/yang/ze-firewall-conf.yang` and removed the table-set parser from `internal/component/firewall/config.go`; switched firewall address, port, and interface match leaves to `policy:address-member`, `policy:port-member`, and `policy:interface-member`.
  - Implemented per-table policy-group set lowering, family narrowing (`icmp-type`, `icmpv6-type`, `hop-limit`, `snat`/`dnat`, peer predicates), dual-family `<term>_v6` twinning, mixed-list anonymous sets (128 written-member cap, 65,536 expanded-member cap), `none` / `EmptyComplements` empty interval sets (`pg4__empty`, `pg6__empty`), SHA-256 `pgh_` name-length fallback with collision checks, and deduplicated `firewall-set-overlap` doctor reporting in `internal/component/firewall/policy_group.go`, `config.go`, `address_list.go`, `doctor_overlap.go`, `engine.go`, and `explain.go`.
  - Updated nftables lowering and readback (`internal/plugins/firewall/nft/lower_linux.go`, `readback_linux.go`) for named `inet-service` interval port-range sets (including 65535), exact `ifname` set keys, and offline trace/readback parity; verified VPP refusal in `internal/plugins/firewall/vpp/verify_local_test.go`.
  - Migrated `internal/plugins/policyroute` (`yang/ze-policyroute-conf.yang`, `config.go`, `model.go`, `sets.go`, `translate.go`, `rules_diff.go`, `rules_linux.go`, `rules_other.go`, `register.go`): dropped `firewall` from `ConfigReads`, converted `source-address` and `destination-address` to ordered `policy:address-member` leaf-lists, resolved `@port-group` matches, generated deduplicated sets in `ze_pr`, installed dual-family IPv4/IPv6 `ip rule`s, and diffed resolved membership on reload.
  - Updated `internal/plugins/container/network` (`policy.go`, `verify.go`, `register.go`) so `acceptOf` resolves destination address groups and output interface groups from the delivered `policy` section and excludes terms whose `destination-address` resolves to explicit `none` or `EmptyComplements` even beside a matching container bridge.
  - Converted all 12 census `.ci` files (`test/firewall/`, `test/parse/`, `test/policy/`), compiled netfilter fixture (`internal/test/fixture/netfilter_fixture_firewall.go`), web download golden (`internal/component/web/testdata/handler/get-config-download.txt` + `handler_golden_input_test.go`), and published-site fixtures (`internal/le/site/testdata/published-configuration.md`, `published-yang-config-tree.json`).
  - Promoted all 14 new functional `.ci` tests to `test/parse/`, `test/firewall/`, `test/reload/`, and `test/container/`.
- **Phase 3 (WireGuard `allowed-ips` and narrow `interface/wireguard` boot-hold):**
  - Switched `interface wireguard * peer * allowed-ips` in `internal/component/iface/yang/ze-iface-conf.yang` to `policy:address-member`.
  - Resolved `allowed-ips` through `policygroup.ResolveStatic` in `internal/component/iface/config.go` (`parseWireguardPeer`), refusing host bits with canonical repair commands, refusing duplicate prefixes across peers of the same interface, and clearing allowed addresses on reload when replaced by `none` or `EmptyComplements`.
  - Added a dedicated narrow boot-hold root on `interface/wireguard` in `internal/component/iface/register.go` (`BootHoldRoots`) so invalid WireGuard `allowed-ips` references halt startup and satisfy `TestEveryAddressMemberLeafHasBlock` without setting broad `HoldsBoot` on `interface` (preserving VPP startup pruning of kernel-only `interface/.../dhcp` and `interface/tunnel/.../gre/ttl`).
- **Supporting directories touched outside `## Subsystems changed`:**
  - `internal/component/plugin/registry`: added `BootHoldRoots` to `Registration` for narrow root-level boot-hold protection.
  - `internal/component/config`: honored `BootHoldRoots` in `dataplane_start_exclude.go`.
  - `internal/component/plugin/server`: fixed `buildDiffSections` via `matchingDeclaredRoots` (and removed dead `groupRootFor`) so nested declared roots never starve parent roots on reload diffs.
  - `internal/plugins/firewall/vpp`: added `TestVerifyRejectsPolicyGroupSets` confirming A-3 VPP verifier refusal of policy-group sets.
  - `internal/le/doc/check`: removed the 2 closed-spec exemptions from `retired_selector.go`.
  - `internal/le/repo`: updated `numberparse-allowlist.txt` for `firewall/config.go` (`7` -> `6`) and `policygroup/typed.go` (`1`).

### Bugs Found/Fixed
- **Kernel `ifname` / `mark` set key byte order (`internal/plugins/firewall/nft/lower_linux.go` `lowerSet`):** Linux `nf_tables` expects `KeyByteOrder: binaryutil.NativeEndian` on `SetTypeIfname` and `SetTypeMark` sets; omitting it caused kernel element programming/matching failures on `pgi_*` interface-group sets. Fixed in `lowerSet` and proven by `TestNftIntegration_IfnameSetElements` (`internal/plugins/firewall/nft/integration_linux_test.go`) and `test/firewall/address-group-sets.ci` (QEMU kernel PASS).
- **Reload diff section starvation with nested declared roots (`internal/component/plugin/server/reload.go` `buildDiffSections` / `matchingDeclaredRoots`):** When both a parent root (`interface`) and a nested root (`interface/wireguard`) were declared, `buildDiffSections` routed edits exclusively to the longest matching root, starving the parent `interface` plugin of WireGuard reload diffs. Fixed via `matchingDeclaredRoots` so every matching declared root receives its diff section, proven by `TestBuildDiffSectionsParentAndNestedBothDeclared` (`internal/component/plugin/server/reload_test.go`), `test/reload/wireguard-group-replace.ci`, and `test/reload/tx-iface-wireguard-modify.ci` (both QEMU kernel PASS).

### Documentation Updates
- **10 clean documentation files updated:**
  - `features/policy-address-group.md` (`<!-- source: internal/component/policy/yang/ze-policy-conf.yang ... -->`, `internal/core/policygroup/typed.go`, `internal/component/policy/typed_group.go`, `internal/component/firewall/policy_group.go`)
  - `docs/guide/firewall.md` (typed policy groups, table-local set removal and conversion guide, per-table sets, twin terms, `none` / empty standby groups, overlap diagnostics)
  - `docs/guide/policy-routing.md` (`policy` read root, ordered address leaf-lists, `@port-group` references, dual-family `ip rule`s)
  - `docs/guide/migrating-from-vyos.md` (VyOS `address-group`, `port-group`, `interface-group` mapping to `policy` groups, WireGuard peer examples)
  - `docs/features/interfaces.md` (WireGuard `allowed-ips` policy group resolution, host-bits refusal, duplicate-prefix refusal, `none` clearing, narrow `interface/wireguard` boot-hold)
  - `docs/architecture/policyroute/policy-routing.md` (departed section replaced: "Policy group resolution in `ze_pr`", `policy/route[*]` service-block scoping, `rules_diff.go` resolved comparison)
  - `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` (new "Per-table policy-group sets" section with `policy_group.go` / `config.go` / `model.go` anchors)
  - `docs/architecture/config/yang-config-design.md` (typed reference sources and scoped definition validators)
  - `docs/DESIGN.md` (added `firewall-wireguard` row to Shipped Plugins table for `doc check all`; verified `docs/architecture/cli/command-namespacing.md` had zero firewall set examples)
  - `docs/architecture/container/network.md` (`acceptOf` group resolution and `none`/`EmptyComplements` exclusion)
- **4 shared documentation files isolated in hunk patches (`tmp/session/2026-12-14-054545/scratch/spec3-hunks/`):**
  - `docs/guide/configuration.md` (`docs-configuration.patch`)
  - `docs/architecture/core-design.md` (`docs-core-design.patch` — departed section 14b updated)
  - `docs/architecture/doctor-and-health-checks.md` (`docs-doctor.patch`)
  - `docs/architecture/testing/runner-architecture.md` (`docs-runner-arch.patch`)
- **News fragment created:** `website/changes/fragments/address-group-consumers-1-forwarding.md` (validated against `website/changes/fragments/README.md` and `internal/le/commit/newsfragment.go`).
- **Retired selector exemptions cleaned:** removed the two closed-spec exemptions from `internal/le/doc/check/retired_selector.go`.
- **`./le doc check all`:** ran during closure preparation; 0 findings in spec-owned files (results reported in closure handback).

### Deviations from Plan
- **Broad `HoldsBoot` on `interface` replaced with narrow `interface/wireguard` boot-hold:** Setting `HoldsBoot: true` on `interface` would block VPP startup pruning of kernel-only `interface/.../dhcp` and `interface/tunnel/.../gre/ttl`. Implemented a dedicated narrow boot-hold root on `interface/wireguard` (`internal/component/iface/register.go`) and repaired `buildDiffSections` (`matchingDeclaredRoots`) so both parent `interface` and nested `interface/wireguard` receive reload diffs cleanly.
- **No edit needed to `docs/guide/ospf.md`:** Verified by grep (`grep -n -E 'firewall|address-group|flags-' docs/guide/ospf.md` returned 0 hits) that `docs/guide/ospf.md` contained no firewall set examples.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | Assumed A-4 `SetTypeIfname` lowering needed no byte-order change in `lowerSet` | Linux `nf_tables` requires `KeyByteOrder: binaryutil.NativeEndian` on `SetTypeIfname` and `SetTypeMark` sets | Kernel integration test `TestNftIntegration_IfnameSetElements` and QEMU `address-group-sets.ci` | Fixed `lowerSet` in `internal/plugins/firewall/nft/lower_linux.go` and added unit/kernel coverage |
| approach | With `firewall-wireguard` declaring nested `ConfigRoots: ["interface/wireguard"]` alongside `interface`'s `ConfigRoots: ["interface"]`, `buildDiffSections` starved parent `interface` on WireGuard reload diffs | `buildDiffSections` routed diffs only to the single longest matching declared root | QEMU `wireguard-group-replace.ci` and `tx-iface-wireguard-modify.ci` reload verification | Updated `buildDiffSections` to use `matchingDeclaredRoots`, removed dead `groupRootFor`, and added `TestBuildDiffSectionsParentAndNestedBothDeclared` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| 1. Remove `firewall table <t> set <name>` YANG list and parser | Done | `internal/component/firewall/yang/ze-firewall-conf.yang`, `internal/component/firewall/config.go` | Removed whole; no alias or conversion shim |
| 2. Convert every repository user of table-local sets (census) | Done | 12 `.ci` files, `netfilter_fixture_firewall.go`, web golden, `published-configuration.md`, `published-yang-config-tree.json`, docs | All 12 converted `.ci` files and `TestRepositoryConfigsValidate` PASS |
| 3. Build kernel sets in each referencing table with firewall-chosen flags | Done | `internal/component/firewall/policy_group.go` (`TableSetCollector`, `GroupSetName`, `EmptyAddressSet`), `internal/plugins/firewall/nft/lower_linux.go` | `pg4_`, `pg6_`, `pgp_`, `pgi_`, `pgh_`, `pg4__empty`, `pg6__empty` |
| 4. Define `port-group`, `interface-group`, `mark-group`, `mac-group` under `policy` | Done | `internal/component/policy/yang/ze-policy-conf.yang`, `internal/core/policygroup/typed.go`, `internal/component/policy/typed_group.go` | Reference sources, scoped validators, per-kind completion |
| M1, M2: Firewall address matches (`source-address`, `destination-address`) | Done | `internal/component/firewall/config.go`, `policy_group.go`, `address_list.go` | Mixed lists, dual-family `<term>_v6` twin, 128 written / 65,536 expanded caps, `none` / `EmptyComplements` |
| M5, M6: Firewall port matches (`source-port`, `destination-port`) | Done | `internal/component/firewall/config.go`, `policy_group.go`, `internal/plugins/firewall/nft/lower_linux.go`, `readback_linux.go` | Scalar vs interval `inet-service` sets including 65535 |
| M7, M8: Firewall interface matches (`input-interface`, `output-interface`) | Done | `internal/component/firewall/config.go`, `policy_group.go`, `internal/plugins/firewall/nft/lower_linux.go` | Exact `ifname` sets (`KeyByteOrder: NativeEndian`) |
| M3, M4: Policy-route address leaf-lists and port groups | Done | `internal/plugins/policyroute/yang/ze-policyroute-conf.yang`, `config.go`, `model.go`, `sets.go`, `translate.go`, `rules_diff.go`, `register.go` | Dropped `firewall` read root; reads `policy`; dual-family `ze_pr` + `ip rule`s |
| M20: WireGuard peer `allowed-ips` groups, host-bits, two-peer conflict, boot-hold | Done | `internal/component/iface/yang/ze-iface-conf.yang`, `config.go`, `register.go`, `internal/component/plugin/server/reload.go` | Static resolution, duplicate-prefix refusal, `none` / `EmptyComplements` clearing, narrow `interface/wireguard` boot-hold |
| Container `port-blocked` doctor check resolves destination and output-interface groups | Done | `internal/plugins/container/network/policy.go`, `verify.go`, `register.go` | Resolves groups; excludes `none` / `EmptyComplements` even beside matching bridge |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestParseTermGroupSetsPerFamily`, `test/firewall/address-group-sets.ci`, `test/firewall/firewall-set-interval-cidr.ci` | Both families lowered with `flags interval` and `<term>_v6` twin; traffic verified in QEMU |
| AC-2 | Done | `TestGroupSetSharedAcrossTerms`, `TestMixedLeafAnonymousSet` | Shared named sets for lone `@group`, anonymous interval sets for mixed lists, 300-member expansion |
| AC-3 | Done | `TestStandbyGroupBesideLiteral`, `test/reload/firewall-address-group-edit.ci` | Standby empty group beside literal; group-only reload updates kernel set and drops traffic |
| AC-4 | Done | `test/parse/firewall-address-group-empty-alone.ci` | Refuses sole empty group on both drop and accept terms with fix |
| AC-5 | Done | `TestNoneLowersToEmptySet`, `test/parse/firewall-address-group-none.ci`, `test/firewall/address-group-sets.ci` | `none` / `@quarantine` lower to `pg4__empty`/`pg6__empty`; zero drop counters then drops after reload |
| AC-6 | Done | `TestNoneGroupInMixedList` | `@quarantine` beside `10.0.0.0/8` contributes zero members |
| AC-7 | Done | `TestGroupFamilyInIPTable`, `TestGroupFamiliesDoNotMeet`, `TestWrongFamilyBesideUsableMember`, `TestInetSingleFamilyMatchWithGroup`, `TestGroupMixedWithProvidedTwin` | Family narrowing for `ip`/`ip6`, `icmp-type`, `icmpv6-type`, `hop-limit`, `snat`/`dnat`, peer predicates, and inverted `0.0.0.0/0` |
| AC-8 | Done | `TestPortGroupSet`, `TestInterfaceGroupSet`, `TestGroupPortRangeTraceAndReadback`, `TestNftIntegration_IfnameSetElements`, `test/firewall/address-group-sets.ci`, `test/firewall/firewall-match-in-set-port.ci`, `test/firewall/firewall-vyos-feedback.ci` | `pgp_*` port-range interval set and `pgi_*` `ifname` set verified in kernel |
| AC-9 | Done | `TestRemovedSetListRefused`, `test/parse/firewall-set-list-removed.ci`, `test/firewall/firewall-set-flags-validate.ci` | `firewall table <t> set <name>` refused as unknown node; guide documents conversion |
| AC-10 | Done | `TestPolicyRouteGroupSets`, `test/firewall/policy-route-address-group.ci`, `test/parse/policy-route-set-reference.ci`, `test/policy/policy-set-reference.ci` | Dual-family `ze_pr` sets and `ip rule`s; `firewall` read root removed |
| AC-11 | Done | `TestAcceptOfGroup`, `TestAcceptsRejectsUnmatchableDestinationBesideBridge`, `test/container/port-blocked-address-group.ci` | Group resolution and `none`/`EmptyComplements` exclusion verified |
| AC-12 | Done | `TestWireguardAllowedIPsGroup`, `test/parse/wireguard-allowed-ips-group.ci`, `test/reload/wireguard-group-replace.ci` | Kernel device readback verifies resolved IPv4 and IPv6 prefixes |
| AC-13 | Done | `TestWireguardPrefixOnTwoPeersRefused`, `TestWireguardAllowedIPsHostBits`, `test/parse/wireguard-allowed-ips-duplicate.ci` | Duplicate prefix across peers and host-bits both refused with canonical fixes |
| AC-14 | Done | `TestOverlapNamesGroup`, `TestOverlapDeduplicatedAcrossTables`, `test/firewall/firewall-vyos-feedback.ci` | Deduplicated warning per `(group, wider, narrower)` with `delete policy address-group` fix |
| AC-15 | Done | `test/firewall/firewall-set-flags-validate.ci` | `ze -` exits 1 naming leaf, unknown group, and fix without applying firewall tables |
| AC-16 | Done | `TestParseAddressListRefusals`, `TestParseAddressListRefusesNoMember`, `TestParseAddressListEntryCap`, `test/parse/firewall-address-list-rejected.ci` | Literal assertions preserved; altered case 3 approved by `ze-test-judge` |
| AC-17 | Done | All 12 converted census `.ci` files, `netfilter_fixture_firewall.go`, web golden, site fixtures | All 12 census `.ci` files PASS; test changes approved by `ze-test-judge` |
| AC-18 | Done | `TestLowerSetTimeoutFlagAndElementTimeouts`, `TestLowerSetCarriesConstantAndDynamic`, `TestSetValidateFlagsAndElements`, `test/firewall/firewall-set-element-timeout.ci`, `test/firewall/firewall-set-flags-validate.ci` | Model/backend timeout and flag behavior preserved; changed `.ci` files approved by `ze-test-judge` |
| AC-19 | Done | `TestTypedPolicyGroups`, `TestTypedGroupCompletion`, `TestGroupDefinitionScope`, `TestPortAndInterfaceGroupGrammarVsMatchLeaf`, `test/parse/typed-policy-groups.ci` | All four kinds, same-name separation, malformed tokens, wrong-kind refusals, no kernel state for unused definitions |
| AC-20 | Done | `TestWireguardBootHoldPreservesVPPInterfacePruning`, `test/reload/group-definition-start.ci`, `test/reload/firewall-address-group-edit.ci`, `test/reload/wireguard-group-replace.ci` | Forked reload delivery, startup refusals for firewall and WireGuard, VPP `dhcp`/`gre/ttl` pruning preserved, policy-route service-block scoping |
| AC-21 | Done | `TestAcceptsRejectsUnmatchableDestinationBesideBridge`, `TestWireguardAllowedIPsEmptyComplement`, `test/firewall/policy-route-mixed-group.ci`, `test/container/port-blocked-address-group.ci`, `test/reload/wireguard-group-replace.ci` | Mixed policy-route group+literal, container output-interface group, WireGuard peer clearing on `none` and `EmptyComplements` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestParseTermGroupSetsPerFamily`, `TestGroupSetSharedAcrossTerms`, `TestMixedLeafAnonymousSet`, `TestStandbyGroupBesideLiteral`, `TestNoneLowersToEmptySet`, `TestNoneGroupInMixedList`, `TestGroupFamilyInIPTable`, `TestGroupFamiliesDoNotMeet`, `TestWrongFamilyBesideUsableMember`, `TestInetSingleFamilyMatchWithGroup`, `TestPortGroupSet`, `TestInterfaceGroupSet`, `TestRemovedSetListRefused`, `TestGroupSetNameLength`, `TestGroupMixedWithProvidedTwin` | Done (PASS) | `internal/component/firewall/policy_group_test.go` | All 15 unit tests PASS |
| `TestFirewallReadsGroupLists` | Done (PASS) | `internal/component/firewall/policy_read_test.go` | PASS |
| `TestOverlapNamesGroup`, `TestOverlapDeduplicatedAcrossTables` | Done (PASS) | `internal/component/firewall/doctor_overlap_test.go` | PASS |
| `TestCoalescePortRanges`, `TestResolveTypedGroups` | Done (PASS) | `internal/core/policygroup/typed_test.go` | PASS |
| `TestTypedPolicyGroups`, `TestTypedGroupCompletion`, `TestGroupDefinitionScope`, `TestPortAndInterfaceGroupGrammarVsMatchLeaf` | Done (PASS) | `internal/component/policy/typed_group_test.go` | PASS |
| `TestWireguardBootHoldPreservesVPPInterfacePruning` | Done (PASS) | `internal/component/policy/wireguard_holds_boot_test.go` | PASS |
| `TestPolicyRouteGroupSets`, `TestPolicyOnlyDeliveryHasNoPolicies`, `TestTranslateRefusesUnresolvedGroupReference`, `TestPolicyTwinRuleNameCollisionRefused`, `TestReplaceRulesDiffsIPv4AndIPv6` | Done (PASS) | `internal/plugins/policyroute/groups_test.go` | PASS |
| `TestAcceptOfGroup`, `TestAcceptsRejectsUnmatchableDestinationBesideBridge` | Done (PASS) | `internal/plugins/container/network/policy_test.go` | PASS |
| `TestWireguardAllowedIPsGroup`, `TestWireguardAllowedIPsEmptyComplement`, `TestWireguardPrefixOnTwoPeersRefused`, `TestWireguardAllowedIPsHostBits` | Done (PASS) | `internal/component/iface/wireguard_test.go` | PASS |
| `TestGroupPortRangeTraceAndReadback`, `TestNftIntegration_IfnameSetElements` | Done (PASS) | `internal/plugins/firewall/nft/readback_linux_test.go`, `integration_linux_test.go` | PASS (userns kernel) |
| `TestVerifyRejectsPolicyGroupSets` | Done (PASS) | `internal/plugins/firewall/vpp/verify_local_test.go` | PASS |
| `TestBuildDiffSectionsParentAndNestedBothDeclared` | Done (PASS) | `internal/component/plugin/server/reload_test.go` | PASS |
| 14 new functional `.ci` tests + 12 converted census `.ci` tests | Done (PASS) | `test/parse/`, `test/firewall/`, `test/reload/`, `test/container/`, `test/policy/` | All 26 `.ci` files PASS (parse + QEMU kernel) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/core/policygroup/` (`typed.go`, `typed_test.go`, `source.go`) | Done | Core typed group parsing and lookup |
| `internal/component/policy/` (`typed_group.go`, `typed_group_test.go`, `wireguard_holds_boot_test.go`, `register_reference.go`, `address_pairing_test.go`, `yang/ze-policy-conf.yang`) | Done | Typed groups, sources, validators, boot-hold test |
| `internal/component/firewall/` (`policy_group.go`, `policy_group_test.go`, `policy_read_test.go`, `config.go`, `address_list.go`, `doctor_overlap.go`, `doctor_overlap_test.go`, `engine.go`, `explain.go`, `model.go`, `register.go`, `register_contribution.go`, `register_doctor_codes.go`, `accessor.go`, `yang/ze-firewall-conf.yang`, updated tests) | Done | Removed `list set`, added per-table group lowering and overlap diagnostics |
| `internal/plugins/firewall/nft/` (`lower_linux.go`, `readback_linux.go`, `readback_linux_test.go`, `integration_linux_test.go`, `local_dnat_integration_linux_test.go`, `rfc4787_conntrack_helpers_integration_linux_test.go`) | Done | Port-range interval lowering/readback, `ifname`/`mark` byte order fix |
| `internal/plugins/firewall/vpp/` (`verify_local_test.go`) | Done | Proves VPP verifier rejects policy-group sets |
| `internal/plugins/policyroute/` (`yang/ze-policyroute-conf.yang`, `config.go`, `model.go`, `sets.go`, `sets_test.go`, `groups_test.go`, `translate.go`, `rules_diff.go`, `rules_linux.go`, `rules_other.go`, `register.go`, `register_test.go`) | Done | Migrated from `firewall` sets to `policy` groups |
| `internal/plugins/container/network/` (`policy.go`, `policy_test.go`, `register.go`, `verify.go`) | Done | Group resolution and `none`/`EmptyComplements` exclusion |
| `internal/component/iface/` (`yang/ze-iface-conf.yang`, `config.go`, `register.go`, `wireguard_test.go`) | Done | WireGuard `allowed-ips` resolution and narrow `interface/wireguard` boot-hold |
| `internal/component/plugin/server/` (`reload.go`, `reload_test.go`) | Done | `matchingDeclaredRoots` reload routing fix |
| `internal/component/web/`, `internal/le/site/testdata/`, `internal/test/fixture/netfilter_fixture_firewall.go`, `internal/le/doc/check/retired_selector.go` | Done | Golden/fixture conversions and retired-selector cleanup |
| 14 new `.ci` files + 12 converted census `.ci` files + 14 docs + news fragment | Done | All tests promoted and passing; docs and fragment updated |

### Audit Summary
- **Total items:** 21 ACs (AC-1..AC-21), 10 Task requirements, 7 Assumptions (A-1..A-7), 26 functional `.ci` tests (14 new + 12 converted), 14 documentation files + 1 news fragment
- **Done:** All items implemented and verified
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (recorded in Deviations from Plan: narrow `interface/wireguard` boot-hold root; `docs/guide/ospf.md` had zero firewall-set references)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Remove `firewall table <t> set <name>` and convert all repository carriers | Functional test + repo-wide config validation | `test/parse/firewall-set-list-removed.ci` PASS; `test/firewall/firewall-set-flags-validate.ci` PASS; all 12 converted census `.ci` files PASS; `TestRepositoryConfigsValidate` PASS (433.9s under `-race`) |
| Define typed `port-group`, `interface-group`, `mark-group`, `mac-group` under `policy` with per-kind completion and scoped validation | Unit + functional test | `TestTypedPolicyGroups`, `TestTypedGroupCompletion`, `TestGroupDefinitionScope`, `TestPortAndInterfaceGroupGrammarVsMatchLeaf` PASS; `test/parse/typed-policy-groups.ci` PASS; `test/reload/group-definition-start.ci` PASS |
| Firewall terms lower `@address-group`, `@port-group`, `@interface-group`, mixed lists, empty standby groups, and `none` to kernel sets with firewall-chosen flags | QEMU kernel functional test + userns integration test | `test/firewall/address-group-sets.ci` PASS (dual-family `pg4_*`/`pg6_*`, `pgp_*` port-range, `pgi_*` ifname, `pg4__empty`/`pg6__empty` zero-drop then reload drop); `test/reload/firewall-address-group-edit.ci` PASS; `TestNftIntegration_IfnameSetElements` PASS |
| Policy routes resolve `@address-group` leaf-lists and `@port-group` directly from `policy` without reading `firewall` | Unit + QEMU kernel functional test | `TestPolicyRouteGroupSets` PASS; `test/firewall/policy-route-address-group.ci` PASS; `test/firewall/policy-route-mixed-group.ci` PASS; `test/parse/policy-route-set-reference.ci` PASS; `test/policy/policy-set-reference.ci` PASS |
| Container `port-blocked` doctor check judges destination address groups and output interface groups and excludes `none`/`EmptyComplements` | Unit + functional test | `TestAcceptOfGroup`, `TestAcceptsRejectsUnmatchableDestinationBesideBridge` PASS; `test/container/port-blocked-address-group.ci` PASS |
| WireGuard `allowed-ips` resolves `@address-group`, rejects host bits and duplicate prefixes across peers, clears on `none`/`EmptyComplements`, and holds boot narrowly on `interface/wireguard` | Unit + userns kernel + QEMU kernel functional test | `TestWireguardAllowedIPsGroup`, `TestWireguardAllowedIPsEmptyComplement`, `TestWireguardPrefixOnTwoPeersRefused`, `TestWireguardAllowedIPsHostBits`, `TestWireguardBootHoldPreservesVPPInterfacePruning`, `TestBuildDiffSectionsParentAndNestedBothDeclared` PASS; `iface` userns kernel PASS (157.8s); `test/parse/wireguard-allowed-ips-group.ci`, `test/parse/wireguard-allowed-ips-duplicate.ci`, `test/reload/wireguard-group-replace.ci`, `test/reload/tx-iface-wireguard-modify.ci` ALL PASS |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| `mark-group` and `mac-group` firewall term readers | Explicitly out of scope in Task (no firewall match reads mark/MAC sets yet; definitions and validation landed here) | `plan/post-release/features/spec-firewall-remote-group.md` (no mark/MAC reader scheduled yet) |
| Live sourced address groups (`dns`, `url`) in firewall terms | Explicitly out of scope in Task; every leaf here is commit-only | `plan/post-release/features/spec-firewall-remote-group.md` |
| Packet-triggered dynamic address groups | Explicitly out of scope in Task | `plan/post-release/features/spec-firewall-dynamic-address-group.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | Recorded via `./le spec review record` after Round 2 CLEAN |
| `./le spec review check` | CLEAN (Round 2 verified 0 BLOCKER, 0 ISSUE) |
| Rounds | 2 (Round 1 `ze-read` `2bde0278-4e91-40a0-b8aa-9c1a9ace2f1b`: `NEEDS-FIX`; Round 2 `ze-read` `1e1df1c7-e922-40f2-bb28-86b1c5be0eb6`: **`CLEAN`**) |
| Reviewer lenses used | Independent `ze-read` full adversarial `/ze-review` + `/ze-review-spec` (logic, wiring, design-documents, style, security, edge cases, docs, commit manifest) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| B-1 | BLOCKER | Leaked unrelated `pluginimports_roots_test.go` in commit manifest | Commit A file list | Removed `pluginimports_roots_test.go` from commit manifest |
| I-1 | ISSUE | 6 supporting directories touched outside `## Subsystems changed` were not summarized in Implementation Summary | `plan/post-release/features/spec-address-group-consumers-1-forwarding.md` | Documented all 6 supporting directories with 1-line rationales in Implementation Summary without modifying `## Subsystems changed` |
| I-2 | ISSUE | Stale `buildDiffSections`/`ConfigRoot` comments, dead `groupRootFor`, and `TestGroupRootForSegmentBoundary` still targeting removed helper | `internal/component/plugin/server/reload.go`, `reload_test.go` | Updated comments, removed dead `groupRootFor`, and migrated `TestGroupRootForSegmentBoundary` to `matchingDeclaredRoots` |
| I-3 | ISSUE | Closure prose inaccuracies (`HoldsBootRoots`, `command-namespacing.md`, Mistake Log attributing starvation to `BootHoldRoots`) | `plan/post-release/features/spec-address-group-consumers-1-forwarding.md` | Corrected to `BootHoldRoots`, `docs/DESIGN.md`, and `firewall-wireguard` `ConfigRoots: ["interface/wireguard"]` |
| I-4 | ISSUE | `formatIntervalOverlapDiagnostic` still emitted removed `firewall table ... set ...` CLI command | `internal/component/firewall/doctor_overlap.go` | Removed deleted `firewall table ... set ...` CLI command from `formatIntervalOverlapDiagnostic` |

### Run 2
- Reviewer: fresh independent `ze-read` (`1e1df1c7-e922-40f2-bb28-86b1c5be0eb6`)
- Verdict: **`CLEAN`** (0 BLOCKER, 0 ISSUE; B-1 and I-1 through I-4 verified resolved)

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| New Go files (`typed.go`, `typed_test.go`, `typed_group.go`, `typed_group_test.go`, `wireguard_holds_boot_test.go`, `policy_group.go`, `policy_group_test.go`, `policy_read_test.go`, `groups_test.go`) | Yes | Verified via `git status --porcelain`: all 9 new Go files present under `internal/core/policygroup/`, `internal/component/policy/`, `internal/component/firewall/`, `internal/plugins/policyroute/` |
| 14 new promoted `.ci` tests | Yes | `ls -la` confirmed: `test/container/port-blocked-address-group.ci`, `test/firewall/address-group-sets.ci`, `test/firewall/policy-route-address-group.ci`, `test/firewall/policy-route-mixed-group.ci`, `test/parse/firewall-address-group-empty-alone.ci`, `test/parse/firewall-address-group-none.ci`, `test/parse/firewall-address-group-term.ci`, `test/parse/firewall-set-list-removed.ci`, `test/parse/typed-policy-groups.ci`, `test/parse/wireguard-allowed-ips-duplicate.ci`, `test/parse/wireguard-allowed-ips-group.ci`, `test/reload/firewall-address-group-edit.ci`, `test/reload/group-definition-start.ci`, `test/reload/wireguard-group-replace.ci` |
| 12 converted census `.ci` tests | Yes | `ls -la` confirmed all 12 under `test/firewall/`, `test/parse/`, `test/policy/` |
| News fragment | Yes | `website/changes/fragments/address-group-consumers-1-forwarding.md` created and matches `newsFragmentPath(specpath.Stem(...))` |
| 5 hunk patches for shared files | Yes | `tmp/session/2026-12-14-054545/scratch/spec3-hunks/` (`docs-configuration.patch`, `docs-core-design.patch`, `docs-doctor.patch`, `docs-runner-arch.patch`, `web-handler-golden-input.patch`) all apply cleanly to HEAD and reverse-apply cleanly against working tree |
| Independent `ze-test-judge` approval files | Yes | `tmp/commit-rfc-approved-2ef88d05.md` (1 entry) and `tmp/commit-weakening-approved-2ef88d05.md` (25 entries) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-2 | Per-family sets, shared lone `@group`, mixed anonymous sets, 300-member expansion | `TestParseTermGroupSetsPerFamily`, `TestGroupSetSharedAcrossTerms`, `TestMixedLeafAnonymousSet`, `test/firewall/address-group-sets.ci` PASS |
| AC-3..AC-6 | Empty standby beside literal, sole empty refusal, `none` empty interval sets, `@quarantine` beside literal | `TestStandbyGroupBesideLiteral`, `TestNoneLowersToEmptySet`, `TestNoneGroupInMixedList`, `test/parse/firewall-address-group-empty-alone.ci`, `test/parse/firewall-address-group-none.ci`, `test/reload/firewall-address-group-edit.ci`, `test/firewall/address-group-sets.ci` PASS |
| AC-7 | Table and term family narrowing, incompatible group refusal, disjoint family refusal, inverted `0.0.0.0/0` | `TestGroupFamilyInIPTable`, `TestGroupFamiliesDoNotMeet`, `TestWrongFamilyBesideUsableMember`, `TestInetSingleFamilyMatchWithGroup`, `TestGroupMixedWithProvidedTwin` PASS |
| AC-8 | Port-group interval sets (including 65535) and `ifname` sets | `TestPortGroupSet`, `TestInterfaceGroupSet`, `TestGroupPortRangeTraceAndReadback`, `TestNftIntegration_IfnameSetElements`, `test/firewall/address-group-sets.ci`, `test/firewall/firewall-match-in-set-port.ci`, `test/firewall/firewall-vyos-feedback.ci` PASS |
| AC-9 | Removed `firewall table * set *` refused | `TestRemovedSetListRefused`, `test/parse/firewall-set-list-removed.ci`, `test/firewall/firewall-set-flags-validate.ci` PASS |
| AC-10 | Policy routes resolve `@address-group` and `@port-group` directly from `policy` | `TestPolicyRouteGroupSets`, `test/firewall/policy-route-address-group.ci`, `test/parse/policy-route-set-reference.ci`, `test/policy/policy-set-reference.ci` PASS |
| AC-11 | Container `port-blocked` resolves destination/interface groups and excludes `none`/`EmptyComplements` | `TestAcceptOfGroup`, `TestAcceptsRejectsUnmatchableDestinationBesideBridge`, `test/container/port-blocked-address-group.ci` PASS |
| AC-12..AC-13 | WireGuard `allowed-ips` group resolution, kernel readback, two-peer conflict and host-bits refusal | `TestWireguardAllowedIPsGroup`, `TestWireguardPrefixOnTwoPeersRefused`, `TestWireguardAllowedIPsHostBits`, `test/parse/wireguard-allowed-ips-group.ci`, `test/parse/wireguard-allowed-ips-duplicate.ci`, `test/reload/wireguard-group-replace.ci` PASS |
| AC-14 | Deduplicated `firewall-set-overlap` warning naming `policy address-group` | `TestOverlapNamesGroup`, `TestOverlapDeduplicatedAcrossTables`, `test/firewall/firewall-vyos-feedback.ci` PASS |
| AC-15..AC-18 | Boot-stop refusal, literal-list assertions preserved, 12 census `.ci` converted, kernel timeout/flag model preserved | `test/firewall/firewall-set-flags-validate.ci`, `test/firewall/firewall-set-element-timeout.ci`, `test/parse/firewall-address-list-rejected.ci`, all 12 census `.ci` PASS; `ze-test-judge` approvals recorded |
| AC-19..AC-21 | Four typed groups, completion, forked reload, narrow `interface/wireguard` boot-hold preserving VPP pruning, policy-route mixed list, WireGuard clearing on `none`/`EmptyComplements` | `TestTypedPolicyGroups`, `TestTypedGroupCompletion`, `TestGroupDefinitionScope`, `TestWireguardBootHoldPreservesVPPInterfacePruning`, `TestWireguardAllowedIPsEmptyComplement`, `TestBuildDiffSectionsParentAndNestedBothDeclared`, `test/parse/typed-policy-groups.ci`, `test/reload/group-definition-start.ci`, `test/firewall/policy-route-mixed-group.ci`, `test/reload/wireguard-group-replace.ci` PASS |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze config validate` with `source-address @noc` | `test/parse/firewall-address-group-term.ci` | Exists and PASS |
| Daemon applying per-table IPv4/IPv6/port/interface/empty sets | `test/firewall/address-group-sets.ci` | Exists and PASS (QEMU kernel) |
| Config holding removed `firewall table t set x` | `test/parse/firewall-set-list-removed.ci` | Exists and PASS |
| Standby `@standby` beside literal then group-only commit | `test/reload/firewall-address-group-edit.ci` | Exists and PASS (QEMU kernel) |
| Port and interface group lowering | `test/firewall/firewall-match-in-set-port.ci`, `test/firewall/firewall-vyos-feedback.ci` | Exist and PASS (QEMU kernel) |
| Policy route `source-address @noc` and mixed group+literal | `test/firewall/policy-route-address-group.ci`, `test/firewall/policy-route-mixed-group.ci` | Exist and PASS (QEMU kernel) |
| WireGuard peer `allowed-ips [ @branch 10.9.0.0/24 ]` and group reload/clear | `test/parse/wireguard-allowed-ips-group.ci`, `test/reload/wireguard-group-replace.ci` | Exist and PASS (parse + QEMU kernel) |
| Container `port-blocked` with `@containers` and `none`/`EmptyComplements` | `test/container/port-blocked-address-group.ci` | Exists and PASS |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestFirewallReadsGroupLists` (`internal/component/firewall/policy_read_test.go`) and `TestPolicyOnlyDeliveryHasNoPolicies` (`internal/plugins/policyroute/groups_test.go`) PASS |
| A-2 | confirmed | `test/reload/firewall-address-group-edit.ci` and `test/reload/wireguard-group-replace.ci` PASS (QEMU kernel) |
| A-3 | confirmed | `TestVerifyRejectsPolicyGroupSets` (`internal/plugins/firewall/vpp/verify_local_test.go`) PASS |
| A-4 | confirmed (after bug fix) | Fixed `KeyByteOrder: NativeEndian` on `SetTypeIfname`/`SetTypeMark` in `lowerSet`; `TestNftIntegration_IfnameSetElements` and `test/firewall/address-group-sets.ci` PASS |
| A-5 | confirmed | `TestGroupSetNameLength` (`internal/component/firewall/policy_group_test.go`) PASS |
| A-6 | confirmed | `./le arch tier check` and forked `test/firewall/policy-route-address-group.ci` PASS |
| A-7 | confirmed | `TestRepositoryConfigsValidate` (433.9s `-race`) and `TestWireguardAllowedIPsHostBits` PASS |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Feature declaration (`features/policy-address-group.md`) | Updated Scope gaps, Components, Docs, and Description with `policy_group.go` / `typed.go` / `typed_group.go` anchors | Yes |
| User guides (`docs/guide/firewall.md`, `policy-routing.md`, `migrating-from-vyos.md`, `configuration.md`, `docs/features/interfaces.md`) | Converted all `firewall table set` examples; documented typed groups, conversion guide, WireGuard `allowed-ips`; verified `docs/guide/ospf.md` has 0 hits for `firewall\|address-group\|flags-` | Yes |
| Departed architecture pages (`docs/architecture/core-design.md` 14b, `docs/architecture/policyroute/policy-routing.md`) | Both departed sections rewritten in diff (`docs-core-design.patch` and `policy-routing.md`) with current source anchors | Yes |
| Architecture & test infra (`table-ownership-and-shutdown-flush.md`, `yang-config-design.md`, `docs/DESIGN.md`, `container/network.md`, `doctor-and-health-checks.md`, `runner-architecture.md`) | All updated with source anchors (clean files + `spec3-hunks/` patches); verified `command-namespacing.md` has 0 firewall set examples | Yes |
| Unchanged categories (CLI commands, API/RPC, wire format, SDK, RFC, route metadata, Prometheus counters) | No CLI commands, RPCs, wire formats, SDK changes, RFC changes, route metadata keys, or Prometheus counters added/changed | Yes |
| Closed-spec citation cleanup | `git grep -n 'spec-address-group-consumers-1-forwarding'` shows 0 `.md` path references outside this spec; `retired_selector.go` exemptions removed | Yes |
