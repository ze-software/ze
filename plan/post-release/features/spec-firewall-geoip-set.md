# Spec: firewall-geoip-set

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | New registration-country matches are a post-release firewall feature. |
| RFC gaps | - |
| Depends | `plan/post-release/features/spec-firewall-remote-group.md` |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-14 |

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
- [ ] `internal/component/firewall/model.go` `MatchInSet` - `ProvidedType` marks a set another owner supplies.
- [ ] `internal/component/firewall/config.go` `parseFromBlock`, `irrSetMatch`, `domainSetMatch`, `DomainGroupSetNames`, `providedV6Twin`, `expandProvidedTermV6` - IRR and domain owners supply IPv4 and IPv6 sets; each set name comes from one exported function both sides call; `providedV6Twin` is a hand list of owner prefixes.
- [ ] `internal/component/firewall/validate.go` `validateMatch` - accepts a provided set by its `ProvidedType`.
- [ ] No country, GeoIP or MMDB code exists under `internal/` (grep for `geoip`, `maxmind`).

**Behavior to preserve:** IRR and domain groups.

**Behavior to change:** add a country source to policy groups.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Current DNS provider | `internal/component/firewall/config.go` `domainSetMatch` and `providedV6Twin` | Supplies sets by family | Replaced by remote-group before this work. No country-specific branch goes in the firewall. |
| Policy groups | Foundation, typed registry and member sources | Resolves a name and enforces one source | Register country membership and its source identity. |
| Address-group owner | Remote-group, steps 3 through 14 | Publishes and follows versioned datasets | Extend its fetch, retry, storage, notice and doctor paths. Keep separate accepted inputs for the five registries. |
| State storage | `pkg/plugin/sdk/sdk_state.go` `StateGet`, `StatePut`, `internal/component/plugin/server/dispatch_state.go` `opStatePut`, `statestore.RegisterPluginKeys` | The server writes before the SDK checks cancellation again in `stateCall`. | Give only the owner raw input grants. Confirm the manifest before releasing either generation. |
| Candidate delivery | Foundation `ConfigReads` and `joinConfigReads` | Delivers additional config roots without ownership | Deliver system registry settings to the firewall alongside policy, even on a system-only edit. |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Keep existing plugin failure handling" | agrees | Group validation changes neither plugin selection nor the outcome of startup failures. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Each plugin registers its own implied entry" | agrees | Superseded on 2026-12-14. Group resolution requires no additional plugin registration for failure handling. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | shared policy and firewall contracts | "All firewall tables referencing a dynamic policy group" | agrees | Country data is stored membership. It does not own or partition a learned group. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | shared policy and firewall contracts | "Refresh the shared expiry of a learned address" | agrees | This consumer does not insert learned addresses. Looking up a group never refreshes a learned deadline. |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | The shared check rejects inverted placeholders and nobody. Live sources guard empty results before complementing. |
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

## Design: RIR statistics source

