# Spec: address-group-consumers-2-bgp-policy

| Field | Value |
|-------|-------|
| Status | design |
| Scope | config |
| Priority | P3 |
| Subsystem | bgp |
| Release reason | Extends a post-release capability: `policy address-group` reaches the BGP, route-policy, MRT, CoPP and looking-glass address matches. |
| RFC gaps | - |
| Depends | `plan/post-release/features/spec-policy-address-group.md` |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-11 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

<!-- DESIGN and WRITE (up to, not including, the judge) by a ze-work agent of
     session 90d63be0, 2026-12-11. Next: the main session runs ze-design-judge,
     then presents the design. Status stays `design` until Thomas approved. -->

## Task

Two owner rulings of 2026-12-11 (`plan/records/ruling-policy-address-group-everywhere.md`). Thomas (voice-transcribed): "Yes, using a policy statement is a good idea, but it means that we should effectively use it in BGP as well the specification make sure that we are going to reference it from all protocols and other section of the code", read as: every config leaf where an operator writes addresses or prefixes to match accepts `@name`. And, relayed by the main session: a BGP prefix-list entry may name a group, each member becoming an entry with that entry's `ge` and `le`.

The foundation (`plan/post-release/features/spec-policy-address-group.md`) owns the group, the shared member type, the member rule, the per-family resolution and the reference source. This spec makes these consumers use them:

| # | Config path | Shape | What it gains |
|---|-------------|-------|---------------|
| M5 | `control-plane-protection bgp trusted-source` | leaf-list | `@group` |
| M11 | `bgp group * connection remote range` | leaf-list | `@group`; the bus participants read ranges through the one reader instead of skipping what does not parse |
| M12 | `bgp [group [peer]] blackhole prefixes` | leaf-list | `@group` |
| M13 | `policy statement * rule * when prefix <key> { ge le }` | list key | `@group` as a key: each member becomes a condition entry with the key's `ge` and `le` |
| M14 | `policy statement * rule * when next-hop` | leaf-list | `@group` |
| M15 | `policy prefix-list * entry * prefix` | leaf beside `ge`, `le` | `@group`: each member becomes a route-matching entry with the entry's bounds (ruling 2) |
| M16 | `mrt peer-filter` | leaf-list of addresses | `@group`, and a message matches when a member holds its peer address (D-6) |
| M23 | `environment looking-glass next-hop-range <key>` | list key with `name` | `@group` as a key: every member is a range carrying that name |

M23 is a membership match: the looking glass tests each next hop for containment in the ranges to choose the label it shows, so the ruling covers it. It sits in this spec, not the services spec the census proposed, because its reader is in `internal/component/config`, which this spec already changes for M11, and the ranges label BGP next hops.

Behavior that changes for literals too: the leaves that adopt the shared type refuse host bits with the member rule's fix where they masked them before (`blackhole prefixes`, `when next-hop`, `next-hop-range`), and the readers that dropped an entry they could not parse (`dynamicGroupRanges`, MRT `New`) see only refused or resolved members.

## Required Reading

### Architecture Docs
- [ ] `plan/post-release/features/spec-policy-address-group.md` - the foundation
  → Constraint: one type, one resolution; an unknown name is an error, never an empty list; an empty group's meaning is each consumer's rule
- [ ] `ai/doors/system.md`, `ai/doors/bgp-engine.md`, `ai/doors/bgp-plugins.md` - process boundary, gates
  → Constraint: a BGP plugin can run forked: it sees a group only in a delivered `policy` section; `ze_bgp` code may not be imported by always-on code, so the range reader stays in the config component
