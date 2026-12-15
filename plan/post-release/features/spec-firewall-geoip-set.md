# Spec: firewall-geoip-set

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | New registration-country matches are a post-release firewall feature. |
| RFC gaps | - |
| Depends | `plan/post-release/features/spec-firewall-remote-group.md` |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-15 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Define a registration-country list once. For example, write
`policy { address-group home { country [ NL BE ]; } address-group abroad { country [ US ]; } }`.
A term with `when { source-address @home; destination-address @abroad; }`
requires both matches. The codes describe registration, not a device's location.

Register `country` in the foundation's member-source registry in
`internal/core/policygroup`. The address-group plugin owns the source and
shares the remote-group scheduler, store, reader and status command.
One source per group applies to country data too. Use a separate group for
literal exceptions. Only leaves able to follow changing data can name it.

## Owner Decision

| Decision | What Thomas decided | What it fixes in this spec |
|----------|---------------------|----------------------------|
| D1: data source | The internet registries' free statistics: the delegated-extended statistics files the five RIRs (AFRINIC, APNIC, ARIN, LACNIC, RIPE NCC) publish. They are free, plain text, authoritative for the country an allocation is registered to, and need no new module | The plugin fetches, parses and refreshes the RIR files ("Design: RIR statistics source" below) |

Rejected: a MaxMind or DB-IP MMDB database (a new reader module and a database
licence, for data the RIR files already give).

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` - the firewall table registry is process-local; a forked producer needs an RPC
- [ ] `docs/architecture/firewall/firewall-domain-group.md` - how the old DNS owner supplied kernel sets
  → Decision: the shared address-group owner replaces that process-local path
- [ ] `docs/architecture/firewall/firewall-irr.md` - the other set-populating plugin
- [ ] `plan/post-release/features/spec-firewall-remote-group.md` - URL-sourced sets, the fetch and publication machinery used here

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/firewall/model.go` `MatchInSet`, `Set` - `ProvidedType` marks a set another owner supplies; `Set` carries `SetFlagInterval` and `RawIntervals` for half-open interval boundary markers.
- [ ] `internal/component/firewall/config.go` `parseWhenBlock`, `irrSetMatch`, `providedV6Twin`, `expandProvidedTermV6` - IRR and stored address-group sets are lowered by family; `spec-firewall-remote-group.md` (prerequisite in `Depends`) removes `firewall domain-group` and replaces it with the shared `address-group` owner and firewall stored-group consumer.
- [ ] `internal/component/firewall/validate.go` `validateMatch` - validates set references and address families.
- [ ] `internal/component/firewall/producer_verify.go` `RestoreConfigRoots`, `RestoreConfigTables` - names the config roots collected during restore; currently returns only `ConfigRoot` and `configRootConntrack`.
- [ ] `internal/component/resolve/irr/rir.go` `publishedDelegation`, `RegistryTokens`, `delegationSourceURLs`, `FetchDelegationTable` and `internal/component/config/system/yang/ze-system-conf.yang` `system/rir/delegation-source` - Ze already configures and fetches the five RIR `delegated-<rir>-extended-latest` files under `system { rir { delegation-source <registry> { url ...; } } }` (defaulting to each registry's published HTTPS URL, validated by `ValidateFetchURL` / `DelegationSourceValidator`, with `redact.URL` for credentials in logs).
- [ ] `internal/plugins/firewall/vpp/verify.go` `Verify`, `verifyTable` - rejects any table containing named `Sets` with an error naming the table and VPP's lack of named-set support.
- [ ] `pkg/plugin/sdk/sdk_state.go` `StateGet`, `StatePut`, `StateRemove`, `StateList` - existing plugin state RPCs (`StateListMax` is 4,096 keys; `StatePut` waits for durable acknowledgement and has no separate completion-barrier RPC).
- [ ] No country, GeoIP or MMDB code exists under `internal/` (grep for `geoip`, `maxmind`).

**Behavior to preserve:** IRR sets, `system rir delegation-source` (`update resolve rir`), static `policy address-group` (`cidr`), and `remote-group`'s `url` and `dns` sources, scheduler, store, reader, and commands.

**Behavior to change:** add the `country` member source to `policy address-group`, reuse and augment `system rir delegation-source` (avoiding any duplicate registry container), export the canonical published RIR URLs from `internal/component/resolve/irr`, and add a pure core-leaf extra-config-read callback registry + source-identity seam in `internal/core/policygroup`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| RIR delegation source config & published URLs | `docs/architecture/resolve.md` "Where the files are read from"; `internal/component/config/system/yang/ze-system-conf.yang` (`system/rir/delegation-source`); `internal/component/resolve/irr/rir.go` (`publishedDelegation`, `RegistryTokens`, `delegationSourceURLs`); `internal/component/config/validators.go` (`ValidateFetchURL`, `DelegationSourceValidator`); `internal/core/redact/redact.go` (`URL`) | Declares Ze's one per-registry `delegation-source` list (`ripencc`, `arin`, `apnic`, `afrinic`, `lacnic`), each defaulting to the registry's official published HTTPS URL or an operator-configured `url` | Extends & reuses: `address-group` reads `system/rir/delegation-source` (reusing `irr.RegistryTokens()` and an exported `irr.PublishedDelegationURLs()` helper, `ValidateFetchURL`, and `redact.URL`) and augments `/sys:system/sys:rir/sys:delegation-source` with optional `file` (mutually exclusive with `url`) and `verify-md5` (default `true`) instead of inventing a duplicate registry container |
| Policy groups and member-source registry | Foundation (`spec-policy-address-group.md`) in `internal/core/policygroup`; `docs/architecture/module-tiers.md` "The three tiers" | Core-leaf package (zero `internal/component/*` imports) resolving `@name`, enforcing one source per group, and exposing member-source registration | Extends: stays a pure core leaf; adds `RegisterExtraConfigRead(root string)`, `OnExtraConfigRead(func(root string))` (replaying existing roots and notifying future ones), `ExtraConfigReads() []string`, and `SourceIdentity(groupNode, extraSections)` so `firewall` stays source-agnostic with zero upward core imports |
| Address-group owner & raw stored datasets | `spec-firewall-remote-group.md` (steps 1 through 14) | Fetches, schedules, persists raw datasets (plus raw family bitmap), emits notices, handles `show`/`update`/`clear` and interval-level firewall inversion | Extends: shares the scheduler, raw dataset codec, interval-level firewall inversion, clear barrier, notice, and doctor paths; reads `system/rir` via `ConfigReads`, adds per-registry chunked input storage and registry status rows |
| State storage | `pkg/plugin/sdk/sdk_state.go` `StateGet`, `StatePut`, `StateRemove`, `StateList`; `internal/component/plugin/server/dispatch_state.go` `opStatePut`; `statestore.RegisterPluginKeys` | Durable key writes and bounded `StateList` (`StateListMax = 4096`) with no server completion-barrier RPC | Extends: grant only `address-group` raw RIR chunk/manifest keys; write content-addressed chunks before manifest swap; list per-registry prefixes and bound uncollected generations to stay far below `StateListMax` |
| Candidate delivery (`ConfigReads`) & restore roots | `docs/architecture/config/transaction-protocol.md` `ConfigReads` and `joinConfigReads`; `internal/component/plugin/registry/registry.go` `AddConfigRead`; `internal/component/firewall/producer_verify.go` `RestoreConfigRoots` | Delivers read-only config roots without ownership; `registry.AddConfigRead` appends a read-only root to an already-registered plugin before `registry.Seal()`; `RestoreConfigRoots` collects roots for restore | Extends: `firewall`'s `init()` (immediately after `registry.Register(reg)`) registers `policygroup.OnExtraConfigRead(func(root string) { registry.AddConfigRead(ConfigRoot, root) })` and `RestoreConfigRoots()` appends `policygroup.ExtraConfigReads()`, working regardless of package `init()` order with zero `country` or `system/rir` names in `firewall` |
| VPP firewall verifier | `internal/plugins/firewall/vpp/verify.go` `verifyTable` | Refuses any firewall table that declares named `Sets` | Reused unchanged: a `country` group lowers to named interval sets like `url`/`dns`, so VPP refuses it automatically with no country-specific code in VPP |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Keep existing plugin failure handling" | agrees | Group validation changes neither plugin selection nor the outcome of startup failures. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Each plugin registers its own implied entry" | agrees | Superseded on 2026-12-14. Group resolution requires no additional plugin registration for failure handling. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | shared policy and firewall contracts | "All firewall tables referencing a dynamic policy group" | agrees | Country data is stored membership; narrowed on 2026-12-14 for dynamic groups while country groups remain usable across multiple tables. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | shared policy and firewall contracts | "Refresh the shared expiry of a learned address" | agrees | This consumer does not insert learned addresses. Looking up a group never refreshes a learned deadline. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/core/policygroup` | "restrict each `dynamic` address group to at most one firewall table" | agrees | Applies to `dynamic` groups only; `country` groups are stored feeds and may be referenced by any number of firewall tables, each receiving its own interval set per family. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/core/policygroup` | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads" | agrees | Refreshing a `country` dataset reconciles chains and sourced sets in place without wiping any dynamic sets in the table. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/firewall` | "Static policy groups hold values without per-entry expiry." | agrees | Registry updates replace a complete country dataset. They leave static entries untouched. |
| `docs/architecture/storage-backends.md` | Design decisions | `pkg/zefs` | "Configuration restore uses the active saved filter records in an existing backup" | agrees | Require the saved input manifests, chunks and group pointers and refuse missing or inconsistent records before publication. |
| `docs/architecture/storage-backends.md` | Design decisions | `pkg/zefs` | "stage the selected configuration with its filter inputs" | agrees | Stage registry inputs alongside group data and configuration and use the remote owner’s live restore barrier. |
| `docs/architecture/storage-backends.md` | Design decisions | `pkg/zefs` | "Keep the BGP graceful-restart marker beside the database" | agrees | Different subject |
| `docs/architecture/fleet-config.md` | Design decisions | `pkg/zefs` | "installs it on the running listener at that reload" | agrees | Different subject |
| `docs/architecture/fleet-config.md` | Design decisions | `pkg/zefs` | "Allow first provisioning and later edits" | agrees | Different subject |
| `docs/architecture/fleet-alarms.md` | Design decisions | `pkg/zefs` | "After the configured offline grace period from declaration" | agrees | Different subject |
| `docs/architecture/firewall/firewall-domain-group.md` | Facts | `internal/plugins/addressgroup` | "All five delegated-extended feeds at the RIPE mirror fit below 64 MiB and matched companion MD5 files. Headers used versions 2 and 2.3. Data rows had seven or eight fields and statuses allocated, assigned, available or reserved." | agrees | Test each observed variant and refuse inconsistent or oversized downloads. |
| `standards/rir/short/rir-statistics-exchange-format.md` | Compliance Checklist | `internal/plugins/addressgroup` | "[RIR-STATISTICS-EXCHANGE-FORMAT-3.3-1] [INFO] This count does not have to represent a CIDR range." | agrees | Convert the exact IPv4 range (AC-9). |
| `standards/rir/short/rir-statistics-exchange-format.md` | Compliance Checklist | `internal/plugins/addressgroup` | "[RIR-STATISTICS-EXCHANGE-FORMAT-3.3-2] [INFO] In the case of an IPv6 address the value will be the CIDR prefix length" | agrees | Reject invalid IPv6 lengths (AC-9). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/core/policygroup` | "we should use/store the hash of the yang we pre-compiled" | agrees | The new `country` and registry YANG augments use normal schema compilation and cache hashing. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/core/policygroup` | "A fresh download generates the built-in YANG cache on its" | agrees | Generated built-in YANG cache files stay out of Git. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/core/policygroup` | "The interactive CLI and config editor follow shell key conventions" | agrees | Different subject. |
| `docs/architecture/module-tiers.md` | The three tiers | `internal/core/policygroup` | "Invert upward dependencies through core-leaf registries:" | agrees | `internal/core/policygroup` stays a pure core leaf (zero `internal/component/*` imports) with `RegisterExtraConfigRead`/`OnExtraConfigRead`; `firewall`'s `init()` subscribes after `registry.Register` and calls `registry.AddConfigRead`. |
| `docs/architecture/resolve.md` | Where the files are read from | `internal/component/resolve/irr` | "A registry with no block is read from the file it publishes, so mirroring the one registry a network blocks takes one block rather than five." | agrees | `address-group` reuses `system rir delegation-source` (`irr.PublishedDelegationURLs()`, `irr.RegistryTokens()`, `ValidateFetchURL`, `redact.URL`) and augments it with optional `file` and `verify-md5` rather than creating a second RIR source block. |
| `standards/rfc/short/rfc4035.md` | Compliance Checklist | `internal/component/resolve/irr` | "[RFC4035-4.9.2-1] [SHOULD NOT] A non-validating security-aware stub resolver SHOULD NOT set the CD bit" | agrees | Exporting `PublishedDelegationURLs()` from `internal/component/resolve/irr` does not touch `resolve/dns` or stub-resolver DNSSEC behavior. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/core/policygroup` | "The client module MUST NOT define X's settings itself" | agrees | `country` (on `policy address-group`) and optional `file`/`verify-md5` (on `system rir delegation-source`) are defined in `address-group`'s own YANG module via `augment`, never in `policy`, `firewall`, or `system`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/core/policygroup` | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | Different subject. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/core/policygroup` | "Standardize all BFD clients on the BGP form" | agrees | Different subject. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/core/policygroup` | "A session editor (SSH, attached console) offers adoption when it" | agrees | Different subject. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/core/policygroup` | "The adoption offer is by identity (account and origin)" | agrees | Different subject. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/core/policygroup` | "the one typing the same changes needs" | agrees | Different subject. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/core/policygroup` | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | Different subject. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/core/policygroup` | "The config editor's session verbs are verb first" | agrees | Different subject; operational commands follow `remote-group`'s verb-first `show`/`update`/`clear policy address-group`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/core/policygroup` | "it is not a firewall, it is when there is a UDP/TCP connection to look at the source IP of the packet and use it against the list" | agrees | Service source lists do not read live sourced groups here and refuse `@country-group` via the reference walk. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/core/policygroup` | "wireguard should allow this rule and merge it with the firewall if the firewall is compiled, if the firewall is not present, then it should not be provided" | agrees | WireGuard leaves do not carry the sourced-group reader extension here and refuse `@country-group` via the reference walk. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy and firewall contracts | "is Ze's one named list of addresses and prefixes" | agrees | Uses the shared address-group type and reference walk for country. |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "refuse `invert yes` on `dynamic` address groups at commit, while keeping `invert yes` on `cidr`, `dns`, `url` and `country`" | agrees | `country` keeps `invert yes`; the owner stores raw prefixes with a raw family bitmap and the firewall lowers inversion at the interval level so large IPv6 countries never blow past the 500k CIDR cap. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy and firewall contracts | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | A list of only empty definitions is still refused. A configured source is a definition even before it yields an address. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy and firewall contracts | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | The keyword remains a standalone literal. Source failure never synthesizes it. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy and firewall contracts | "whose own address list is the literal `[ none ]` is accepted and blocks nobody" | agrees | Literal nobody on a blocking rule is still valid. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy and firewall contracts | "a deny, drop or reject rule that names an address group holding `none` is accepted and blocks nobody" | agrees | A group with explicit nobody is valid on a blocking rule and contributes no addresses. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy and firewall contracts | "Every named definition a config references by `@name` lives under `policy`" | agrees | The definition belongs to policy. The firewall builds a set per referring table and family. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy and firewall contracts | "An address group names each source of its members by the form of its entries" | agrees | The country source is distinct from literal cidr entries and DNS names. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy and firewall contracts | "A list may name a defined empty group alongside other members" | agrees | An empty placeholder alongside an address remains valid. An unknown name still fails. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | The firewall retains its existing backend selection. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "by one verdict that is the same at each" | agrees | Configuration checks agree at validate, commit, reload and start. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | The firewall verifier decides backend support. No YANG backend annotation is added. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Every data-plane selector names the plane it programs" | agrees | No new data plane selector. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No BGP export step changes. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Egress export chains configure next-hop rewriting through one underlying" | agrees | No change to export policy compilation. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "are BGP engine steps compiled into" | agrees | No change to automatic BGP filters. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "use standard last-write-wins folding" | agrees | No next-hop assignment. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Explicit next-hop addresses in" | agrees | No change to next-hop rewriting. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | No change to forwarded routes. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Every automatic filter-chain member Ze inserts" | agrees | No new export step. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Ze always starts. The configuration of one service never makes" | agrees | A refresh failure keeps the last accepted data and reports the source failure. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "is superseded for the start: ze starts, that feature stays off" | agrees | No optional service acquires a kernel-only configuration. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "The essential services, which are the interfaces, the firewall, the FIB" | agrees | Invalid firewall rules fail the start. Waiting for a missing input follows the remote-group cold-start rule. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "ze keeps only the management plane running" | agrees | Superseded on 2026-12-14. Existing service blocks and startup refusals remain in force. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "reaches the peers without the reactor lock" | agrees | No change to peer iteration. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "An incomplete BGP peer definition, an undecodable peer family" | agrees | No peer definition is changed. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "An accepted configuration commit retries every BGP neighbour" | agrees | No BGP retry behavior changes. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "This was chosen over comma text such as the port leaves use" | agrees | Group references remain members of the shared leaf-list. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Table-0 MPLS ingress pushes flow through" | agrees | No MPLS changes. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "may name them with no definition" | agrees | The owner registers its source. No source-specific lookup is added to the config engine. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "A BGP prefix-list entry may name an address group" | agrees | No change to prefix bounds. A prefix-list cannot follow this live source. |
| `docs/architecture/firewall/firewall-domain-group.md` | Design decisions | shared policy and firewall contracts | "Replace `firewall domain-group` with an address group" | agrees | The DNS source belongs to the policy group owner. No table-local DNS definition is introduced. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "The pipe wins: a command path names the subject and stops" | agrees | `show policy address-group` is one subject; one group is `\| limit name <group>`, its members `\| get members` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "Every pipe operation has a generic implementation that works on any answer" | agrees | No pipe operation is replaced |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "reserve storage for its restart marker before it is needed" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | A group's row (scalars beside its member lists) renders by that rule |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "continues to confine" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "are declarative through configuration editing and" | agrees | Different subject; groups are configuration, and `update`/`clear` act on fetched data, not on configuration |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "they change the machine's state directly, in place of the Unix commands" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "Each operational subject owns one rich, logically nested data tree" | agrees | `show policy address-group` answers one tree with registry details under each country group and per group its source, counts, times, last outcome and next attempt by default, its members one level down |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "are standard pipe commands across subjects" | agrees | No path-baked `summary` or `detail` subcommand |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "fits the terminal horizontally" | agrees | Rendered by the shared renderer |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "Identity-keyed maps no longer exist" | agrees | Rows carry a `name` field; no map keyed by group name |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "Carry both fields with distinct meanings on all five commands" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "Uniform route payload shape and pipe lookup" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "declares one default selector" | agrees | `show policy address-group` declares `name` its default selector, declared with its pipe filters, so `show policy address-group drop-list` runs as `\| limit name drop-list` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "names a view that command registers" | agrees | The command registers no view named like a group; a group named like a view is reached with the full pipe |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "is refused by the dispatcher with a problem, a why and a fix" | agrees | `update` and `clear` declare a mandatory `name` leaf; a second word is refused by the dispatcher |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "the type of the key's value, and has its default key" | agrees | The `name` key's type is "a sourced group of the running config"; a value it refuses is refused with the fix naming the configured groups, never answered with no rows (remote-group AC-24) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "is a registered BGP address-family name only" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | `show firewall domain-group` is removed, not retired: pre-release, no alias is kept (remote-group R-9) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "A command may not register a view" | agrees | No view shares a name with a child command |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/firewall` | "Every engine operation names the message it carries or" | agrees | The notice is a declared send of the owner and a declared receive of the firewall; the state RPCs are existing operations |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/firewall` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | The firewall relies on it, and the generation gap still recovers a notice lost across a restart (remote-group AC-22) |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/firewall` | "a plugin that only an optional dependency edge loads" | agrees | The owner is loaded by its own written configuration (`policy address-group` with a source), never by a dependency edge: the firewall does not depend on it, it reads the store |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/firewall` | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "A configured object whose name is the word of a child command" | agrees | The group name is selected through the pipe. No child command overrides a configured name. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "is an IP form and only an IP form" | agrees | No change to the BGP RIB command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "is pre-processing: it narrows the command's own data" | agrees | The standard pipe processes the group selection before the view. |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/resolve/irr` | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | Country-group RIR fetching uses configured/default HTTPS URLs or local `file` imports and never reads `resolv.conf`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "The BGP peers are their own subject, `show bgp peer`, singular as every command is" | agrees | Different subject; `show policy address-group` keeps singular subject naming. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "`show bgp peer` answers the peer rows themselves, a list, not the overview record" | agrees | Different subject; BGP peer row answers are unrelated to `show policy address-group`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "`show bgp \| summary` answers the BGP summary as the summary command of the other NOSes does" | agrees | Different subject; BGP summary and peer view splits are unrelated to `show policy address-group`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "the state cell of each peer of `show bgp \| summary` takes the Junos `State\|#Active/Received/Accepted/Damped` form" | agrees | Different subject; `show bgp \| summary` state-cell formatting is unrelated to `show policy address-group`. |

## Design: RIR statistics source

1. **What is fetched and local/mirror overrides (reusing `system rir delegation-source`).** Reuse Ze's existing per-registry source table `system { rir { delegation-source <registry> { url ...; } } }` (`internal/component/config/system/yang/ze-system-conf.yang`, `docs/architecture/resolve.md`), whose five keys (`ripencc`, `arin`, `apnic`, `afrinic`, `lacnic`) and default published HTTPS URLs live once in `internal/component/resolve/irr/rir.go` (`RegistryTokens`, `publishedDelegation`, exported via `PublishedDelegationURLs()`). Do **not** create a duplicate `system address-group registry` container. From `address-group`'s YANG module, augment `/sys:system/sys:rir/sys:delegation-source` with optional `file <filename>` (mutually exclusive with `url`) and optional `verify-md5` boolean (default `true`). Every URL continues to be validated by `ValidateFetchURL` / `DelegationSourceValidator` (HTTPS, or loopback HTTP for local test fixtures) and logged/reported through `redact.URL`.
   - **Companion `.md5` policy:** Default published feeds always verify the companion `.md5` at `<url>.md5` (4 KiB cap; accepts one digest in either observed syntax, ignoring the filename; used strictly for transfer consistency alongside HTTPS TLS). Operator `url` mirrors and local `file` overrides default to `verify-md5 true` (requiring `<url>.md5` or `<filename>.md5`) and may set `verify-md5 false` when a trusted mirror or air-gapped import omits `.md5` files, while `ValidateFetchURL`, HTTPS certificate/hostname validation, `ProxyFromEnvironment` disabled, redirect refusal, decompressed 64 MiB body cap, and strict RIR header/summary/row validation still apply.
   - **TOCTOU-safe local file import:** `file <filename>` accepts only a single clean relative filename (no `/`, no `..`, no leading `.`, length 1..255) resolved exclusively through an `os.Root` opened on the operator-provisioned read-only import directory (`<config-dir>/rir-import/`). Files (and companion `.md5` when `verify-md5 true`) are opened with no-follow (`O_NOFOLLOW`) and verified to be regular files before bounded reading up to 64 MiB + 1 byte, rejecting symlinks, special files, and path traversal without TOCTOU races.
2. **Format and RIR country-code handling.** Pipe-separated lines: `registry|cc|type|start|value|date|status|...`. Follow RIR Statistics Exchange Format §§3.1–3.4 in `standards/rir/short/rir-statistics-exchange-format.md`. Read one version 2 or 2.3 header, validate advertised summary totals (including `asn`, `ipv4`, `ipv6`) across **all** data rows in any summary order, ignore `#` comments, and accept optional opaque ID extension fields (7 or 8+ fields).
   - **Tolerating `EU`, `AP`, `UK`, and blank `cc`:** Per `standards/rir/short/rir-statistics-exchange-format.md`, RIR delegated files legitimately contain blank `cc` fields (for example on `available` and `reserved` rows) and non-ISO regional or legacy codes (`EU`, `AP`, `UK`). The parser MUST accept those rows without failing the whole file and count them toward the file's summary totals. Only `ipv4` and `ipv6` rows with status `allocated` or `assigned` and a non-empty `cc` contribute address ranges; `available`, `reserved`, `asn`, and blank-`cc` rows are skipped cleanly after summary counting.
   - **Operator country selection:** Operator `country [ ... ]` codes are validated against the embedded list of assigned ISO 3166-1 alpha-2 uppercase codes (e.g., `GB`, `NL`, `US`). `EU`, `AP`, and `UK` are not assigned ISO 3166-1 alpha-2 country codes: RIR rows carrying `EU`, `AP`, or `UK` are tolerated during parsing and skipped (never silently merged into another country such as `GB`), and writing `EU`, `AP`, or `UK` in config is refused with a clear explanation naming the ISO 3166-1 alpha-2 rule (and suggesting `GB` when `UK` is typed).
   - **Address ranges:** For IPv4, `value` is a positive address count that need not be a power of two; check `start + value - 1` for uint32 overflow and convert `[start, start+value-1]` into an exact minimal cover of aligned IPv4 prefixes without rounding outwards. For IPv6, `value` is a prefix length (0..128; validate host bits masked). Any malformed header, summary mismatch, overflow, invalid address/length, or unreadable row fails the whole file, never yielding a shorter list.
3. **Building sets and interval-level inversion.** Only after all five registries have valid accepted inputs are their ranges merged per requested country group. Align strictly with `spec-firewall-remote-group.md`:
   - The `address-group` owner stores **raw (uninverted)** merged prefixes plus the **raw family bitmap** in the shared `policygroup` binary dataset (`meta/address-group/data/{group}/{digest}`), bounded at 500,000 raw prefixes per family. The owner never inverts before writing to the dataset, avoiding both double inversion and IPv6 CIDR complement blowup.
   - The firewall lowers `invert yes` directly at the **half-open interval level** (`SetFlagInterval` + `RawIntervals` boundary markers) over each family present in the raw family bitmap. Complementing N disjoint raw intervals yields at most N+1 intervals in nftables — so inverting a large IPv6 country such as `US` stays compact (~N+1 intervals) instead of CIDR-decomposing into millions of prefixes against the 500,000 cap.
   - Non-interval consumers calling `policygroup.Resolve` invert once on demand. An empty selection (zero records across both families) refuses publication before inversion; a missing family contributes no members and never complements into a universal match (Decisions 3 and 10a).
4. **Refresh.** The owner refreshes on a timer (default once a day, 86400 s, operator-settable under `system address-group`), fetching each RIR independently. A failed fetch retries sooner than the full interval with exponential backoff and jitter, as `remote-group` does. When any registry input changes, every affected `country` group rebuilds its raw dataset, updates its pointer and generation, and emits `address-group/dataset-stored`; the firewall swaps set elements atomically.
5. **Last good copy, chunked persistence, and bounded GC (existing SDK RPCs only).** Each RIR's last good file is kept in persistent runtime state via existing SDK state RPCs (`StateGet`, `StatePut`, `StateRemove`, `StateList` — never `os.WriteFile`, and with **no** new server completion-barrier RPC).
   - Register owner-only keys in `pkg/zefs` with write grants for `address-group` (`statestore.RegisterPluginKeys`): immutable 256 KiB chunks (at most 256 chunks = 64 MiB) at `meta/address-group/rir/{registry}/{digest}/{index}` (`ValueMax` 262,144 bytes) and one manifest per registry at `meta/address-group/rir-current/{registry}` (`ValueMax` 16,384 bytes, holding source location, SHA-256 digest, byte length, chunk count, header serial, and accepted timestamp). The firewall has no grant for raw RIR keys.
   - **Write order and ambiguous-write recovery:** Serialize writers per registry inside the owner's single refresh worker. Write all content-addressed chunks `0..count-1` and confirm every `StatePut` before writing `meta/address-group/rir-current/{registry}`. A definite chunk or manifest rejection leaves the previous manifest active. If the manifest `StatePut` returns a transport error, timeout, or cancellation (ambiguous commit), the worker pins both the previous digest and the candidate digest in memory (excluding both from GC), suspends derived publication for that registry, and reconciles on the next worker cycle or startup using ordinary `StateGet`: read back `meta/address-group/rir-current/{registry}`, verify its referenced chunks `0..count-1` and whole-file SHA-256 + byte length, and either promote the complete new generation or retain the confirmed previous one. If the manifest is corrupt, unreadable, or missing chunks, keep publication and GC suspended for that registry, retain any previously enforced derived group dataset, and raise a doctor diagnostic until a new valid fetch or operator recovery restores it. Unreferenced chunks of an aborted candidate are collected only after the failed `StatePut` has returned (confirming no in-flight write in this process) or on startup of a fresh process.
   - **Bounding `StateList` against `StateListMax` (4,096 keys):** Always enumerate chunks with a **per-registry** prefix `StateList("meta/address-group/rir/{registry}/")` — never a global `meta/address-group/rir/` listing across all five registries. Bound each registry to at most **2 digest generations** on disk (the active manifest's digest plus at most 1 staged/ambiguous digest = at most 512 keys per registry, well below `StateListMax = 4,096`). Before starting a new download for a registry, collect any unreferenced digest for that registry; if GC is blocked by an ambiguous/unreconciled state so 2 generations already exist, refuse to stage a third generation and surface the doctor finding instead of risking a `StateListMax` wedge.
   - **Backup/restore:** Pin active manifests and chunks during staged restore; validate all five selected registry inputs before switching on restore, and keep previous manifests and group pointers on rollback.
6. **Clear semantics for shared RIR inputs.** Running `clear policy address-group <name>` on a `country` group clears that group's derived dataset, pointer, and firewall tables through `remote-group`'s clear barrier while **retaining** the shared raw RIR manifests and chunks used by other `country` groups. Re-running `update policy address-group <name>` rebuilds the group from valid stored RIR inputs (or fetches any missing/stale RIR first). When no configured `country` group remains in the running configuration, startup or reconcile GC collects the now-unreferenced RIR manifests and chunks per registry.
7. **Failure reporting.** One RIR failing keeps that RIR's last good data and the others' fresh data; the warning, `ze doctor`, and `show policy address-group` name the RIR, the URL or file path, the age of its data, and the fix. A file that fails its checksum or its parse is treated as a failed fetch.
8. **Status.** `show policy address-group` reports, per RIR (as nested rows under each country group, never an identity-keyed map), the registry name, source location, last successful fetch, file date, record count, and last error, from every command surface.
9. **Limit, stated in the guide.** An RIR record gives the country the block is registered to, not where its addresses are used. The operator guide states this explicitly so nobody reads a country set as geolocation.

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point

Validate `country [ ... ]` codes against the embedded list of assigned ISO 3166-1 alpha-2 uppercase country codes. Reject duplicates, lowercase spellings, unknown codes, and non-ISO regional/legacy codes (`EU`, `AP`, `UK`), naming the invalid code and the accepted uppercase ISO 3166-1 alpha-2 spelling in the fix. The shared `invert yes` beside `country` selects the complement of the union in each represented family; refuse `invert yes` on empty placeholders or `cidr [ none ]` as the foundation specifies. Never invert missing data.

### Transformation Path

1. **Tier-clean, init-order-safe source-identity seam (`internal/core/policygroup`).** The firewall MUST NOT read `system/rir` directly or hold any country-specific logic, and `internal/core/policygroup` MUST NOT import `internal/component/plugin/registry` (`docs/architecture/module-tiers.md`). Instead, `internal/core/policygroup` provides a pure core-leaf callback registry exposing `RegisterExtraConfigRead(root string)`, `OnExtraConfigRead(fn func(root string))` (replaying all already-registered roots immediately and invoking `fn` for future registrations), `ExtraConfigReads() []string`, and `SourceIdentity(groupNode, extraSections)`. In `internal/plugins/addressgroup`'s `init()`, the `country` source calls `policygroup.RegisterExtraConfigRead("system/rir")` (and `address-group` includes `"system/rir"` in its own `ConfigReads`). In `internal/component/firewall`'s `init()` — immediately after `registry.Register(reg)` — the firewall registers `policygroup.OnExtraConfigRead(func(root string) { registry.AddConfigRead(ConfigRoot, root) })`, and `RestoreConfigRoots()` (`internal/component/firewall/producer_verify.go`) appends `policygroup.ExtraConfigReads()`. The firewall then invokes `policygroup.SourceIdentity` on verify, startup, reload, and restore, passing its delivered extra config sections generically. A mirror-only edit under `system/rir/delegation-source` therefore triggers firewall re-evaluation generically regardless of package `init()` order, with zero upward core imports and zero `country` or `system/rir` names in `firewall`.
2. **Fetch and validate each registry.** The `address-group` owner shares one download per registry across all `country` groups. For each registry in `irr.RegistryTokens()`, resolve its source from `system/rir/delegation-source`: default to `irr.PublishedDelegationURLs()`, or use the configured `url` (validated by `ValidateFetchURL`) or local `file` (under `<config-dir>/rir-import/` opened via `os.Root` + `O_NOFOLLOW`), with `verify-md5` defaulting to `true`. Read with the 64 MiB decompressed cap, `ProxyFromEnvironment` disabled, redirect refusal, and `redact.URL` on logs/errors. Verify the registry identifier, version 2/2.3 header, summary totals across all rows, IPv4 range overflow, IPv6 prefix lengths, and checksum (when `verify-md5 true`) before writing chunks and swapping `meta/address-group/rir-current/{registry}`. Reject partial files. Retain the source location in the manifest so changing a mirror invalidates reuse of the old mirror's data.
3. **Merge, bound, and store raw dataset.** Once all five registries hold valid accepted inputs matching their configured source locations, merge the selected countries' IPv4 and IPv6 ranges into sorted, coalesced raw prefixes plus the raw family bitmap. Require at least one selected record across both families; a valid country code with zero records fails publication even under `invert yes`. Apply the 500,000 raw-prefix bound per family. Fail the refresh on overflow or zero records and keep the previous generation. Write the raw dataset (`meta/address-group/data/{group}/{digest}`), pointer (`meta/address-group/set/{group}`, carrying the source identity covering sorted country codes and the five registry locations), raise `meta/address-group/generation`, and emit `address-group/dataset-stored`.
4. **Consume and lower.** The firewall reads the stored raw dataset through `remote-group`'s consumer path, checks family compatibility against the raw family bitmap (Decision 3), and applies `invert yes` at the half-open interval level (`SetFlagInterval` + `RawIntervals`). No plugin imports the firewall. On a VPP backend, VPP's existing verifier (`internal/plugins/firewall/vpp/verify.go`) rejects the lowered named sets automatically.
5. **Status and diagnostics.** Extend `show policy address-group` with nested per-RIR status rows and expose per-registry refresh, parse, checksum, and GC-pin failures through the owner's existing doctor codes and report-bus warnings.

### Changed-Wire Census

**Search evidence:** Searched `internal`, `pkg`, `cmd`, `test` and `docs` for `source-country`, `destination-country`, `geoip`, `maxmind`, `rir-current`. Positive control `internal/component/firewall/config.go` `parseWhenBlock`. The new fields have no existing carriers.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|---|---|---|---|---|
| `country`, `invert` and `system rir delegation-source` (`url`, `file`, `verify-md5`) | writer | operator, `geoip-source-destination.ci`, configuration clients | AC-1, AC-4 | Reuses existing `system rir delegation-source` (`url`); augments with optional `file` and `verify-md5`; ordinary address match preserved |
| `country`, `invert` and `system rir delegation-source` (`url`, `file`, `verify-md5`) | reader | address-group YANG and source registration in `internal/plugins/addressgroup`, `policygroup` core-leaf callback seam, `firewall` `OnExtraConfigRead` / `RestoreConfigRoots`, external schema clients | AC-1, AC-4 | Firewall receives `system/rir` generically via `policygroup.OnExtraConfigRead` -> `registry.AddConfigRead` and `RestoreConfigRoots()` |
| Registry statistics and companion `.md5` | writer | five RIR feeds, HTTPS mirror, or local file under `<config-dir>/rir-import/` | AC-9, AC-10 | External input; reject incomplete, corrupt, or oversized inputs |
| Registry statistics and companion `.md5` | reader | owner RIR parser and integrity check | AC-9, AC-10 | Tolerates `EU`/`AP`/`UK`/blank `cc`; rejects malformed rows whole |
| Accepted registry manifests and chunks | writer | owner refresh worker via SDK `StatePut` (`meta/address-group/rir-current/{registry}`, `meta/address-group/rir/{registry}/{digest}/{index}`) | AC-5, AC-11 | New owner-only keys; firewall holds no grant |
| Accepted registry manifests and chunks | reader | owner startup, reconciliation, GC, and backup restore via SDK `StateGet`/`StateList` | AC-5, AC-11 | Per-registry `StateList` bounded to <= 2 generations |
| Derived group dataset/pointer/notice | writer | owner via `remote-group` raw dataset format | AC-1..AC-4 | Reuses `remote-group` raw dataset + raw family bitmap unchanged |
| Derived group dataset/pointer/notice | reader | firewall consumer via `remote-group` reader | AC-1..AC-4 | Interval-level inversion in firewall; no country-specific firewall code |
| Registry status rows | writer | owner `show policy address-group` provider | AC-12 | Nested row list under each country group |
| Registry status rows | reader | CLI, API, REST, gRPC, MCP, web UI clients | AC-12 | Standard structured tree + pipes |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | All five RIR delegated-extended feeds stay below 64 MiB and publish version 2 or 2.3 headers with 7+ pipe-separated fields | `docs/architecture/firewall/firewall-domain-group.md` Facts row (verified 2026-12-12: AFRINIC ~1 MiB, APNIC ~9.3 MiB, ARIN ~13 MiB, LACNIC ~4.6 MiB, RIPE NCC ~18.2 MiB) | A feed growing past 64 MiB fails the cap and alerts via doctor rather than truncating; cap constant can be raised with a new key chunk count | Facts row + `TestGeoIPSourceParse` | validated (Facts row) |
| A-2 | Existing SDK state RPCs (`StateGet`, `StatePut`, `StateRemove`, `StateList`) suffice for atomic manifest-over-chunks persistence without a new server RPC | Read `pkg/plugin/sdk/sdk_state.go` and `internal/component/plugin/server/dispatch_state.go` | Ambiguous manifest write recovery would need an extra protocol op | `TestRegistryManifestRestore` with injected pre/post-commit failures | validated (source read) |
| A-3 | Per-registry `StateList("meta/address-group/rir/{registry}/")` with at most 2 digest generations per registry uses at most 512 keys, far below `rpc.StateListMax` (4,096) | 256 chunks max per 64 MiB file × 2 generations = 512 keys < 4,096 (`pkg/plugin/sdk/sdk_state.go`) | A registry with > 2 uncollected generations could accumulate keys; refusing a 3rd generation while GC is blocked prevents hitting 4,096 | `TestRegistryGCBoundedBelowStateListMax` | validated (`TestRegistryGCBoundedBelowStateListMax`) |
| A-4 | Inverting a large IPv6 country (such as `US`) at the nftables half-open interval level produces at most N+1 intervals and stays far below the 500,000 limit | Mathematical property of 1D interval complement on coalesced intervals; `SetFlagInterval` + `RawIntervals` in `internal/component/firewall/model.go` | CIDR-decomposing inverted IPv6 prefixes would blow past 500,000 | `TestGeoIPInvertLargeIPv6IntervalCount` | validated (`TestGeoIPInvertLargeIPv6IntervalCount` + `test/firewall/geoip-invert.ci`) |
| A-5 | VPP's existing verifier (`internal/plugins/firewall/vpp/verify.go`) rejects any firewall table declaring named `Sets` without country-specific code | Read `internal/plugins/firewall/vpp/verify.go` `verifyTable` (line 54) | VPP would silently accept or require a custom check | `test/parse/geoip-invalid.ci` | validated (source read) |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A partial or truncated RIR download makes an inverted country group match most of the Internet | Checksum mismatch, summary count mismatch, or `failed-truncated` metric | Validate all five registries completely (checksum when enabled, version header, summary totals across all rows, row syntax) before updating any group; keep previous generation on failure (AC-6, AC-10) |
| R-2 | Uncollected RIR chunks across 5 registries exceed `StateListMax` (4,096) and wedge GC | Doctor finding on blocked GC | List per-registry prefixes only and cap each registry at 2 generations (<= 512 keys) |
| R-3 | RIR files contain `EU`, `AP`, `UK`, or blank `cc` rows that a naive ISO-only parser rejects, breaking every refresh | Parse error on live RIPE/APNIC feeds | Explicitly tolerate `EU`, `AP`, `UK`, and blank `cc` in the parser, count them in summary totals, and skip them for ISO country buckets (AC-9) |
| R-4 | Local `file` override follows a symlink or traverses outside `<config-dir>/rir-import/` | Path rejection or `ELOOP` | Open via `os.Root` + `O_NOFOLLOW`, accept single clean filenames only, require regular files |
| R-5 | Operators mistake RIR registration country for packet geolocation | Operator confusion | Document explicitly in `docs/guide/firewall.md` and YANG descriptions that RIR data reflects registration holder country, not physical location |
| R-6 | Clearing one country group accidentally wipes shared RIR chunks still needed by another country group | Second country group fails to rebuild | `clear policy address-group <name>` clears only that group's derived dataset/pointer and retains shared RIR inputs while any country group remains configured |

## Wiring Test (MANDATORY -- NOT deferrable)
| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `country [ NL ]` and `source-address @home` | → | owner publication and firewall read | `test/firewall/geoip-source-destination.ci` (proposed) |
| `system rir delegation-source ripencc` mirror-only edit | → | `policygroup` core-leaf `OnExtraConfigRead` + `SourceIdentity` seam and firewall verify/reconcile/restore | `TestRegistryMirrorOnlyChange` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | One term with `source-address @home` (NL only) and `destination-address @abroad` (US) | Two distinct sets are matched, the source set holds only NL ranges and the destination set only US ranges, and a packet must satisfy both | Unrelated rules keep their own group matches. |
| AC-2 | The same country list used in two rules (and across two tables) | One set per table and family is shared by references to that group within a table, and each referencing table receives its own set | Separate tables need separate sets because nftables scopes sets by table. |
| AC-3 | IPv4 and IPv6 | Each family gets its own set, and an `inet` table term gets its IPv6 twin through the forwarding consumer | Each family retains its own prefixes because key widths differ. |
| AC-4 | `country [ NL ]; invert yes`, plus a large IPv6 country fixture with `invert yes` | Matches addresses outside the listed countries using interval-level complement in the firewall (N intervals -> at most N+1 intervals, never CIDR-decomposing IPv6 hosts past the 500k cap). A selection with zero records refuses publication before inversion; a missing family never yields a universal match | Unrelated groups keep their original polarity. |
| AC-5 | One or more RIRs unreachable at refresh | That RIR's last good data stays in force with the other RIRs' fresh data, a warning is logged, and `ze doctor` reports the RIR, its URL/file, the age of its data and the fix | Previously accepted data for the failed registry stays active to preserve coverage. |
| AC-6 | No RIR data at first start (unreachable and no last good copy) | A live commit referencing unavailable data fails with the update command. At cold start the affected table waits for all five inputs under the remote-group rule; never an empty set that silently matches nothing | Tables with complete data continue to serve. |
| AC-7 | Unknown, lowercase, duplicate, or non-ISO regional/legacy country code (`XX`, `nl`, `EU`, `AP`, `UK`) in config | Verify names the invalid code, explains the ISO 3166-1 alpha-2 rule, and gives the accepted uppercase fix (suggesting `GB` for `UK`) | Other valid country groups still validate independently. |
| AC-8 | VPP backend with a firewall term referencing a `country` group | Lowering produces named interval sets rejected by VPP's existing verifier (`internal/plugins/firewall/vpp/verify.go` `verifyTable`) with its standard named-set refusal (`table <name>: named sets not supported by backend vpp (VPP ACL plugin has no set equivalent)`); no country-specific code is added to VPP | Supported kernel rules continue to work. |
| AC-9 | An RIR file containing non-power-of-two IPv4 counts, IPv6 records, `available`/`reserved` rows with blank `cc`, and `EU`/`AP`/`UK` rows | Summary totals validate across all rows; IPv4 counts become exact minimal CIDR covers without rounding; IPv6 records become prefixes; `available`, `reserved`, blank-`cc`, and `EU`/`AP`/`UK` rows are tolerated without failing the file and add nothing to ISO country buckets | Records outside the requested countries stay in the raw RIR cache for other groups. |
| AC-10 | An RIR file truncated, failing its checksum (when `verify-md5 true`), exceeding 64 MiB decompressed, overflowing IPv4 range end, or carrying an unreadable line; separately a mirror with `verify-md5 false` and no `.md5` file | The first is treated as a failed fetch keeping the last good copy, never a shorter list; the second accepts the mirror without a `.md5` file while still enforcing HTTPS TLS and strict RIR format validation | The last complete generation remains active to avoid partial coverage. |
| AC-11 | Restart with registries unreachable; ambiguous manifest `StatePut` failures; local `file` symlink/traversal attempt; `clear policy address-group <name>` with two country groups | Restart rebuilds from persisted chunks/manifests via existing SDK RPCs; ambiguous manifest writes pin both generations (max 2 per registry, per-registry `StateList`) until readback reconciliation resolves them; symlinks/`..` in `file` are rejected via `os.Root` + `O_NOFOLLOW`; clearing one country group withdraws only that group while retaining shared RIR chunks for the second group (and GC collects RIR chunks once no country group remains) | Unrelated groups and retained RIR inputs remain intact. |
| AC-12 | `show policy address-group` from every surface | Nested per-RIR status rows under each country group reporting registry, source, last successful fetch, file date, record count, and last error | Other address-group status fields keep their existing meaning. |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Blocks traffic from one country to another using `@home` and `@abroad` | commit `country` groups → owner fetches 5 RIR feeds → raw dataset + notice → firewall lowers distinct source/destination sets → kernel | `test/firewall/geoip-source-destination.ci` |
| 2 | Excludes domestic traffic with `country [ NL ]; invert yes` across IPv4 and IPv6 | raw dataset + raw family bitmap → firewall interval-level complement → kernel | `test/firewall/geoip-invert.ci` |
| 3 | Runs behind an air-gapped local mirror or skips `.md5` on an internal HTTPS mirror | `system rir delegation-source` (`file` / `url` / `verify-md5`) → `os.Root` local read or HTTPS mirror → `policygroup` source-identity seam → firewall | `test/plugin/geoip-refresh.ci` |
| 4 | Restarts while RIR servers are unreachable, or clears one of two country groups | persisted chunked RIR state → startup rebuild / per-group clear preserving shared chunks | `test/plugin/geoip-refresh.ci` |
| 5 | Enters an invalid code (`UK` or `nl`) or targets VPP backend | validator refuses invalid code with ISO fix; VPP `verifyTable` refuses named sets on VPP backend | `test/parse/geoip-invalid.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestGeoIPSetNamesPerSide` | `internal/component/firewall/config_test.go` | AC-1, AC-2 | |
| `TestGeoIPSourceParse` | `internal/plugins/addressgroup` | RIR file parse incl. `EU`/`AP`/`UK`/blank `cc`, non-power-of-2 IPv4, overflow, AC-7, AC-9, AC-10 | |
| `TestGeoIPRefreshKeepsLastGood`, `TestGeoIPMirrorWithoutMD5AndLocalRootNoFollow` | `internal/plugins/addressgroup` | AC-5, AC-10, AC-11 (`verify-md5 false`, `os.Root` + `O_NOFOLLOW`) | |
| `TestRegistryManifestRestore`, `TestRegistryGCBoundedBelowStateListMax`, `TestGeoIPClearRetainsSharedChunks` | `internal/plugins/addressgroup` | AC-5, AC-11 (ambiguous write recovery without server barrier, <= 2 generations per-registry `StateList`, clear/GC) | |
| `TestGeoIPInvertLargeIPv6IntervalCount` | `internal/component/firewall` | AC-4 (N+1 interval complement, no 500k CIDR blowup) | |
| `TestPolicyGroupSourceIdentityExtraRoots`, `TestRegistryMirrorOnlyChange` | `internal/core/policygroup`, `internal/component/firewall` | pure core-leaf `RegisterExtraConfigRead`/`OnExtraConfigRead` (both init orders), `RestoreConfigRoots()`, mirror-only diff re-evaluation on `system/rir` | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| country code length | 2 uppercase ASCII letters (ISO 3166-1 alpha-2) | 2 (`NL`, `GB`) | 1 (`N`) | 3 (`NLD`), unknown (`XX`), regional (`EU`, `AP`, `UK`) |
| RIR file size (decompressed) | 0..64 MiB | 64 MiB | N/A | 64 MiB + 1 byte (fails as truncated) |
| RIR chunk size / count | 1..256 KiB / 1..256 chunks | 256 chunks | 0 chunks | 257 chunks |
| RIR manifest size | 1..16 KiB | 16 KiB | 0 bytes | > 16 KiB |
| IPv4 record count (`value`) | 1..2^32 (no end-address overflow past `255.255.255.255`) | `start + count - 1 == 255.255.255.255` | 0 | `start + count - 1` overflows uint32 |
| IPv6 prefix length (`value`) | 0..128 | 128 | negative | 129 |
| merged raw prefixes per family | 0..500,000 | 500,000 | 0 across both families (refused) | 500,001 (refresh fails) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `geoip-source-destination` | `test/firewall/geoip-source-destination.ci` | AC-1 with fixture RIR data | |
| `geoip-refresh` | `test/plugin/geoip-refresh.ci` | AC-5, AC-6 and AC-9 through AC-12 with five local fixtures, restart, and clear | |
| `geoip-invalid` | `test/parse/geoip-invalid.ci` | AC-7 (incl. `EU`/`AP`/`UK`), AC-8 (VPP refusal), two sources, and a reference from a service list | |
| `geoip-invert` | `test/firewall/geoip-invert.ci` | AC-2 through AC-4 including adjacent ranges, both families, large IPv6 interval complement, and separate tables | |

## Subsystems changed
- `internal/plugins/addressgroup` - `country` source registration, augment on `system rir delegation-source` (`file`, `verify-md5`), `ConfigReads: ["policy", "system/rir"]`, `policygroup.RegisterExtraConfigRead("system/rir")`, RIR parser (tolerating `EU`/`AP`/`UK`/blank `cc`), scheduler, chunked state persistence and per-registry bounded GC, `os.Root` local file import, clear semantics, doctor checks, and nested per-RIR status rows.
- `internal/core/policygroup` - pure core-leaf `RegisterExtraConfigRead`/`OnExtraConfigRead`/`ExtraConfigReads` callback registry and generic `SourceIdentity` provider seam (zero `internal/component/*` imports).
- `internal/component/firewall` - `init()` subscription to `policygroup.OnExtraConfigRead` calling `registry.AddConfigRead(ConfigRoot, root)`, `RestoreConfigRoots()` appending `policygroup.ExtraConfigReads()`, generic `policygroup.SourceIdentity` wiring across verify/startup/reload/restore, and firewall unit tests (`TestGeoIPSetNamesPerSide`, `TestGeoIPInvertLargeIPv6IntervalCount`, `TestRegistryMirrorOnlyChange`) with zero country-specific or `system/rir` code.
- `internal/component/resolve/irr` - export `PublishedDelegationURLs()` from `publishedDelegation` so `address-group` shares Ze's one source of truth for the five official RIR URLs beside `RegistryTokens()`.
- `internal/component/config/storage` - add `AddRestoreInputSelectorRoot(owner, root string) error` so firewall dynamically subscribes extra config roots (`system/rir`) into restore input collection without coupling to country sources.
- `pkg/zefs` - bounded RIR registry manifest (`ValueMax` 16 KiB) and chunk (`ValueMax` 256 KiB) key registrations.
- `test/firewall` - kernel source/destination and interval-level inversion tests with local RIR fixtures.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `address-group` config augment (`policy address-group country`, optional `file` and `verify-md5` on `/sys:system/sys:rir/sys:delegation-source`, country default refresh interval under `system address-group`) |
| YANG validation constraints | Yes | uppercase 2-letter country pattern, `url`/`file` exclusivity, clean single-filename pattern |
| YANG custom validators | Yes | ISO 3166-1 alpha-2 country-code check (refusing unknown/duplicate/`EU`/`AP`/`UK`), one-source rule via `policygroup` |
| CLI commands/flags | Yes | reuses `show`/`update`/`clear policy address-group` with nested RIR status rows |
| CLI grammar (keyword before value) | Yes | follows `remote-group`'s `show`/`update`/`clear policy address-group` grammar |
| Editor autocomplete | Yes | reuses `remote-group`'s sourced-group completion + ISO country-code completion |
| Functional test for new RPC/API | Yes | `test/plugin/geoip-refresh.ci`, `test/firewall/geoip-*.ci`, `test/parse/geoip-invalid.ci` |
| Pipe completeness | Yes | nested RIR status rows rendered through shared tree/pipe renderer |
| Env var registration | No | configuration only |
| Doctor check for runtime dependencies | Yes | per-RIR stale/unreachable/parse/checksum/blocked-GC findings under `address-group`'s doctor check |
| Prometheus counters/metrics | Yes | reuses `ze_address_group_*` metrics labeled with `source="country"` and per-RIR failure counters |
| BGP family surface | N-A | no BGP family |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature? | Yes | `docs/features/` entry for registration-country address groups |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, `docs/guide/firewall.md` (including explicit registration-vs-geolocation note and `EU`/`AP`/`UK` note) |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`, `docs/guide/command-catalogue.md` (`show policy address-group` RIR status rows) |
| 4 | API/RPC added/changed? | No | reuses existing `address-group` commands and SDK state RPCs |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md` (`address-group` gains `country` source) |
| 6 | Has a user guide page? | Yes | `docs/guide/firewall.md`, `docs/guide/route-policy.md` |
| 7 | Wire format changed? | No | reuses `remote-group` binary dataset codec |
| 8 | Plugin SDK/protocol changed? | No | uses existing SDK `StateGet`/`StatePut`/`StateRemove`/`StateList` only |
| 9 | RFC behavior implemented? | No | consumes RIR Statistics Exchange Format (`standards/rir/short/rir-statistics-exchange-format.md`) |
| 10 | Test infrastructure changed? | No | local fixture files and existing HTTP fixture server |
| 11 | Affects daemon comparison? | Yes | `docs/guide/migrating-from-vyos.md` (VyOS GeoIP maps to `policy address-group ... country`) |
| 12 | Internal architecture changed? | Yes | `docs/architecture/firewall/firewall-domain-group.md` (owner page), `docs/architecture/zefs-format.md` (RIR chunk/manifest keys) |
| 13 | Route metadata keys? | No | - |
| 14 | Prometheus counters? | Yes | owner architecture page |
| 15 | Registered inventory changed? | Yes | `pkg/zefs` key inventory |
| 16 | Changed source referenced by doc anchors? | Yes | update any anchors in touched pages |
| 17 | Existing docs show examples for this area? | Yes | `docs/guide/firewall.md` country-group examples |

## Design presentation

### What changes

The proposed `country` source matches the registration country of an allocation
using the five RIR delegated-extended statistics files. It does not establish
the physical location of the person sending a packet. It reuses `remote-group`'s
raw dataset codec, interval-level firewall inversion, and existing SDK state
RPCs, with zero country-specific code in the firewall component or VPP plugin.

### Before and after

1. Today the operator must assemble prefixes. With `policy { address-group home { country [ NL BE ]; } }`, the owner keeps the list up to date. A term uses `source-address @home`.
2. With `country [ NL ]; invert yes`, a destination match selects addresses outside those ranges via interval-level complement in nftables. An unavailable feed never becomes a match for every address.

### Alternatives set aside

A separate country plugin duplicates refresh and storage. Dedicated firewall
keywords would bypass the policy registry. A duplicate `system address-group
registry` block would duplicate `system rir delegation-source` (`docs/architecture/resolve.md`).
Reading `system/rir` directly inside the firewall component (or importing
`registry` from `internal/core/policygroup`) would violate module tier and
modularity boundaries. The owner selected free RIR delegated statistics over an
MMDB dependency.

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Country exclusion | `country [ NL BE ]; invert yes;` uses the common group modifier. | Decided 2026-12-12, decisions 10 and 10a |

## Implementation Steps

1. **Wiring**. Add the generic `policygroup` source-identity + extra-read-root seam, register the `country` source and `pkg/zefs` RIR keys, and test both address fields.
2. **Parser & local/mirror fetch**. Implement RIR header/summary/row parsing (tolerating `EU`/`AP`/`UK`/blank `cc`), non-power-of-two IPv4 exact covers, `verify-md5`, and `os.Root` + `O_NOFOLLOW` local import.
3. **Chunked persistence, refresh, clear & interval inversion**. Persist chunks before manifest swap via existing SDK RPCs, implement per-registry bounded GC (`<= 2` generations), shared-chunk clear semantics, interval-level inversion tests for large IPv6 countries, status rows, doctor checks, and `docs/guide/firewall.md`.

## VyOS reference

T9332 (merge `1bd023055`, PR #5487): `92c2d6ec5` "fix GeoIP source/destination
nftables set name collision", with smoketest `a9bd2b76e`. AC-1 carries it.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] No code snippets
- [ ] Subsystems changed names directories, not files
- [ ] AC-N rows carry testable assertions and permitted survivors
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row

### Goal Gates (MUST pass)
- [ ] AC-1..AC-12 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Targeted scoped tests pass (run by the main thread): `./le test unit pkg path internal/core/policygroup/`, `./le test unit pkg path internal/plugins/addressgroup/`, `./le test unit pkg path internal/component/firewall/`, and the named `.ci` tests
- [ ] Integration and Documentation checklists answered with evidence

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior

### Closure
- [x] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [x] `/ze-review` gate clean
- [x] **Commit A:** code + tests + docs + edited spec
- [x] **Commit B:** `remove plan/post-release/features/spec-firewall-geoip-set.md` only

---

## Implementation Summary

### What Was Implemented
- **Core-leaf extra-config-read and source-identity seam (`internal/core/policygroup/source.go`, `source_extra_test.go`):** Added `SourceIdentity.Key`, `SourceIdentityWithSectionsFunc`, `RegisterSourceWithSectionsIdentity`, `SourceIdentityFromNodeWithSections`, and pure core-leaf callback registry (`RegisterExtraConfigRead`, `OnExtraConfigRead`, `ExtraConfigReads`) with zero `internal/component/*` imports.
- **Restore & RIR URL sharing (`pkg/zefs/keys.go`, `internal/component/resolve/irr/rir.go`, `internal/component/config/storage/restore_inputs.go`):** Registered owner-only `KeyAddressGroupRIRChunk` (`ValueMax` 256 KiB) and `KeyAddressGroupRIRManifest` (`ValueMax` 16 KiB), exported `irr.PublishedDelegationURLs()`, and added `storage.AddRestoreInputSelectorRoot`.
- **Source-agnostic firewall integration (`internal/component/firewall/{register,producer_verify,engine,sourced_group,sourced_restore}.go`):** Subscribed `policygroup.OnExtraConfigRead` in `firewall`'s `init()` to call `registry.AddConfigRead` and `storage.AddRestoreInputSelectorRoot`, appended `policygroup.ExtraConfigReads()` in `RestoreConfigRoots()`, and propagated `ExtraSections` across verify, startup, reload, and restore with zero `country` or `system/rir` coupling in `firewall`.
- **`country` member source in `address-group` (`internal/plugins/addressgroup/`):**
  - Augmented `policy address-group` with `leaf-list country` (`ze:ordered;`) and `/sys:system/sys:rir/sys:delegation-source` with optional `file` (mutually exclusive with `url`) and `verify-md5` (default `true`), plus `system address-group country-refresh-interval` (`ze-address-group-conf.yang`).
  - Added 249-code uppercase ISO 3166-1 alpha-2 table, validators (refusing unknown, lowercase, duplicates, and `EU`/`AP`/`UK` with `GB` suggestion for `UK`), and completion (`iso3166.go`, `completion.go`).
  - Added RIR Statistics Exchange Format v2/v2.3 parser tolerating `EU`/`AP`/`UK`/blank `cc`, validating summary totals across all rows, converting non-power-of-two IPv4 counts to exact minimal CIDR covers with uint32 overflow checks, and checking IPv6 prefix lengths/host bits (`rir_parse.go`).
  - Added hardened HTTP/HTTPS fetch (`ProxyFromEnvironment` disabled, redirect refusal, 64 MiB cap, optional `.md5` verification, redacted single-line `rirError`) and TOCTOU-safe `os.Root` + `O_NOFOLLOW` local file import under `<config-dir>/rir-import/` (`rir_fetch.go`).
  - Added chunked manifest persistence (`chunks 0..N-1` written before manifest swap, SHA-256 `sourceDigest()` in `rirManifest.Source`), ambiguous-write pinning and reconciliation, corrupt-manifest recovery, per-registry `StateList` bounded to `<= 2` generations, single-group clear retaining shared RIR chunks, unused-RIR GC, nested per-RIR `show policy address-group` rows, and doctor diagnostics (`rir_store.go`, `owner.go`, `datasets.go`, `schedule.go`, `command.go`, `doctor.go`, `enrich.go`, `metrics.go`, `restore_inputs.go`, `live_restore.go`).
- **Fixtures & functional tests:** Added `internal/test/fixture/{register_address_group_geoip,netfilter_fixture_address_group_geoip}.go` and promoted `test/parse/geoip-invalid.ci`, `test/firewall/geoip-source-destination.ci`, `test/firewall/geoip-invert.ci`, and `test/plugin/geoip-refresh.ci`.

### Bugs Found/Fixed
1. **Duplicate `country [ NL NL ]` silently deduplicated by parser:** `BracketLeafListNode` deduplicated without `ze:ordered;`. Added `ze:ordered;` on `leaf-list country` in `ze-address-group-conf.yang`; verified by `test/parse/geoip-invalid.ci` seq 3.
2. **Startup pre-load `due=now` entries survived `loadStored()`:** `absorbPendingConfig` -> `installConfig` armed immediate `due=now` for all 5 RIRs before `loadStored()` read persisted manifests, triggering offline fetches at boot. Added `schedule.clearDue()` before `rearmSchedule()` in `datasets.go` (`loadStored`); verified by `TestStartupLoadStoredClearsPreLoadRIRSchedule` and `test/plugin/geoip-refresh.ci`.
3. **Fixture `edge_b` dropped loopback/SSH on `hook input`:** Inverted `@home-inv` drop rule on `hook input` blocked `127.0.0.1` and VM SSH. Changed `edge_b` to `hook forward` priority 10; verified 2/2 runs PASS in QEMU.
4. **Review Gate Round-1 findings (5 fixed, Round 2 CLEAN):** Fixed `redactRIRFetchError` unredacted `errors.Join` and plaintext `rirManifest.Source` (`TestGeoIPCredentialRedaction`); fixed ambiguous-write download guard, corrupt-manifest recovery, and `reconciledChange` propagation (`TestGeoIPAmbiguousRefusesDownloadAndRecoversFromCorruptManifest`); added `defer o.rearmSchedule()` in `refreshCountryGroupNow`; sized 5-RIR `update` timeout budget (`6 * fetchRequestTimeout` with per-RIR `fetchRequestTimeout`); passed `system/rir` extra sections in `resolveStoredSource`.

### Documentation Updates
- Updated `docs/guide/firewall.md` (source anchors `parseTermForTableWithDatasets`, `parseTableWithDatasets`, `country` section, registration-vs-geolocation note, `EU`/`AP`/`UK` note), `docs/guide/configuration.md`, `docs/guide/command-reference.md`, `docs/guide/plugins.md`, `docs/guide/route-policy.md`, `docs/guide/migrating-from-vyos.md`, `docs/architecture/address-group-owner.md`, `docs/architecture/zefs-format.md`, `docs/architecture/firewall/{README,fw-6-firewall-vpp,table-ownership-and-shutdown-flush}.md`, `internal/plugins/addressgroup/README.md`, `features/policy-address-group.md`, and created `website/changes/fragments/firewall-geoip-set.md`.
- Verified `./le doc check hierarchy` (`documentation hierarchy is complete`), `./le doc ste check` (`ste check: OK -- no habit grew`), and `./le doc check all` (0 documentation drift, 0 YANG/handler contract failures, 0 command help shape issues, 0 broken Spec 7 anchors).

### Deviations from Plan
- Added `internal/component/config/storage` (`AddRestoreInputSelectorRoot`) so `firewall`'s `OnExtraConfigRead` subscription also registers extra config roots into backup/restore input selection without naming `system/rir` in `firewall`.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `test/draft/firewall/geoip-invert.ci` put an `invert yes` drop rule on `hook input` in `edge_b`, dropping loopback SSH probes and QEMU VM SSH traffic | Inverted country drops on `hook input` match `127.0.0.1` and `10.0.2.2` | Multi-run QEMU test | Switched `edge_b` in `netfilter_fixture_address_group_geoip.go` to `hook forward` priority 10; re-proved 2x PASS in QEMU |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Register `country` member source in `internal/core/policygroup` owned by `address-group` | Done | `internal/core/policygroup/source.go`, `internal/plugins/addressgroup/register.go` | Pure core-leaf `RegisterExtraConfigRead`/`OnExtraConfigRead` + `SourceIdentityFromNodeWithSections` |
| Reuse and augment `system rir delegation-source` (`file`, `verify-md5`) + `irr.PublishedDelegationURLs()` | Done | `internal/component/resolve/irr/rir.go`, `internal/plugins/addressgroup/yang/ze-address-group-conf.yang` | No duplicate registry container; `ValidateFetchURL` + `redact.URL` reused |
| RIR v2/v2.3 parser tolerating `EU`/`AP`/`UK`/blank `cc` + exact IPv4 cover + IPv6 checks | Done | `internal/plugins/addressgroup/rir_parse.go`, `iso3166.go` | Rejects malformed files whole; refuses `EU`/`AP`/`UK` in config with `GB` suggestion for `UK` |
| Hardened HTTP/HTTPS + `os.Root`/`O_NOFOLLOW` local import + chunked store/GC/clear/restore | Done | `internal/plugins/addressgroup/rir_fetch.go`, `rir_store.go`, `owner.go`, `restore_inputs.go`, `live_restore.go` | `<= 2` generations per registry, per-registry `StateList`, shared-chunk clear |
| Interval-level firewall inversion (`SetFlagInterval` + `RawIntervals`) & VPP refusal | Done | `internal/component/firewall/sourced_group.go`, `internal/plugins/firewall/vpp/verify.go` | Zero `country`/`system/rir` strings in `firewall` or `vpp` |
| Nested per-RIR status rows in `show policy address-group` & doctor findings | Done | `internal/plugins/addressgroup/command.go`, `doctor.go` | Verified end-to-end in `test/plugin/geoip-refresh.ci` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestGeoIPSetNamesPerSide`, `test/firewall/geoip-source-destination.ci` | Separate `pg4_home`/`pg6_home` and `pg4_abroad`/`pg6_abroad` sets in kernel nftables |
| AC-2 | Done | `TestGeoIPSetNamesPerSide`, `test/firewall/geoip-invert.ci` | Shared set per family within `edge_a`, separate sets in `edge_b` |
| AC-3 | Done | `test/firewall/geoip-source-destination.ci`, `test/firewall/geoip-invert.ci` | IPv4 and IPv6 sets + `inet` twin rules |
| AC-4 | Done | `TestGeoIPInvertLargeIPv6IntervalCount`, `test/firewall/geoip-invert.ci` | 4,096 IPv6 `/48` blocks -> `<= N+1` intervals; 256 IPv6 blocks in kernel `<= 257` intervals |
| AC-5 | Done | `TestGeoIPRefreshKeepsLastGood`, `test/plugin/geoip-refresh.ci` | Failed RIR keeps last-good data, healthy RIR updates apply, `ze doctor` names RIR/source/age/fix |
| AC-6 | Done | `TestGeoIPRefreshKeepsLastGood`, `test/plugin/geoip-refresh.ci` | Hold-back until all 5 RIRs ready; empty/unavailable refuses publication |
| AC-7 | Done | `TestGeoIPSourceParse`, `test/parse/geoip-invalid.ci` | Refuses `XX`, `nl`, `[ NL NL ]`, `EU`, `AP`, `UK` (suggesting `GB`) |
| AC-8 | Done | `test/parse/geoip-invalid.ci` seq 9 | VPP `verifyTable` rejects `pg4_home` with `named sets not supported by backend vpp` |
| AC-9 | Done | `TestGeoIPSourceParse`, `test/firewall/geoip-source-destination.ci`, `test/plugin/geoip-refresh.ci` | Exact non-power-of-two IPv4 cover, IPv6 prefixes, `EU`/`AP`/`UK`/blank `cc` tolerated |
| AC-10 | Done | `TestGeoIPSourceParse`, `TestGeoIPMirrorWithoutMD5AndLocalRootNoFollow`, `test/plugin/geoip-refresh.ci` | Bad MD5/truncation/overflow/64 MiB cap fail whole; `verify-md5 false` works |
| AC-11 | Done | `TestRegistryManifestRestore`, `TestRegistryGCBoundedBelowStateListMax`, `TestGeoIPClearRetainsSharedChunks`, `TestStartupLoadStoredClearsPreLoadRIRSchedule`, `TestGeoIPAmbiguousRefusesDownloadAndRecoversFromCorruptManifest`, `test/plugin/geoip-refresh.ci` | Offline restart, ambiguous-write/corrupt recovery, `<= 2` generations, `os.Root`+`O_NOFOLLOW`, clear retaining shared chunks |
| AC-12 | Done | `TestGeoIPRefreshKeepsLastGood`, `test/plugin/geoip-refresh.ci` | Nested `registries` slice under each country group with registry/source/fetched-at/file-date/records/last-error |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestGeoIPSetNamesPerSide` | Done | `internal/component/firewall/config_test.go` | PASS |
| `TestGeoIPSourceParse` | Done | `internal/plugins/addressgroup/geoip_test.go` | PASS (+ revert-red verified) |
| `TestGeoIPRefreshKeepsLastGood`, `TestGeoIPMirrorWithoutMD5AndLocalRootNoFollow` | Done | `internal/plugins/addressgroup/geoip_test.go` | PASS |
| `TestRegistryManifestRestore`, `TestRegistryGCBoundedBelowStateListMax`, `TestGeoIPClearRetainsSharedChunks` | Done | `internal/plugins/addressgroup/geoip_test.go` | PASS |
| `TestGeoIPInvertLargeIPv6IntervalCount` | Done | `internal/component/firewall/sourced_group_test.go` | PASS |
| `TestPolicyGroupSourceIdentityExtraRoots`, `TestRegistryMirrorOnlyChange` | Done | `internal/core/policygroup/source_extra_test.go`, `internal/component/firewall/sourced_group_test.go` | PASS |
| `TestStartupLoadStoredClearsPreLoadRIRSchedule`, `TestGeoIPCredentialRedaction`, `TestGeoIPAmbiguousRefusesDownloadAndRecoversFromCorruptManifest` | Done | `internal/plugins/addressgroup/geoip_test.go` | Added regression tests, all PASS |
| `geoip-source-destination`, `geoip-invert`, `geoip-refresh`, `geoip-invalid` | Done | `test/firewall/`, `test/plugin/`, `test/parse/` | All 4 promoted and PASS (Linux tests 2x each in QEMU) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/core/policygroup/source.go`, `source_extra_test.go` | Done | Core-leaf extra-read & source-identity seam |
| `pkg/zefs/keys.go`, `internal/component/resolve/irr/rir.go`, `internal/component/config/storage/restore_inputs.go` | Done | RIR keys, published URL export, dynamic restore root |
| `internal/component/firewall/{register,producer_verify,engine,sourced_group,sourced_restore,config_test,sourced_group_test}.go` | Done | Generic extra-read wiring & tests |
| `internal/plugins/addressgroup/{iso3166,rir_parse,rir_fetch,rir_store,geoip_test}.go` + owner/YANG/command/doctor/restore updates | Done | Full `country` source implementation |
| `internal/test/fixture/{register_address_group_geoip,netfilter_fixture_address_group_geoip}.go` + 4 `.ci` tests | Done | Promoted and proven |
| 13 documentation files + `website/changes/fragments/firewall-geoip-set.md` | Done | Hierarchy + STE clean |

### Audit Summary
- **Total items:** 22
- **Done:** 22
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 1 (added `storage.AddRestoreInputSelectorRoot` to keep `firewall` decoupled from `system/rir`)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Distinct source/destination country sets (`@home` vs `@abroad`) from 5 RIR feeds | functional test (QEMU) | `test/firewall/geoip-source-destination.ci` PASS 2/2 in QEMU (`kernel 7.3.0-ze`, 3.5s / 6.3s) |
| Interval-level complement (`invert yes`) across IPv4/IPv6 and multiple tables without CIDR blowup | unit + functional test (QEMU) | `TestGeoIPInvertLargeIPv6IntervalCount` PASS + `test/firewall/geoip-invert.ci` PASS 2/2 in QEMU (9.8s / 7.0s) |
| Local `os.Root` import, `verify-md5 false`, 1-RIR failure retention + doctor/show, offline restart, shared-chunk clear | unit + functional test (QEMU) | `TestGeoIPRefreshKeepsLastGood`, `TestRegistryManifestRestore`, `TestGeoIPClearRetainsSharedChunks` PASS + `test/plugin/geoip-refresh.ci` PASS 2/2 in QEMU (15.2s / 9.5s) |
| Invalid ISO codes (`EU`/`AP`/`UK`/lowercase/duplicate), multi-source, service list, VPP refusal | functional parse test | `test/parse/geoip-invalid.ci` PASS (`244 geoip-invalid`, 1.7s) |
| Non-vacuity proof (revert-red walk) | mutation / revert-red | Replacing `isToleratedRIRCountryField` with `isAssignedISO3166` in `rir_parse.go` (`parseRIRDataRow`) failed `TestGeoIPSourceParse` (`unrecognized country code ""`), then passed after restore |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None | All requirements, acceptance criteria, tests, and documentation for `spec-firewall-geoip-set` are complete. | - |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/firewall-geoip-set-07c24f72-a2e3-454a-bd90-05a536518ff9.md` |
| `./le spec review check` | clean (exit 0 across all 39 code/test files) |
| Rounds | 2 |
| Reviewer lenses used | spec compliance, security/credential redaction, state-machine/GC recovery, concurrency/scheduling, firewall decoupling, Ze Go style |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| 1 | BLOCKER | `redactRIRFetchError` joined raw unredacted `err` and `rirManifest.Source` persisted raw URL | `rir_fetch.go` `redactRIRFetchError`, `config.go` `identityString`, `rir_store.go` `storeFile` | Wrapped only `redactedErr` in `rirError`; stored/compared SHA-256 `sourceDigest()` in `rirManifest.Source`; added `TestGeoIPCredentialRedaction` |
| 2 | ISSUE | Confirmed manifest corruption left `st.ambiguous=true` wedging recovery; `refreshRIRRegistry` downloaded before reconciling | `rir_store.go` `reconcileRegistry`, `owner.go` `refreshRIRRegistry` | Cleared `st.ambiguous`/`st.pinned` on confirmed on-disk corruption; refused download when unreconciled ambiguous; propagated `reconciledChange`; added `TestGeoIPAmbiguousRefusesDownloadAndRecoversFromCorruptManifest` |
| 3 | ISSUE | `refreshCountryGroupNow` dropped fresh RIR schedule entries on early error return | `owner.go` `refreshCountryGroupNow` | Added `defer o.rearmSchedule()` in `refreshCountryGroupNow` |
| 4 | ISSUE | `updateAddressGroup` 60s timeout starved sequential 5-RIR refreshes | `command.go` `updateAddressGroup`, `owner.go` `refreshCountryGroupNow` | Sized country update budget to `6 * fetchRequestTimeout` with per-RIR `fetchRequestTimeout` |
| 5 | ISSUE | `resolveStoredSource` omitted `system/rir` extra sections for `country` | `datasets.go` `resolveStoredSource` | Extracted `system/rir` from `runningDaemonConfigTree()` and passed to `SourceIdentityFromNodeWithSections` |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/core/policygroup/source_extra_test.go` | Yes | Verified via `git status --short` (`?? internal/core/policygroup/source_extra_test.go`) |
| `internal/plugins/addressgroup/{iso3166,rir_parse,rir_fetch,rir_store,geoip_test}.go` | Yes | Verified via `git status --short` and `test unit pkg ./internal/plugins/addressgroup/...` (2 packages ok) |
| `internal/test/fixture/{register_address_group_geoip,netfilter_fixture_address_group_geoip}.go` | Yes | Verified via `git status --short` and QEMU runs invoking `firewall/geoip-*` and `plugin/geoip-refresh` |
| `test/{parse/geoip-invalid,firewall/geoip-source-destination,firewall/geoip-invert,plugin/geoip-refresh}.ci` | Yes | Promoted via `mv` from `test/draft/`; verified via `git status --short` |
| `website/changes/fragments/firewall-geoip-set.md` | Yes | Verified via `git status --short` and `./le doc ste check` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-3 | Per-side distinct sets, shared within table, separate across tables, IPv4+IPv6 | `TestGeoIPSetNamesPerSide` PASS; QEMU 2x PASS `geoip-source-destination` (3.5s, 6.3s) & `geoip-invert` (9.8s, 7.0s) |
| AC-4 | Interval-level IPv4/IPv6 complement without 500k CIDR blowup | `TestGeoIPInvertLargeIPv6IntervalCount` PASS; QEMU 2x PASS `geoip-invert` |
| AC-5..AC-6 | Partial RIR failure retains last-good data + doctor; hold-back on cold start | `TestGeoIPRefreshKeepsLastGood` PASS; QEMU 2x PASS `geoip-refresh` (15.2s, 9.5s) |
| AC-7..AC-8 | Invalid ISO codes (`XX`/`nl`/`[ NL NL ]`/`EU`/`AP`/`UK`), VPP refusal | `TestGeoIPSourceParse` PASS; promoted `test/parse/geoip-invalid.ci` PASS (1.7s) |
| AC-9..AC-10 | RIR v2/v2.3 parsing, non-power-of-2 IPv4, MD5/caps/`verify-md5 false` | `TestGeoIPSourceParse` & `TestGeoIPMirrorWithoutMD5AndLocalRootNoFollow` PASS; QEMU 2x PASS `geoip-refresh` |
| AC-11..AC-12 | Offline restart, ambiguous/corrupt recovery, `<= 2` gen GC, `os.Root`, clear, nested `show` | `./le test unit pkg path ./internal/plugins/addressgroup/...` exit 0 (2 packages ok, 1.636s) + QEMU 2x PASS `geoip-refresh` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `country [ NL ]` and `source-address @home` -> owner -> firewall nftables | `test/firewall/geoip-source-destination.ci` | Read and executed 2x PASS in QEMU |
| `system rir delegation-source ripencc` mirror-only edit -> `policygroup` seam -> firewall | `TestRegistryMirrorOnlyChange` + `test/plugin/geoip-refresh.ci` | Read and verified PASS in unit + QEMU |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | validated | `docs/architecture/firewall/firewall-domain-group.md` Facts row + `TestGeoIPSourceParse` PASS |
| A-2 | validated | `TestRegistryManifestRestore` & `TestGeoIPAmbiguousRefusesDownloadAndRecoversFromCorruptManifest` PASS using existing SDK RPCs only |
| A-3 | validated | `TestRegistryGCBoundedBelowStateListMax` PASS verifying per-registry `StateList` and `<= 2` generations |
| A-4 | validated | `TestGeoIPInvertLargeIPv6IntervalCount` PASS (4,096 blocks -> `<= 4,097` intervals) + `test/firewall/geoip-invert.ci` PASS 2x in QEMU |
| A-5 | validated | `test/parse/geoip-invalid.ci` seq 9 PASS (`named sets not supported by backend vpp`) |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Guide pages (`firewall.md`, `configuration.md`, `command-reference.md`, `plugins.md`, `route-policy.md`, `migrating-from-vyos.md`) | Updated with `country` syntax, `system rir delegation-source` `file`/`verify-md5`, registration-vs-geolocation note, `EU`/`AP`/`UK` note, and updated firewall source anchors | Yes (`ste check: OK`, `doc check hierarchy` complete) |
| Architecture & feature docs (`address-group-owner.md`, `zefs-format.md`, `firewall/README.md`, `fw-6-firewall-vpp.md`, `table-ownership-and-shutdown-flush.md`, `internal/plugins/addressgroup/README.md`, `features/policy-address-group.md`, `website/changes/fragments/firewall-geoip-set.md`) | Document RIR chunk/manifest keys, `country` source, extra-config-read seam, and superseded `firewall-domain-group.md` stub link | Yes (`ste check: OK`, `doc check hierarchy` complete, 0 drift) |
| `No` categories (API/RPC, wire format, SDK protocol, env var, route metadata) | Grep confirms zero new RPCs, zero SDK protocol changes, zero new env vars, zero route metadata keys | Yes |