1. **What is fetched.** Default to `https://ftp.ripe.net/pub/stats/<rir>/delegated-<rir>-extended-latest` for afrinic, apnic, arin, lacnic and ripencc. Require a companion `.md5` at the same location, including overrides. Accept one digest in either observed syntax, ignoring the filename. Use it only for transfer consistency. For registry mirrors require HTTPS with certificate and host verification, the remote URL restrictions and a 4 KiB checksum limit. Local overrides use the same checksum and size checks on a regular file under an operator-provisioned read-only import directory, rejecting symlinks and path traversal.
2. **Format.** Pipe-separated lines: `registry|cc|type|start|value|date|status|...`. Follow the RIR Statistics Exchange Format §§3.1–3.4 in `standards/rir/short/rir-statistics-exchange-format.md`. Read one version 2 or 2.3 header, validate totals including ASN with one summary per type in any order, ignore comments and accept an optional opaque ID. Only `ipv4` and `ipv6` records with status `allocated` or `assigned` count; `available` and `reserved` are never selected. For IPv4, `value` is an address count that need not be a power of two, so a record becomes the range start to start plus count minus one, converted into an exact cover of aligned prefixes without rounding outwards. For IPv6, `value` is a prefix length. A record it cannot read fails the whole file, never a shorter list.
3. **Building sets.** Only after each registry has a valid input are the five files merged into one map from country code to IPv4 and IPv6 ranges; each country list the config names becomes one interval set per family, named by the forwarding consumer from the group and family (AC-1, AC-2).
4. **Refresh.** The owner refreshes on a timer (default once a day, operator-settable), fetching each RIR independently. A failed fetch retries sooner than the full interval, as the remote-group design does. A refresh swaps set elements atomically.
5. **Last good copy.** Each RIR's last good file is kept in the plugin's persistent state (SDK `StatePut`, never `os.WriteFile`, `ai/doors/system.md`), so a restart with the registries unreachable still has sets.
   Register owner-only keys in `pkg/zefs` and grants with `statestore.RegisterPluginKeys`. Stream each validated input into immutable 256 KiB chunks (at most 256) at `meta/address-group/rir/{registry}/{digest}/{index}` using the SDK. Last, replace one 16 KiB maximum manifest at `meta/address-group/rir-current/{registry}` with location, SHA-256, byte length, chunk count, serial and accepted time. Serialize writers per registry. Never attempt a manifest write until every chunk is confirmed. A definite rejection leaves the previous manifest active. A lost reply or cancellation after dispatch is ambiguous. Pin both generations, suspend publication, collection and further writes for that registry, and report the uncertainty. Drain outstanding writes through a server completion barrier or recover after the old writer has stopped. Read back the manifest and check every referenced chunk. Accept a complete new generation or retain the confirmed previous one. An unrecognized, corrupt or unreadable manifest keeps publication and collection suspended until successful recovery. Recover before startup collection too. Verify length, digest and parser invariants after reassembly. Pin manifests and chunks for readers, backup and staged restore. Collect unreferenced chunks after success and on startup once no reader, writer or restore holds them. Stage and validate all selected inputs before switching on restore. Rollback keeps the old manifests and group pointers. The firewall has no grant for raw input.
6. **Failure reporting.** One RIR failing keeps that RIR's last good data and the others' fresh data; the warning, `ze doctor` and the status command name the RIR, the URL, the age of its data and the fix. A file that fails its checksum or its parse is treated as a failed fetch.
7. **Status.** A status command reports, per RIR, the last successful fetch, the file date, the record count and the last error, from every command surface.
8. **Limit, stated in the guide.** An RIR record gives the country the block is registered to, not where its addresses are used. The operator guide says so, so nobody reads a country set as geolocation.

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point

Validate the codes against an embedded list of assigned two-letter country
codes. Reject duplicates and unknown codes. The shared `invert yes` beside
`country` selects the complement of the union in each family. Derive this
only after validating the complete input. Never invert missing data.

### Transformation Path

1. The address-group owner shares one download per registry across groups.
   Under `system address-group`, a keyed `registry` selects one HTTPS mirror
   or one local file. Read it with the remote fetch size limit. Check the
   registry identifier, record totals, range overflow, prefix lengths and
   checksum before replacing that registry's stored input. Reject partial
   files. Retain the source location with each input to prevent reuse after
   an operator changes the mirror.
   Deliver `system/address-group` as an additional read-only candidate section to the firewall. The shared identity function reads those overrides in registry order on verify, startup, reload and restore. Re-evaluate dependent groups even on a mirror-only diff. A mismatched identity follows the remote missing-data path. Reject stale worker results and keep the previous enforced view on a failed reload.