- [ ] `ai/doors/config-yang.md` - delivery and validation
  → Constraint: the schema walk does not reach `environment` (the looking glass reader's own note), so the M23 refusals run in its registered tree validator
- [ ] `ai/doors/system-plugins.md`, `ai/doors/api-surfaces.md`, `ai/doors/appliance.md` - CoPP, MRT, the looking glass, the config tree's system part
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
- [ ] `internal/component/policy/match_prefix.go` - `CompilePrefixEntries` reads `when prefix` keys with their bounds through `ParsePrefixBounds`
- [ ] `internal/component/policy/match_route.go` - `compileRouteNextHop` parses and masks each next-hop prefix; it ignores its `InstanceResolver`
- [ ] `internal/component/bgp/policychain/match_prefix.go` - `compileBGPPrefixCondition` and `compileBGPNextHopCondition`, the BGP twins, ignore their resolver too
- [ ] `internal/component/bgp/plugins/filter_prefix/config.go` - `parsePrefixLists` reads the policy section; `parseOneEntry` reads one `prefix` with `ge`/`le`
- [ ] `internal/component/bgp/plugins/filter_prefix/condition.go` - `conditionEntries` resolves the named prefix-list through the resolver and parses its entries
- [ ] `internal/component/policy/registry.go` - `collect` stores every non-filter `policy` list as data; `LookupData` answers it
- [ ] `internal/component/bgp/policychain/chain.go` - `registryResolver` answers `LookupData` first, then filter instances
- [ ] `internal/plugins/mrt/component.go` - `New` builds `peerSet` from `PeerFilter` and drops an entry that is not an address
- [ ] `internal/component/config/lg_next_hop_ranges.go` - `ExtractLGNextHopRanges` refuses a non-prefix key, a mapped range, a duplicate range and more than 256 entries; masks host bits; runs as a registered tree validator

**Behavior to preserve:**
- Every literal accepted today with no host bits is accepted with the same meaning; refusal words of the readers above are kept for literals
- A dynamic group with no range is refused as today; GTSM publishes one source per resolved range as today
- A prefix-list's first-match order; a statement's `when prefix` is an any-match of its entries
- MRT state-change records are written for every peer whatever `peer-filter` holds

**Behavior to change:**
- Each leaf above takes the shared type and accepts `@group`
- `dynamicGroupRanges` reads through `config.BGPRemoteRanges`; MRT refuses rather than drops
- Host bits are refused with the member rule's fix in `blackhole prefixes`, `when next-hop`, `next-hop-range`, `peer-filter` and `trusted-source`

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Shared type, source, resolution | the foundation spec | `@group` completion, commit judgment, per-family prefixes | Extends nothing; every consumer here calls them |
| Policy registry data and `InstanceResolver` | `policy/registry.go` `collect`, `LookupData`; `policychain/chain.go` `registryResolver` | Gives a compiler any `policy` list by type and name | Extends: the condition compilers and the prefix-list parse fetch a group through it |
| One reader of `range` | `config/bgp_neighbor_sources.go` `BGPRemoteRanges` | Shared by the BGP resolve and CoPP | Extends: takes the groups; replaces the lenient copy in `bus_participants.go` |
| Blackhole rule parse | `blackholecfg` `Parse`, `parseLevel` | One parse for the three deciders | Extends: takes the groups from each caller |
| `ParsePrefixBounds` | `policy/match_prefix.go` | Validates `ge`/`le` against one prefix | Extends: called once per group member |
| LG tree validator | `config/lg_next_hop_ranges.go`; `lg/register.go` | Refuses bad ranges at commit, validate, start, reload | Extends: resolves groups itself, because the reference walk does not reach `environment` |
| `ConfigReads` | `registry.Registration.ConfigReads` | Delivers read roots | Extends: CoPP, filter_community, MRT and the BGP plugin read `policy` (filter_prefix already does) |

## Design documents

The pages are DERIVED: `./le spec design documents spec plan/post-release/features/spec-address-group-consumers-2-bgp-policy.md` (run 2026-12-11).

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "A BGP prefix-list entry may name an address group" | agrees | M15 is this row: each member becomes an entry with the written `ge`/`le`, or its exact length; both families yield entries; the prefix-list stays the route filter and the group stays a list |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Same shape: group names reach the engine only through the registered source |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze always starts. The configuration of one service never" | agrees | A group refusal in CoPP, MRT or the looking glass at start leaves that service off with its doctor code, as any config refusal of theirs |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two rows of 2026-11-26 above hold for the" | agrees | BGP and its filters are essential: an unresolved group in a range, a blackhole list or a filter fails the start as their other refusals do |
| `docs/architecture/core-design.md` | Design decisions | derived | "An incomplete BGP peer definition, an undecodable peer family" | agrees | A dynamic group whose range names an unknown group is a peer definition failure reported for that group |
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
| `docs/architecture/core-design.md` | Design decisions | derived | "When a plugin whose `mandatory` value is `yes` fails" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | derived | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | A group edit reaches a filter as a definition change through the existing notice; no lock changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "A firewall term's `source-address` and `destination-address` are leaf-lists, so" | agrees | Different consumer; the leaf-lists here are edited one member at a time too |
| `docs/architecture/core-design.md` | Design decisions | derived | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "`policy { address-group <name> }` is Ze's one named" | agrees | All eight leaves take the shared type; M23, which the reference walk does not reach, resolves through the same core leaf in its tree validator, with no parser of its own |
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
| `docs/architecture/api/commands.md` | Design decisions | derived | "The pipe wins: a command path names the subject" | agrees | No command is added |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A pipe operation works on the answer of the" | agrees | Different subject |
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
| `docs/architecture/api/commands.md` | Design decisions | derived | "A retired spelling whose word stands for the value" | agrees | Different subject |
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

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Config: a group under `policy`, and a consumer leaf or key holding `@<name>`

### Transformation Path
1. Commit and validate: the reference walk judges every leaf of the shared type through the `policy-address-group` source; `environment` is not walked, so `ExtractLGNextHopRanges` refuses an unknown group itself.
2. Delivery: CoPP, filter_community, MRT and the BGP plugin add `policy` to `ConfigReads`; filter_prefix already reads it.
3. Resolution per consumer, through the core leaf:

| Consumer | Groups reach it through | Mixed families | Empty group | Same prefix twice |
|----------|-------------------------|----------------|-------------|-------------------|
| CoPP `trusted-source` | the delivered `policy` section | both families trusted | trusts nothing more; the neighbor sources still apply | one source |
| `range` | `BGPRemoteRanges` and `BGPNeighborSources` take a group lookup; the BGP resolve, the bus participants and CoPP pass it | both families | a dynamic group with no resolved range is refused, as with no `range` | one range |
| `blackhole prefixes` | `blackholecfg.Parse` takes a group lookup; filter_community (section) and the announce handler (running tree) pass it | both | authorizes nothing more (narrower is the safe side) | one |
| `when prefix @g { ge le }` | `CompilePrefixEntries` takes the compiler's resolver: `resolve(g, "address-group")` | entries of both families; a member whose length the bounds cannot meet is refused naming member, group and statement | the condition matches no route | entries are OR'd; duplicates are harmless |
| `when next-hop` | the resolver, in both compilers | both | matches no route | one |
| prefix-list `prefix @g` | `parsePrefixListEntries` takes a group lookup: the section in the plugin, the resolver in `conditionEntries` | entries of both families, each with the entry's bounds | the entry matches nothing; later entries still decide | first match wins, as today |
| MRT `peer-filter` | the delivered `policy` section | both | a written filter that names no peer records no peer's messages; state records stay | one |
| LG `next-hop-range @g` | the tree validator reads `policy` from the tree it is given | both | labels nothing | two entries reaching one range are refused as today; the 256 bound counts resolved ranges |

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Policy chain ↔ group | `InstanceResolver` over `Registry.LookupData` | Yes, read |
| Engine ↔ forked BGP plugins | the `policy` section over `ConfigReads` | foundation |
| Always-on config ↔ BGP | the range reader stays in `internal/component/config` | Yes, its header |

### Changed-Wire Census

**Search evidence:** scope `internal`, `test`, `docs` (2026-12-11). Terms: `BGPRemoteRanges(`, `BGPNeighborSources(`, `dynamicGroupRanges(`, `blackholecfg.Parse`, `CompilePrefixEntries(`, `compileRouteNextHop`, `compileBGPNextHopCondition`, `parseOneEntry`, `PeerFilter`, `ExtractLGNextHopRanges`. Positive controls: `resolve.go` calling `BGPRemoteRanges` (found), `filter_community/blackhole.go` naming `blackholecfg.Parse` (found). No RPC or plugin message changes; BGP UPDATEs are unchanged in format.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Config `range` holding `@group` | writer | the operator; `test/plugin/bgp-dynamic-range-address-group.ci` | YANG | New |
| Config `range` holding `@group` | reader | `config.BGPRemoteRanges` from `resolve.go`, `BGPNeighborSources` from CoPP, `bus_participants.go` | grep | Changed; `dynamicGroupRanges` replaced by the one reader |
| Config `blackhole prefixes` holding `@group` | writer | the operator | YANG | New |
| Config `blackhole prefixes` holding `@group` | reader | `blackholecfg.Parse` from `filter_community` and `cmd/announce/blackhole_agreement.go` | grep | Changed |
| Config `when prefix`/`when next-hop` holding `@group` | writer | the operator; `test/plugin/policy-statement-address-group.ci` | YANG | New |
| Config `when prefix`/`when next-hop` holding `@group` | reader | `policy.CompilePrefixEntries`, `compileRouteNextHop`, `policychain` twins | read | Changed |
| Config prefix-list `prefix @group` | writer | the operator; `test/plugin/prefix-list-address-group.ci` | YANG | New |
| Config prefix-list `prefix @group` | reader | `filter_prefix` `parsePrefixLists`, `conditionEntries` | read | Changed |
| Config `trusted-source`, `peer-filter`, `next-hop-range` holding `@group` | writer | the operator | YANG | New |
| Config `trusted-source`, `peer-filter`, `next-hop-range` holding `@group` | reader | copp `parseTrustedSources`; mrt `New`; `ExtractLGNextHopRanges` | read | Changed |

### Integration Points
- `policy.InstanceResolver` with type `address-group`
- `config.BGPRemoteRanges`, `config.BGPNeighborSources`, `blackholecfg.Parse` - gain a group lookup argument
- `registry.Registration.ConfigReads` - `policy` on CoPP, filter_community, MRT, the BGP plugin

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
| A-1 | The tree `ResolveBGPTree` reads holds `policy` once the BGP plugin declares it in `ConfigReads` | `ResolveBGPTree` takes a `*config.Tree` | The resolve receives groups another way, through the delivered sections | `TestResolveDynamicGroupRangeFromGroup` | unvalidated |
| A-2 | The route-policy chain (sysrib) passes a resolver to its compilers as the BGP chain does | the compiler signature carries one | The route chain builds one from its registry | read the route chain's compile | unvalidated |
| A-3 | No repository config writes host bits in the leaves that now refuse them | not searched | Each is converted in the same work | grep of `test/`, `docs/`, `etc/` | unvalidated |
| A-4 | A group edit re-delivers `policy` and re-compiles a chain that names it | `bgp:filter-definition-changed` exists for definition edits | A chain keeps a stale expansion until reload | `test/reload/prefix-list-address-group-edit.ci` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A prefix-list group with members longer than `le` | refusal surprises the operator | The refusal names the member, the group, the entry and both fixes (raise `le`, or split the group) |
| R-2 | MRT `peer-filter` naming an empty group read as no filter, recording every peer | a dump holding peers outside the group | A present filter is a filter; AC-8 proves an empty group records none |
| R-3 | A dynamic range widened by a group admits unintended sources | sessions from unexpected addresses | The range is exactly the group's members; `show bgp` lists the resolved ranges |
| R-4 | Host-bit refusals break configs accepted today | commit refused after upgrade | A-3 conversion; the fix line names the masked prefix |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Routes filtered wrongly, a dynamic peer refused or admitted, a blackhole authorized wrongly |
| How is it reverted? | One commit per consumer phase |
| Who else touches this path? | `spec-address-group-consumers-1-forwarding.md` (the source's local names), the foundation |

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
| AC-1 | `customers` = 203.0.113.0/24, 2001:db8:c::/48; prefix-list `pl` entry 10 `prefix @customers le 26` then accept on import; the peer announces 203.0.113.0/25, 203.0.113.0/27, 2001:db8:c::/48, 198.51.100.0/24 | 203.0.113.0/25 and 2001:db8:c::/48 are accepted into the RIB; 203.0.113.0/27 and 198.51.100.0/24 fall through to the next entry or the default | Literal entries keep today's meaning |
| AC-2 | Entry 10 `prefix @customers` with no bounds | Each member matches its exact length only | Routes of other lengths fall through: no bounds means exact |
| AC-3 | Group member 10.0.0.0/24 with entry `prefix @g le 16` | Refused naming `policy prefix-list pl entry 10`, member 10.0.0.0/24 of `g`, fix: raise `le` to at least 24 or move the member to another group | Members the bounds admit |
| AC-4 | Statement rule `when prefix @customers { le 26 }` | Same matches as AC-1 through the statement; the BGP and route chains agree | Literal keys keep today's meaning |
| AC-5 | `when next-hop @transit` with `transit` = 192.0.2.0/28 | A route with next hop 192.0.2.5 matches; one with 192.0.2.17 does not | Literal next-hop prefixes |
| AC-6 | Dynamic group `range [ @branches ]`, `branches` = 10.20.0.0/16, 2001:db8:20::/48 | A session from 10.20.3.4 and one from 2001:db8:20::9 are accepted into the group; CoPP's neighbor set holds both prefixes; GTSM publishes one source per prefix | Literal ranges |
| AC-7 | `range [ @empty ]` with no other range | Refused as a dynamic group with no range, naming the group and the fix | A group with members |
| AC-8 | `mrt peer-filter [ @upstreams ]`, `upstreams` = 192.0.2.0/30; a peer 192.0.2.2 and a peer 198.51.100.1; then `upstreams` emptied | Updates of 192.0.2.2 are recorded, of 198.51.100.1 not; with the empty group no update is recorded while state records stay | An absent `peer-filter` still records every peer |
| AC-9 | `blackhole prefixes [ @victims ]`, `victims` = 198.51.100.0/24 | A BLACKHOLE route for 198.51.100.7/32 from that peer is honored; one for 203.0.113.1/32 is not authorized | Literal prefixes |
| AC-10 | `trusted-source [ @noc ]` with `noc` = 192.0.2.0/24 | The CoPP table accepts TCP 179 from 192.0.2.10 and keeps dropping 198.51.100.10 (not a neighbor) | The neighbor sources CoPP derives |
| AC-11 | `next-hop-range @ix name IX`, `ix` = 192.0.2.0/24, 2001:db8:ff::/64; another entry `192.0.2.0/24 name Other` | The first alone: the looking glass labels next hops in both ranges `IX`; with the second: refused naming both entries and the shared range | Literal ranges; distinct ranges |
| AC-12 | `next-hop-range @missing name X` | Commit, validate and reload refused naming the entry and `missing`; at start the looking glass is reported with its doctor code as for its other config refusals | Defined groups |
| AC-13 | `blackhole prefixes 198.51.100.7/24`, `when next-hop 192.0.2.1/28`, `next-hop-range 192.0.2.1/24` | Each refused with the member rule's fix naming the masked prefix | Canonical prefixes and bare hosts |
| AC-14 | A group member edited while a prefix-list names it | The next import re-evaluation uses the new member set | Unchanged groups recompile nothing |
| AC-15 | `mrt peer-filter not-an-address` (literal) | Refused at commit | Today it is dropped and the filter silently narrows |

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
| `TestPrefixListEntryGroupBounds`, `TestPrefixListEntryGroupUnmeetableBound` (`filter_prefix`) | AC-1 to AC-3 | |
| `TestCompilePrefixEntriesGroup`, `TestRouteNextHopGroup` (`internal/component/policy`); `TestBGPPrefixConditionGroup`, `TestBGPNextHopConditionGroup` (`policychain`) | AC-4, AC-5 | |
| `TestBGPRemoteRangesGroup`, `TestBGPRemoteRangesEmptyGroup` (`internal/component/config`); `TestBusParticipantsUseOneReader` (`bgp/config`) | AC-6, AC-7 | |
| `TestMRTPeerFilterContainment`, `TestMRTPeerFilterEmptyGroup`, `TestMRTPeerFilterRefusesNonAddress` | AC-8, AC-15 | |
| `TestBlackholeGroup` (`blackholecfg`) | AC-9 | |
| `TestTrustedSourceGroup` (`copp`) | AC-10 | |
| `TestLGNextHopRangeGroup`, `TestLGNextHopRangeUnknownGroup`, `TestLGNextHopRangeBoundCountsResolved` | AC-11, AC-12 | |
| `TestHostBitsRefusedInFormerlyMaskedLeaves` | AC-13 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Resolved next-hop ranges | 1-256 | 256 | N/A | 257 |
| `le` for an IPv4 member of length L | L-32 | 32 | L-1 | 33 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `prefix-list-address-group`, `policy-statement-address-group`, `bgp-dynamic-range-address-group`, `blackhole-prefixes-address-group`, `mrt-peer-filter-address-group` | `test/plugin/` | AC-1, AC-4 to AC-9 | |
| `copp-trusted-source-address-group` | `test/firewall/` (needs-linux) | AC-10 | |
| `lg-next-hop-range-address-group`, `bgp-host-bits-refused` | `test/parse/` | AC-11 to AC-13 | |
| `prefix-list-address-group-edit` | `test/reload/` | AC-14 | |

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
- `internal/component/bgp/yang` - `range` and `blackhole prefixes` take the shared member type
- `internal/component/bgp/plugin` - the BGP plugin adds `policy` to its `ConfigReads`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | the eight leaves and keys take the shared type |
| YANG validation constraints | Yes | the shared type |
| YANG custom validators | No | the reference source judges |
| CLI commands/flags | No | none |
| CLI grammar (keyword before value) | N-A | no command |
| Editor autocomplete | Yes | `@` offers groups |
| Functional test for new RPC/API | N-A | no RPC |
| Pipe completeness | N-A | no command |
| Env var registration | No | config only; `next-hop-range` has no env form |
| Doctor check for runtime dependencies | N-A | none |
| Doctor code per problem class | No | refusals at commit; the looking glass keeps its start-time code |
| Prometheus counters/metrics | No | none |
| BGP family surface | N-A | no family |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature? | Yes | the address-group `features/` entry |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md` |
| 3 | CLI command added/changed? | No | - |
| 4 | API/RPC added/changed? | No | - |
| 5 | Plugin added/changed? | No | - |
| 6 | Has a user guide page? | Yes | `docs/guide/bgp-policy.md`, `docs/guide/route-policy.md`, `docs/guide/mrt.md`, `docs/guide/looking-glass.md`, the CoPP guide |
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

Every BGP and route-policy place that matches addresses can name a group with `@name`: a prefix-list entry, a statement's `when prefix` and `when next-hop`, a dynamic group's `range`, the blackhole authorization list, CoPP's trusted sources, MRT's peer filter and the looking glass's next-hop labels. A prefix-list entry or `when prefix` naming a group becomes one entry per member with the bounds written on it, as Thomas ruled. A group holding both families works everywhere. A few of these leaves masked host bits silently; they now refuse them with the exact fix, as the firewall does.

### Before and after

1. Before: forty prefix-list entries, one per customer prefix, each with `le 24`. After: `policy { prefix-list customers-in { entry 10 { prefix @customers; le 24; } } }`.
2. Before: `range [ 10.20.0.0/16 10.21.0.0/16 ]` copied in three dynamic groups. After: `range @branches` in each.
3. Before: `mrt peer-filter [ 192.0.2.1 192.0.2.2 ]`, and a typo `192.0.2.300` silently dropped. After: `mrt peer-filter @upstreams` matches any peer inside the group, and the typo is refused.
4. Before: `blackhole prefixes 198.51.100.7/24` stored as 198.51.100.0/24. After: refused, "Fix: delete ... prefixes 198.51.100.7/24, then set ... prefixes 198.51.100.0/24".
5. After: `prefix @customers le 16` with a /24 member: refused naming the member and the fix.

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
| - | none: the rulings, the foundation and exactness answer each question here | - | - |

## Implementation Steps

1. **Phase: Wiring** - `ConfigReads: policy` on CoPP, filter_community, MRT and the BGP plugin; the wiring `.ci` files written failing.
2. **Phase: policy conditions and prefix-lists** (AC-1 to AC-5, AC-14).
3. **Phase: ranges** - the one reader with groups; `dynamicGroupRanges` deleted (AC-6, AC-7).
4. **Phase: blackhole, CoPP, MRT** (AC-8 to AC-10, AC-15).
5. **Phase: looking glass** (AC-11, AC-12).
6. **Phase: host bits** - the formerly masking leaves; repository configs converted (AC-13).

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
| Fail-open | An empty group never widens: no range, no authorization, no recording |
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
| Containment for MRT | exact addresses only | D-6: a group holds prefixes |
| LG in scope | display-only exemption | It is a containment match |
| Empty group never widens | read as no filter | Fail-safe and exact |

## Known Limitations
- A URL-fed group (`spec-firewall-remote-group.md`) is refused by these consumers until that spec's seam carries refreshed members.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present
- [ ] No code snippets
- [ ] Subsystems changed names directories, not files
- [ ] AC-N rows carry testable assertions

### Goal Gates (MUST pass)
- [ ] AC-1..AC-15 all demonstrated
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