2. Require at least one selected record across both families before inversion. A valid code with no records alone fails even under inversion. A missing family contributes no members under the shared inversion rule. Build the union and invoke the shared inversion step once for represented families. Preserve raw family metadata for per-group compatibility checks. Apply
   the remote-group bound per family after expansion. Fail the refresh on
   overflow or an unexpectedly empty result. Keep the previous generation.
3. Include codes, inversion and registry locations in the source identity.
   Use the remote-group dataset, pointer, generation and notice sequence.
   Restore the selected inputs with their group. The firewall reads them
   through its ordinary policy group path. No plugin imports the firewall.
4. Extend `show policy address-group` with registry status and expose
   refresh failures through the existing owner diagnostics.

### Changed-Wire Census

**Search evidence:** Searched internal, pkg, cmd, test and docs for `source-country`, `destination-country`, `geoip`, `domainSetMatch`, `parseFromBlock`. Positive control `internal/component/firewall/config.go` `parseFromBlock`. The new fields have no existing carriers.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|---|---|---|---|---|
| `country`, `invert` and registry overrides | writer | operator, `geoip-source-destination.ci`, configuration clients | AC-1, AC-4 | New source, ordinary address match preserved. |
| `country`, `invert` and registry overrides | reader | address-group YANG and source registration in `internal/plugins/addressgroup`, external schema clients | AC-1, AC-4 | New source, ordinary address match preserved. |
| Registry statistics and checksums | writer | five registries, mirror or local fixture | AC-9, AC-10 | External input, reject incomplete changes. |
| Registry statistics and checksums | reader | owner registry parser and integrity check | AC-9, AC-10 | External input, reject incomplete changes. |
| Accepted registry snapshots | writer | owner refresh worker | AC-5, AC-11 | New input keys. The firewall reads the existing dataset format. |
| Accepted registry snapshots | reader | owner restart and backup restore | AC-5, AC-11 | New input keys. The firewall reads the existing dataset format. |
| Registry status rows | writer | owner show provider | AC-12 | Add nested rows under the country group. |
| Registry status rows | reader | CLI, API clients and external automation | AC-12 | Add nested rows under the country group. |

## Risks & Assumptions

A partial download could make an inverted group match most addresses.
AC-6 and AC-10 exercise the failure before inversion. The proposed
registry URLs, checksums and formats must be checked against a dated
fixture for each registry before implementation. No live feed is needed
for a repeatable test.

## Wiring Test (MANDATORY -- NOT deferrable)
| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `country [ NL ]` and `source-address @home` | → | owner publication and firewall read | `test/firewall/geoip-source-destination.ci` (proposed) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | One term with `source-address @home` (NL only) and `destination-address @abroad` (US) | Two distinct sets are matched, the source set holds only NL ranges and the destination set only US ranges, and a packet must satisfy both | Unrelated rules keep their own group matches. |
| AC-2 | The same country list used in two rules | One set per table and family is shared by references to that group | The same name in another table needs a separate set because nftables scopes sets by table. |
| AC-3 | IPv4 and IPv6 | Each family gets its own set, and an `inet` table term gets its IPv6 twin through the forwarding consumer | Each family retains its own prefixes because key widths differ. |
| AC-4 | `country [ NL ]; invert yes` | Matches addresses outside the listed countries. A selection with zero records refuses publication before inversion | Unrelated groups keep their original polarity. |
| AC-5 | One or more RIRs unreachable at refresh | That RIR's last good data stays in force with the other RIRs' fresh data, a warning is logged, and `ze doctor` reports the RIR, its URL, the age of its data and the fix | Previously accepted data for the failed registry stays active to preserve coverage. |
| AC-6 | No RIR data at first start (unreachable and no last good copy) | A live commit referencing unavailable data fails with the update command. At cold start the affected table waits for all five inputs under the remote-group rule; never an empty set that silently matches nothing | Tables with complete data continue to serve. |
| AC-7 | Unknown country code | Verify names the invalid code and lists the accepted uppercase spelling in its fix | Other valid country groups still validate independently. |
| AC-8 | VPP backend | The VPP verifier identifies the unsupported group and suggests switching to the kernel backend | Supported kernel rules continue to work. |
| AC-9 | An RIR file with an IPv4 record whose count is not a power of two, an IPv6 record, and `available` and `reserved` records | The IPv4 record becomes its exact range, the IPv6 record its prefix, and the `available` and `reserved` records add nothing | Records outside the requested countries stay in the input cache for other groups. |
| AC-10 | An RIR file truncated, failing its checksum, or carrying a line the parser cannot read | Treated as a failed fetch: the last good copy stays, never a shorter list | The last complete generation remains active to avoid partial coverage. |
| AC-11 | Restart with the registries unreachable | Sets are built from the persisted last good copies | Lose acknowledgements before and after persistence and assert both generations remain pinned until reconciliation. Corrupt or missing chunks, a crash before the manifest swap and a mirror-only change never expose partial or mismatched data. |
| AC-12 | Status command from every surface | Per RIR: last successful fetch, file date, record count, last error | Other address-group status fields keep their existing meaning. |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestGeoIPSetNamesPerSide` | `internal/component/firewall/config_test.go` | AC-1, AC-2 | |
| `TestGeoIPSourceParse` | plugin package | RIR file parse, AC-7, AC-9, AC-10 | |
| `TestGeoIPRefreshKeepsLastGood` | plugin package | AC-5, AC-11 | |
| `TestRegistryManifestRestore`, `TestRegistryMirrorOnlyChange` | plugin and firewall packages | AC-5, AC-11 including failures, cleanup and rollback | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `geoip-source-destination` | `test/firewall/geoip-source-destination.ci` | AC-1 with a fixture data source | |
| `geoip-refresh` | `test/plugin/geoip-refresh.ci` | AC-5, AC-6 and AC-9 through AC-12 with five local fixtures and a restart. |
| `geoip-invalid` | `test/parse/geoip-invalid.ci` | AC-7, AC-8, two sources and a reference from a service list. |
| `geoip-invert` | `test/firewall/geoip-invert.ci` | AC-2 through AC-4 including adjacent ranges, both families and separate tables. |

## Subsystems changed
- `internal/plugins/addressgroup` - source registration, parser, scheduler, state and commands.
- `internal/component/firewall` - read candidate mirror overrides to compute source identity.
- `pkg/zefs` - bounded registry manifest and chunk keys.
- `test/firewall` - kernel behavior with local data.

## Design presentation

### What changes

The proposed `country` source matches the registration country of an allocation.
It does not establish the location of the person sending a packet.

### Before and after

1. Today the operator must assemble prefixes. With `policy { address-group home { country [ NL BE ]; } }`, the owner keeps the list up to date. A term uses `source-address @home`.
2. With `country [ NL ]; invert yes`, a destination match selects addresses outside those ranges. An unavailable feed never becomes a match for every address.

### Alternatives set aside

A separate country plugin duplicates refresh and storage. Dedicated firewall
keywords would bypass the policy registry. The owner selected RIR data
over an MMDB dependency.

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Country exclusion | `country [ NL BE ]; invert yes;` uses the common group modifier. | Decided 2026-12-12, decisions 10 and 10a |

## Implementation Steps

1. **Wiring**. Register the source, exercise the shared reader and test both address fields.
2. **Data**. Validate inputs, compute both families and implement inversion. Test zero and maximum counts, endpoint overflow and non-power-of-two ranges.
3. **Refresh**. Persist, restore and publish. Verify failures and status. Document registration country and inversion in `docs/guide/firewall.md`.

## VyOS reference

T9332 (merge `1bd023055`, PR #5487): `92c2d6ec5` "fix GeoIP source/destination
nftables set name collision", with smoketest `a9bd2b76e`. AC-1 carries it.

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-12 all demonstrated
- [ ] Targeted tests pass: `./le test unit plugins`, `./le test firewall`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
