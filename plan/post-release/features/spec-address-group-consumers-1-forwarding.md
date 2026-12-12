# Spec: address-group-consumers-1-forwarding

| Field | Value |
|-------|-------|
| Status | design |
| Scope | config |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Extends a post-release capability: `policy address-group` reaches the firewall terms, policy routes and WireGuard peers. |
| RFC gaps | - |
| Depends | `plan/post-release/features/spec-policy-address-group.md` |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-12 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

<!-- DESIGN and WRITE (up to, not including, the judge) by a ze-work agent of
     session 90d63be0, 2026-12-11. Next: the main session runs ze-design-judge,
     then presents the design. Status stays `design` until Thomas approved. -->

## Task

**Revision owed (2026-12-12).** This spec owes a revision against the high-level draft "Revision owed: rulings of 2026-12-11 and 2026-12-12" at the start of `## Task` in `plan/post-release/features/spec-policy-address-group.md` (the sixth to ninth rulings of `plan/records/ruling-policy-address-group-everywhere.md`). What changes here:

- Under the eighth ruling ("All types move"), this spec owns three pieces of work. It removes the firewall's `table <t> set <name>` list. It converts every config, `.ci` test and doc in the repository that uses that list to typed policy groups. And it builds the kernel set in each table that references a group, choosing the set flags from what the group holds.
- Policy routes are a second consumer of firewall sets today. `resolveSetReferences` and `firewallSetCatalog` (`internal/plugins/policyroute/sets.go`) resolve a rule's `@name` against every firewall table's sets, and refuse a name that two tables declare. `referencedSets` (`translate.go`) then copies the resolved set into the `ze_pr` table. After the ruling they resolve through the policy registry instead, and that ambiguity refusal goes.
- Choice C-1 of the foundation (`@x` naming both a set and a group) is moot, and with it this spec's firewall local-name provider.
- AC-6 is fixed against the third ruling: a drop term naming an empty group is refused. Under the sixth and seventh rulings, a drop term naming `[ none ]` or a group holding `none` is accepted and drops nothing.
- Group members are written `cidr [ ... ]` and `dns [ ... ]`.
- The spec owes `agrees` rows for the 2026-12-11 rows on the literal `[ none ]` and on the superseded `none` clause, and for the two 2026-12-12 rows of `docs/architecture/config/yang-config-design.md`.

The text below predates these rulings.

Thomas ruled on 2026-12-11 (voice-transcribed, `plan/records/ruling-policy-address-group-everywhere.md`): "Yes, using a policy statement is a good idea, but it means that we should effectively use it in BGP as well the specification make sure that we are going to reference it from all protocols and other section of the code". The confirmed reading: `policy { address-group <name> }` is Ze's one named address list, and every config leaf where an operator writes addresses or prefixes to match accepts `@name`.

The foundation (`plan/post-release/features/spec-policy-address-group.md`) owns the group, the shared member type in the core types module, the one member rule and the per-family resolution in `internal/core/addressgroup`, and the `policy-address-group` reference source. This spec makes the forwarding consumers use them:

| # | Config path | What it gains |
|---|-------------|---------------|
| M1, M2 | `firewall table * chain * term * from source-address` / `destination-address` | `@group` beside literals and other groups; a group lowers to a named interval set per table and family, so the 128-member and one-family limits of a literal list do not apply to it |
| M1/M2 reader | the container plugin's port-blocked doctor check (`acceptOf`) | judges a group's prefixes instead of skipping every `@` member |
| M3, M4 | `policy route * rule * from source-address` / `destination-address` | `@group` as well as today's `@set` of a firewall table |
| M20 | `interface wireguard * peer * allowed-ips` | `@group` members; one prefix reached by two peers of one interface is refused |

Not consumers here, each with its reason (census decisions):

| Item | Decision | Why |
|------|----------|-----|
| M24 `firewall table * set * element` | Not a consumer: an element never names a group | A term names the group directly and the firewall lowers it to its own set (D-7). A set is a kernel object of one table with flags (interval, timeout, dynamic) a group does not carry; letting an element name a group would give one group two lowerings |
| The other parsers that refuse host bits, handed over by the foundation's census | `internal/component/firewall/model.go` set element: keeps its words and takes the core rule's verdict for its prefix and host forms (its range form stays its own). `internal/plugins/container/network/verify.go` network `prefix`, `internal/plugins/firewall/nft/lower_linux.go` `parseIntervalElement`, `internal/component/bgp/policychain/external_intents.go` NLRI, `internal/le/interoplab/rsvpte/zenode.go` lab route: not address members and not consumers | A network definition, a backend's lowering defence, an originated NLRI and a lab fixture are not members of an address match: a bare host standing for its /32 means nothing there |
| Service `allow-from`/`deny-from` and WireGuard source lists | Owned by `plan/post-release/features/spec-service-source-access-lists.md` | Not duplicated |
| `plan/post-release/features/spec-firewall-dynamic-address-group.md` | No overlap | It inserts packet sources into a table set at run time; it neither defines nor reads a policy group |

The foundation's Choice C-1 (what `@x` means in a term when table set `x` and group `x` both exist) is decided there. This spec implements it; its ACs are written for the recommended answer (a), refuse the commit naming both.

## Required Reading

### Architecture Docs
- [ ] `plan/post-release/features/spec-policy-address-group.md` - the foundation, its Design presentation and C-1
  → Constraint: a consumer uses the shared member type and the core resolution; it writes no `@name` parser of its own
  → Constraint: resolution answers an error for an unknown name, never an empty list; an empty group is a defined empty list whose meaning is each consumer's rule (its AC-10)
  → Constraint: the shared type refuses host bits at commit (its AC-5), so a leaf that adopts it refuses what it may have masked before
- [ ] `ai/doors/system.md` - process boundary, registration over enumeration
  → Constraint: a forked plugin sees a group only in the `policy` section it declares in `ConfigReads`; a call into the policy component from a plugin answers nothing when it runs forked
- [ ] `ai/doors/forwarding.md` - firewall producers, exact or refuse
  → Constraint: "Exact or refuse, at verify": a backend that cannot lower a group set refuses the commit; no approximation
  → Constraint: "The firewall table registry is process-local"; the firewall's sets for a group are built by the firewall component itself, not registered by another producer
- [ ] `ai/doors/system-plugins.md` - container and policy-route plugins
  → Constraint: "A leaf-list read as one value" and silent skips are the recurring trap; `acceptOf` skips `@` members today
- [ ] `ai/doors/core.md` - core-leaf registry shape
  → Constraint: "Never import upward. Where core needs something a component owns, the component registers into core": the local-name providers register into `internal/core/addressgroup`
- [ ] `docs/architecture/core-design.md`, section 14b and Design decisions
  → Decision: a term's address leaves are leaf-lists edited one member at a time (row 2026-12-04); a group is one more member
  → Constraint: the essential services hold the boot: a firewall config the parse refuses fails the start, so an unresolved group in a term fails it the same way
- [ ] `docs/architecture/config/yang-config-design.md`, Design decisions
  → Decision: row 2026-12-11, the one named list, gained by one shared type carrying the group reference; no consumer resolves `@name` with code of its own

**Key insights:**
- The firewall already materialises a global named list per table and per family: domain groups (`DomainGroupSetNames`, `expandProvidedTermV6`, the domain plugin's `buildTables`). A policy group is static config, so the firewall builds its sets itself at parse time; no second owner and no held-back table are involved.
- `@x` in a firewall term and in a policy route already names a table set. The shared type's source must also accept those names, so the owner of a local meaning registers its names into the core leaf, and the one source answers both (C-1).
- `acceptOf`, and `allowed-ips` read as raw strings, are the two places where a `@` member today passes unread.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/firewall/config.go` - `parseFromBlock` reads `source-address`/`destination-address` with `configvalue.LeafList`; `parseAddressMatch` makes a lone `@name` a `MatchInSet` of the same table and hands any other list to `ParseAddressList`; `domainSetMatch`, `DomainGroupSetNames`, `providedV6Twin`, `expandProvidedTermV6` give a domain-group term an IPv6 twin; `ParseFirewallConfig` reads only the `firewall` section
- [ ] `internal/component/firewall/address_list.go` - `ParseAddressList`: no member, more than 128 members, `@` beside members, not an address, a zone, mixed families, host bits, a covered member, each refused with a fix
- [ ] `internal/component/firewall/validate.go` - `validateAddressList` refuses a literal list of the wrong family for an `ip` or `ip6` table; `validateSetFamilyCompat` does the same for a set match
- [ ] `internal/component/firewall/registry.go` - `mergeSameNameTables` merges every owner's tables by name; `dropTablesMissingAProvidedSet` holds back a table whose term names a provided set nobody registered
- [ ] `internal/component/firewall/plugins/domain/sets.go` - `buildGroupSets` declares both families' sets of a group, empty ones included; `buildTables` puts them in each table that names the group, once per table
- [ ] `internal/plugins/policyroute/sets.go` - `parsePolicySections` reads `policy/route` and the `firewall` read root; `resolveSetReferences` resolves `@name` to the one firewall table set of that name and refuses none, several, or a wrong set type
- [ ] `internal/plugins/policyroute/config.go` - `parsePolicyMatch` keeps each address leaf as one string
- [ ] `internal/plugins/policyroute/translate.go` - `referencedSets` copies each resolved set into `ze_pr`; `parseAddressMatch` turns `@name` into a `MatchInSet` and any other value into one prefix
- [ ] `internal/plugins/container/network/policy.go` - `acceptOf` keeps the destination members that parse as a prefix and skips `@` members without a word
- [ ] `internal/component/iface/config.go` - `parseWireguardPeer` stores `allowed-ips` as the raw strings of the leaf-list

**Behavior to preserve:**
- Every literal-list refusal of `ParseAddressList` keeps its words, fix and order (`TestParseAddressListRefusals`, `test/parse/firewall-prefix-host-bits-rejected.ci`, `test/parse/firewall-address-list-rejected.ci`)
- A lone `@x` naming a set of the same table, with no group `x`, behaves as today; a policy route `@x` naming one firewall table set, with no group `x`, behaves as today
- Domain groups, IRR sets and contributed tables are unchanged
- A WireGuard peer written with literal prefixes programs the same allowed IPs; `ze init` and `ze interface scan --config` emit discovered kernel prefixes as today (`EmitConfig` reads kernel state, so no `@name` reaches it)

**Behavior to change:**
- The four address leaves of M1 to M4 and `allowed-ips` take the shared member type and accept `@group`
- A firewall term or policy route naming a group is lowered to named sets; `acceptOf` judges group prefixes
- `@x` naming both a table set and a group is refused (C-1 (a))
- `allowed-ips` with host bits (`10.0.0.1/24`) is refused with the fix, where the pattern accepted it before; one prefix on two peers of one interface is refused (today the kernel silently moves it to the last peer programmed)

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Shared member type and `policy-address-group` source | foundation spec; `internal/component/config/yang/reference_source.go` `RegisterReferenceSource` | Completion and commit judgment of `@group` and literals for any leaf of the type | Extends: owners of a local `@` meaning register their names into the core leaf, and the source offers, accepts and disambiguates them |
| Per-family resolution | foundation, `internal/core/addressgroup` | A member list resolves to IPv4 and IPv6 prefixes in written order | Extends nothing; every consumer here calls it |
| Domain-group lowering | `firewall/config.go` `DomainGroupSetNames`, `expandProvidedTermV6`; `plugins/domain/sets.go` | A global list becomes one set per table and family and an IPv6 twin term | Extends its shape: a policy group lowers the same way, built by the firewall's own parse because the members are static config |
| Literal address list | `firewall/address_list.go` `ParseAddressList` | Anonymous interval set, 128 members, one family | Kept for literal-only lists; a list naming a group lowers to named sets instead |
| Table-local `@set` | `ze-firewall-conf.yang` `typedef ip-prefix`; `parseAddressMatch` | `@name` names a set of the same table | Kept; its names become local names the shared source accepts |
| Policy-route set copy | `policyroute/sets.go` `resolveSetReferences`; `translate.go` `referencedSets` | Copies a firewall table set into `ze_pr` | Extends: a group's per-family sets are copied the same way |
| `ConfigReads` delivery | `registry.Registration.ConfigReads`; `plugin/server/startup.go` `joinConfigReads` | Delivers a read root at Stage 2, commit and SIGHUP | Extends: firewall, policy route, container and iface declare `policy` |
| WireGuard peer apply | `iface/config_apply.go` equality, `config_apply_held.go` `wireguardAllowedIPsHeld`, the netlink and vpp backends | Read `AllowedIPs` as CIDR strings | Does not change: resolution happens in the parse, so every reader sees prefixes |

## Design documents

The pages are DERIVED: `./le spec design documents spec plan/post-release/features/spec-address-group-consumers-1-forwarding.md` (run 2026-12-11).

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/policy` | "`policy { address-group <name> }` is Ze's one named" | agrees | The four match leaves and `allowed-ips` take the shared type; group names reach them only through the `policy-address-group` source, and the local table-set names through a registry that source reads, so no consumer resolves `@name` with code of its own |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The allow and deny source lists of a service" | agrees | Different subject: no service source list is touched; those are `spec-service-source-access-lists.md`'s |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "WireGuard, whose socket the kernel holds, offers the same" | agrees | Different subject: `allowed-ips` is cryptokey routing written by the interface module today, not the source list that ruling places under the firewall |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The settings a client gives feature X (the BFD" | agrees | No leaf defines a group; each consumer leaf names one, and the group stays the policy module's |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "we should use/store the hash of the yang we" | agrees | Different subject; the changed YANG regenerates as any |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A fresh download generates the built-in YANG cache on" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The interactive CLI and config editor follow shell key" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them together" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A session editor (SSH, attached console) offers adoption when" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The adoption offer is by identity (account and origin)" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Adopting requires the `config set` permission, the one typing" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Only the sessions of the same user and the" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The config editor's session verbs are verb first" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "A firewall term's `source-address` and `destination-address` are leaf-lists, so" | agrees | The leaves stay leaf-lists; a group is one more member, added and removed one at a time |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "The two rows of 2026-11-26 above hold for the" | agrees | A term naming an unknown group is a firewall config refusal: it fails the start as the parse's other refusals do, and refuses commit, reload and validate |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | A group's sets are ordinary named interval sets; the VPP firewall verifier judges them as it judges a table set, and refuses what it cannot lower |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "A commit fails when it configures a feature that" | agrees | A group programs nothing itself; the firewall and WireGuard keep their data-plane declarations |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "A configuration that holds such a mismatch is refused" | agrees | Different subject; every refusal here is the same at commit, reload, start and validate |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "A BGP prefix-list entry may name an address group" | agrees | Different consumer (`spec-address-group-consumers-2-bgp-policy.md`); the per-family resolution used here is the same |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Same shape: names reach the config engine only through a registered reference source; the local table-set names reach the source by registration, never by a list in the engine |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every data-plane selector names the plane it programs, `kernel`" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | derived | "BGP egress next-hop rewriting belongs exclusively in the export" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | derived | "Egress export chains configure next-hop rewriting through one underlying" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | derived | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | derived | "Within an export chain, explicit next-hop sets (`self`, `unchanged`" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | derived | "Explicit next-hop addresses in" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | derived | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every automatic filter-chain member Ze inserts" | agrees | Different subject; nothing is inserted |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze always starts. The configuration of one service never" | agrees | The firewall and the interfaces are essential services (row below it); the container check is a doctor finding and stops nothing |
| `docs/architecture/core-design.md` | Design decisions | derived | "The rule of 2026-11-23 above, that a configuration which" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | derived | "When a plugin whose `mandatory` value is `yes` fails" | agrees | Different subject; no plugin's mandatory value changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | derived | "An incomplete BGP peer definition, an undecodable peer family" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | derived | "An accepted configuration commit retries every BGP neighbour whose" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | derived | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | Different subject |
| `docs/architecture/core-design.md` | 14b. Firewall and Traffic Control | `internal/component/firewall` | "The firewall configuration parser refuses a literal `source-address` or" | agrees | The literal rule stays; a group's members are judged by the same core rule when the group is committed |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/policy` | "The short form at the edge of the tree is a screen display only" | agrees | Different subject; `@group` prints as any member |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/policy` | "A list the printer groups into one multi-entry block" | agrees | Different subject |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/policy` | "A validation hint whose line is the line that opens" | agrees | Different subject |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/policy` | "A deactivated list entry never shares its key with another" | agrees | Different subject; no list keyed by a group is added here |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/policy` | "`ze config edit -f` refuses a config name the folder's" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The pipe wins: a command path names the subject" | agrees | No command is added; a group's sets show under `show firewall` as any set |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A pipe operation works on the answer of the" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | derived | "When BGP graceful restart is enabled, reserve storage for" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | derived | "renders its scalar key-value block above" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`show bgp peer` and `show bgp family` are retired" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP" | agrees | Different subject; a WireGuard peer's prefixes change through config and commit |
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
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Every engine operation names the message it carries or" | agrees | No engine operation is added; the groups arrive as a config section |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Different subject |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "At boot, a plugin that only an optional dependency" | agrees | Reading `policy` is a read root, which loads no plugin |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Different subject |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "With no daemon running, a command that parses a" | agrees | Offline validation of a group reference runs in the reference walk and the in-process verifiers; no program is started for it |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "`ze init` claims every discovered device by default, including" | agrees | Different subject; `ze init` emits discovered kernel prefixes, never a group |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "`ze init --confirm` takes only an explicit answer" | agrees | Different subject |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP" | agrees | Different subject |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/iface` | "A reload that changes the certificate a serving hub's" | agrees | Different subject |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/iface` | "An authorized operator can commit the first or a later version" | agrees | Different subject |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze refuses to run VPP unmanaged. When VPP is" | agrees | Different subject; WireGuard on VPP receives resolved prefixes like any |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "or by starting the binary directly" | agrees | Different subject |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "forwarding continued, and Ze reconnects and can read the state it configured" | agrees | Different subject |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "When VPP could have crashed or stopped forwarding, Ze" | agrees | Different subject |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "One timer: the alive test and the loss declaration" | agrees | Different subject |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "As soon as a loss is declared, Ze makes" | agrees | Different subject |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Inside the single timer Ze reconnects to the same pidfd-proven process" | agrees | Different subject |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Blackholing during the restart is accepted. Routes are withdrawn" | agrees | Different subject |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "systemd configuration: Ze cannot be sure that an OS" | agrees | Different subject |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Two limits. The alive test and the loss declaration" | agrees | Different subject |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Form (1) adopts on the presence of data" | agrees | Different subject |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "A recovery deadline and a crash-loop limit (N restarts" | agrees | Different subject |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "After a withdrawal Ze keeps retrying recovery with a" | agrees | Different subject |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "The VPP loss itself triggers no withdrawal: no VPP-backed" | agrees | Different subject |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "A process on VPP's API socket whose pidfd does" | agrees | Different subject |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "On the appliance the image build places the built VPP bundle" | agrees | Different subject |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze starts only its own VPP, the one installed" | agrees | Different subject |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Every Ze patch is ported to VPP version 26" | agrees | Different subject |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Every appliance image carries Ze's VPP, test images included" | agrees | Different subject |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "nFPM stays the tool that assembles the package" | agrees | Different subject |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "VPP is post-release. The first release ships the Linux" | agrees | No VPP work holds anything here; the VPP backends receive resolved prefixes and sets as they receive literal ones |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/iface` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an" | agrees | Different subject |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/iface` | "A condition-flip rebuild of a direct row (`refeed-local`) is" | agrees | Different subject |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Config: `policy address-group <name> address <member>`, and a consumer leaf holding `@<name>`, from a file, the editor or an API config session

### Transformation Path
1. Write path and commit: the leaf's shared type sends every value to the `policy-address-group` source with the leaf's position. The source accepts a literal by the member rule, `@x` naming a group, and `@x` naming a local name a registered provider answers for that position (a set of the same firewall table; a firewall table set for a policy route). It refuses `@x` that is both, naming the group and the set (C-1 (a)), and `@x` that is neither.
2. Delivery: the firewall component, the policy-route plugin, the container plugin and the iface component declare `ConfigReads: policy`, so the groups reach them at Stage 2 and at each commit or SIGHUP that changes `policy`, in process and forked.
3. Firewall parse: `ParseFirewallConfig` takes the delivered groups beside the firewall section. A leaf whose members are literals only keeps today's path. A leaf naming a group resolves through the core leaf to per-family prefixes in written order (literals and groups) and lowers to one named interval set per family in that table: named for the group when the leaf is that one group (shared by every term of the table naming it), otherwise named for the term's leaf. Covered members collapse inside the set (same membership). In an `inet` table a leaf holding both families makes the term an IPv4 term and an IPv6 twin, as domain groups do; in an `ip` or `ip6` table only the table's family is taken. The sets are declared in the parsed table itself, so `dropTablesMissingAProvidedSet` never sees them as provided sets.
4. Policy route: a group reference resolves in the plugin through the core leaf; its per-family sets are copied into `ze_pr` and the rule gets one term per family the group holds.
5. Container check: `acceptOf` resolves `@group` members to prefixes and judges them; a table `@set` stays unjudged.
6. WireGuard: `parseWireguardPeer` resolves `allowed-ips` through the core leaf into prefix strings, so the backends, the apply equality and `show mtu` see prefixes; the interface verify refuses one prefix on two peers of the interface.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config engine ↔ policy component | the `policy-address-group` source; local names from the core leaf's provider registry | Source read; registry is new |
| Firewall / policy route ↔ core leaf | provider registration from `init()`; resolution calls | Placement (`ai/doors/core.md`) |
| Engine ↔ forked policy-route and container plugins | the `policy` section over `ConfigReads` | `joinConfigReads` read by the foundation |

### Changed-Wire Census

**Search evidence:** scope `internal`, `test`, `docs/guide`, `docs/architecture` (2026-12-11). Terms: `source-address`, `destination-address`, `allowed-ips`, `ParseFirewallConfig(`, `acceptOf`, `AllowedIPs`. Positive controls: `firewall/config.go` `parseFromBlock` (reader, found), `policyroute/sets.go` `firewallSetCatalog` (reader of the firewall section, found). Callers of `ParseFirewallConfig`: `firewall/engine.go`, `firewall/register_contribution.go`, `firewall/doctor_overlap.go`, `policyroute/sets.go`. Readers of `AllowedIPs`: `iface/config_apply.go`, `iface/config_apply_held.go`, `plugins/iface/netlink/wireguard_linux.go`, `plugins/iface/vpp/wireguard.go`, `mtu/cmd/run.go`, `iface/emit.go` (discovered state). No RPC changes; the nft and VPP rulesets gain sets of the existing kind.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Config leaf `firewall ... term ... from source-address`/`destination-address` holding `@group` | writer | the operator; `test/parse/firewall-address-group-*.ci` | YANG typedef `ip-prefix` | New member kind; literal and `@set` forms preserved |
| Config leaf `firewall ... term ... from source-address`/`destination-address` holding `@group` | reader | `firewall/config.go` `parseAddressMatch` via `ParseFirewallConfig` from `engine.go`; `doctor_overlap.go`; `register_contribution.go` (a contributed section carries no group and keeps `@` as a table set); `policyroute/sets.go` `firewallSetCatalog`, which parses the whole firewall section to list declared sets and so must pass the groups it reads, or a term naming a group would refuse every policy route that names a set; container `acceptOf` | grep of `ParseFirewallConfig(` | Changed: engine, doctor and the policy-route catalog get the groups (`TestFirewallSetCatalogWithGroupTerm`: a firewall term naming `@noc` beside a literal does not refuse a policy route naming a table set); contribution preserved |
| nft ruleset sets for a group | writer | the kernel and VPP firewall backends applying the parsed tables | `registry.go` `mergeSameNameTables` read | New sets of the existing named interval kind |
| nft ruleset sets for a group | reader | the kernel; `show firewall`; the firewall overlap doctor check | `registry.go` read | Preserve: no reader changes shape |
| Config leaf `policy route ... from source-address`/`destination-address` holding `@group` | writer | the operator; `test/parse/policy-route-address-group.ci` | YANG leaf read by grep | New |
| Config leaf `policy route ... from source-address`/`destination-address` holding `@group` | reader | `policyroute/sets.go` `resolveSetReferences`; `translate.go` `parseAddressMatch` | read | Changed |
| Config leaf `interface wireguard ... peer ... allowed-ips` holding `@group` | writer | the operator; `test/parse/wireguard-allowed-ips-group.ci` | YANG leaf-list read by grep | New |
| Config leaf `interface wireguard ... peer ... allowed-ips` holding `@group` | reader | `iface/config.go` `parseWireguardPeer`, then every `AllowedIPs` reader listed above | read | Changed at the parse only; downstream preserved |

### Integration Points
- `addressgroup` local-name provider registry (new, core leaf) - firewall and policy route register from `init()`
- `policy-address-group` source - reads the providers for the leaf's position
- `registry.Registration.ConfigReads` - `policy` added on four registrations
- `firewall.ParseFirewallConfig` - takes the delivered groups

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers | Yes | Groups reach consumers only as config |
| No unintended coupling | Yes | Firewall and policy route register into core; neither imports the policy component |
| No duplicated functionality | Yes | Lowering reuses the domain-group shape; resolution is the core leaf's |
| Zero-copy preserved where applicable | Yes | Resolution runs per commit; no per-packet work |
| Registration over hardcoding, outbound | Yes | Local names are registered by their owners |
| Registration over hardcoding, inbound | Yes | Searched: the reference source, `parseAddressMatch`, `resolveSetReferences`, `acceptOf`; none gains a name list; the source reads the provider registry |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The reference walk hands the source the leaf's position, so a provider can find the term's table | `ReferenceSource` takes `root` and `at []string` | Local names cannot be scoped to a table; the source then accepts any table's set and the firewall verifier keeps the table check | `TestLocalNamesScopedToTable` | partly read |
| A-2 | A commit that changes only `policy` re-verifies and re-applies every consumer that reads it | `ConfigReads` delivery at commit, `joinConfigReads` | A group edit would not reach a running firewall; the delivery would need the reload participants widened | `test/reload/firewall-address-group-edit.ci` | unvalidated |
| A-3 | The VPP firewall backend lowers a named interval address set of a table as it lowers an operator set | the VPP verifier judges sets | A term naming a group is refused on VPP at commit; permitted by exact or refuse | VPP verifier unit test | unvalidated |
| A-4 | The kernel moves an allowed IP to the last peer that claims it, so two peers with one prefix lose it silently today | WireGuard cryptokey routing keeps one peer per prefix | The refusal is still correct: the configuration is ambiguous | `TestWireguardPrefixOnTwoPeersRefused`; netlink integration test | unvalidated |
| A-5 | No repository config writes `allowed-ips` with host bits | not searched | Each found is converted in the same work | grep of `test/`, `docs/`, `etc/` at implementation | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A generated set name collides with an operator set | a duplicate set at apply | Generated names use a prefix the firewall reserves; an operator set taking it is refused with a rename fix |
| R-2 | A twin term changes counters or order the operator reads | `show firewall` output | The twin follows the domain-group naming, right after its term; documented in the firewall guide |
| R-3 | Both address leaves name groups whose families do not meet, so no term can match | an empty ruleset term | Refused at commit naming both leaves |
| R-4 | A forked policy-route plugin resolves against a stale `policy` | a rule naming a deleted group | Reference walk refuses the deletion while the rule names it (foundation AC-6) |
| R-5 | `acceptOf` still silently skips a table `@set` | doctor finding missing | Documented in the check's description as today; groups are judged |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A firewall table refused or a term lowered wrongly; a WireGuard peer losing a prefix |
| How is it reverted? | Each phase is its own commit |
| Who else touches this path? | `spec-service-source-access-lists.md` (WireGuard source table), `spec-firewall-remote-group.md` (URL-fed groups) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A config with a term `source-address @noc` through `ze config validate` | → | the shared source, `ParseFirewallConfig` with groups | `test/parse/firewall-address-group-term.ci` |
| The same config started in the daemon | → | the firewall engine applying the group sets | `test/firewall/address-group-sets.ci` (needs-linux) |
| A term `@x` where table set `x` and group `x` exist | → | the source's disambiguation | `test/parse/firewall-address-group-ambiguous.ci` |
| A policy route `source-address @noc` | → | `resolveSetReferences`, `translate` | `test/firewall/policy-route-address-group.ci` (needs-linux) |
| A WireGuard peer `allowed-ips [ @branch ]` | → | `parseWireguardPeer` resolution | `test/parse/wireguard-allowed-ips-group.ci` |
| A published container port behind a drop chain whose accept term names `@containers` | → | `acceptOf` | `test/container/port-blocked-address-group.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Group `noc` = 198.51.100.0/24, 2001:db8:100::/48, 192.0.2.7; an `inet` table term `source-address @noc then accept` | Commit accepted; the kernel table holds an IPv4 set with 198.51.100.0/24 and 192.0.2.7/32 and an IPv6 set with 2001:db8:100::/48; the term and its IPv6 twin match on them; a packet from 192.0.2.7 is accepted | Literal-only terms keep their anonymous set: their lowering is unchanged |
| AC-2 | A term `source-address [ @noc 203.0.113.0/24 ]`, and one with 300 members through two groups | Both accepted; the members of each family form one set of that term's leaf; no 128-member refusal | The literal-only list keeps its 128-member cap and its fix |
| AC-3 | Table `t` declares set `x`; group `x` exists; a term of `t` names `@x` | Commit and `ze config validate` refused naming `firewall table t set x` and `policy address-group x`, fix: rename one of them | `@x` naming only a set of `t` keeps today's meaning; `@x` naming only a group resolves to it |
| AC-4 | Tab after `@` in a term of table `t` | Offers the sets of `t` and every group | Sets of other tables are not offered: a set is table-local |
| AC-5 | Group `mixed` (IPv4 and IPv6) named in a table of family `ip`; group `v6only` named there | `mixed` lowers its IPv4 members only; `v6only` is refused: no member of family `ip`, fix: name the term from a table of family `ip6` or `inet`, or add IPv4 members | IPv6 members in an `ip` table: no packet of that family reaches the table, so taking only IPv4 is exact |
| AC-6 | Group `empty` with no address, named by a drop term | Accepted; the term names an empty set and matches no packet | An empty group exists (foundation AC-10); membership in an empty list is false |
| AC-7 | Group with 10.0.0.0/8 and 10.1.0.0/16 in a term | Accepted; the set holds 10.0.0.0/8 only | The covered member: identical membership, and a kernel interval set refuses overlapping intervals |
| AC-8 | Source names a v4-only group, destination a v6-only group, in one term | Refused: the term can match no packet, naming both leaves | Terms whose leaves share a family |
| AC-9 | A policy route rule `source-address @noc` (mixed group) with `then table 100` | Commit accepted; `ze_pr` holds the group's two sets and one term per family; a packet from 198.51.100.9 is marked and routed by table 100 | `@set` naming one firewall table set keeps today's copy |
| AC-10 | A policy route `@x` where a table set `x` and group `x` exist | Refused as AC-3, naming the table and the group | Distinct names |
| AC-11 | Container network 10.88.0.0/24, a published port, a forward drop chain whose accept term reads `destination-address @containers` holding 10.88.0.0/24 | No port-blocked finding; with `@containers` holding 10.99.0.0/24 the finding names the container, the chain and the fix | A term naming a table `@set`: the check reads no set, as its description says |
| AC-12 | WireGuard peer `allowed-ips [ @branch 10.9.0.0/24 ]`, `branch` = 10.1.0.0/24, 2001:db8:1::/48 | The kernel peer holds the three prefixes; `show interface` lists them | Literal-only peers program as today |
| AC-13 | Two peers of `wg0` reaching 10.1.0.0/24 (one through a group) | Refused naming both peers and the prefix, fix: remove it from one peer | The same prefix on peers of different interfaces: separate cryptokey tables |
| AC-14 | `allowed-ips 10.0.0.1/24` | Refused with the member rule's fix (`set ... allowed-ips 10.0.0.0/24`) | `10.0.0.1` alone, stored as 10.0.0.1/32 |
| AC-15 | A term `@missing` | Commit and validate refused naming the leaf and `missing`; at start the firewall's refusal fails the boot as its other refusals do | Defined groups and sets |
| AC-16 | The literal-list tests of the firewall | `TestParseAddressListRefusals`, `TestParseAddressListRefusesNoMember`, `TestParseAddressListEntryCap`, `firewall-prefix-host-bits-rejected.ci`, `firewall-address-list-rejected.ci` pass as written | Every literal limit stays |
| AC-17 | A group member changes while a term names it | The commit re-lowers the set; the next packet sees the new membership | Unchanged groups leave the ruleset unchanged |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Allows the NOC prefixes in a firewall term by name | config → source → firewall parse → nft sets | `test/firewall/address-group-sets.ci` |
| 2 | Routes the NOC by policy | config → policy route → `ze_pr` | `test/firewall/policy-route-address-group.ci` |
| 3 | Gives a WireGuard branch its prefixes by group | config → iface parse → kernel peer | `test/parse/wireguard-allowed-ips-group.ci` and the netlink integration test |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestLocalNamesScopedToTable`, `TestLocalNameAndGroupRefused` (`internal/component/policy`) | AC-3, AC-4, AC-10 | |
| `TestParseAddressMatchGroup`, `TestGroupSetsPerFamily`, `TestGroupSetSharedAcrossTerms`, `TestGroupTwinTerm` (`internal/component/firewall`) | AC-1, AC-2 | |
| `TestGroupFamilyInIPTable`, `TestGroupEmpty`, `TestGroupCoveredCollapse`, `TestGroupFamiliesDoNotMeet` | AC-5 to AC-8 | |
| `TestPolicyRouteGroupSets` (`internal/plugins/policyroute`) | AC-9, AC-10 | |
| `TestAcceptOfGroup` (`internal/plugins/container/network`) | AC-11 | |
| `TestWireguardAllowedIPsGroup`, `TestWireguardPrefixOnTwoPeersRefused`, `TestWireguardAllowedIPsHostBits` (`internal/component/iface`) | AC-12 to AC-14 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Literal members of one address leaf | 1-128 | 128 | 0 | 129 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `firewall-address-group-term`, `firewall-address-group-ambiguous`, `firewall-address-group-missing` | `test/parse/` | AC-3, AC-15 | |
| `address-group-sets`, `policy-route-address-group` | `test/firewall/` (needs-linux) | AC-1, AC-9 | |
| `firewall-address-group-edit` | `test/reload/` | AC-17 | |
| `wireguard-allowed-ips-group`, `wireguard-allowed-ips-duplicate` | `test/parse/` | AC-12, AC-13 | |
| `port-blocked-address-group` | `test/container/` | AC-11 | |

### Interop Tests (Scope: protocol)
N-A: no wire protocol changes. The firewall and policy routes program the local kernel; WireGuard peers never see the allowed IPs of the other side.

## Subsystems changed
- `internal/component/firewall` - term address leaves resolve `@group`; a group lowers to per-table, per-family sets
- `internal/plugins/policyroute` - a policy-route address leaf resolves `@group` into sets of the `ze_pr` table
- `internal/plugins/container/network` - the port-blocked check reads a group's prefixes
- `internal/component/iface` - WireGuard `allowed-ips` resolves `@group`
- `internal/core/addressgroup` - a registry of local `@` names (a firewall table's sets) that a leaf of the shared type also accepts
- `internal/component/policy` - the `policy-address-group` source offers and accepts the registered local names and refuses a name that is both

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | the firewall `ip-prefix` typedef, the policy-route leaves and `allowed-ips` take the shared member type |
| YANG validation constraints | Yes | the shared type and its source |
| YANG custom validators | No | the policy-route `ze:validate` on its leaves is replaced by the type |
| CLI commands/flags | No | none |
| CLI grammar (keyword before value) | N-A | no command |
| Editor autocomplete | Yes | `@` offers groups and the table's sets |
| Functional test for new RPC/API | N-A | no RPC |
| Pipe completeness | N-A | no command |
| Env var registration | No | config only |
| Doctor check for runtime dependencies | N-A | no runtime dependency |
| Doctor code per problem class | No | every refusal is a commit-time `opererr`; the container check keeps its code |
| Prometheus counters/metrics | No | set counters as today |
| BGP family surface | N-A | none |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature? | Yes | the address-group `features/` entry gains the firewall, policy-route and WireGuard consumers |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md` |
| 3 | CLI command added/changed? | No | - |
| 4 | API/RPC added/changed? | No | - |
| 5 | Plugin added/changed? | No | - |
| 6 | Has a user guide page? | Yes | `docs/guide/firewall.md`, `docs/guide/policy-routing.md`, `docs/guide/wireguard.md` |
| 7 | Wire format changed? | No | - |
| 8 | Plugin SDK/protocol changed? | No | - |
| 9 | RFC behavior changed? | No | - |
| 10 | Test infrastructure changed? | No | - |
| 11 | Affects daemon comparison? | Yes | `docs/guide/migrating-from-vyos.md`: a VyOS `address-group` maps to `policy address-group` |
| 12 | Internal architecture changed? | Yes | `docs/architecture/core-design.md` 14b; `docs/architecture/policyroute/policy-routing.md`; `docs/architecture/container/network.md` |
| 13 | Route metadata keys? | No | - |
| 14 | Prometheus counters? | No | - |
| 15 | Registered inventory changed? | No | - |
| 16 | Changed source referenced by doc anchors? | Yes | found per phase with `./le spec citation anchors spec plan/post-release/features/spec-address-group-consumers-1-forwarding.md` |
| 17 | Existing docs show examples for this area? | Yes | the firewall guide's `@set` examples gain a group example |

## Design presentation

### What changes

A firewall term, a policy route and a WireGuard peer can name an address group with `@name`, beside literal prefixes. In a firewall term a group becomes a named set per address family in that table, so a group can hold thousands of prefixes of both families; a term of an `inet` table gets a twin for IPv6, as a domain group's term does today. `@x` keeps naming a set of the table when no group `x` exists; when both exist the commit is refused, naming both. A WireGuard peer's `allowed-ips` takes the group's prefixes, and the commit refuses one prefix on two peers of one interface, which today the kernel silently gives to the last peer.

### Before and after

1. Before: `source-address [ 198.51.100.0/24 192.0.2.7 2001:db8:100::/48 ]` is refused (IPv4 and IPv6 in one match). After: `source-address @noc`, with `policy { address-group noc { address [ 198.51.100.0/24 192.0.2.7 2001:db8:100::/48 ]; } }`, is accepted and matches both families.
2. Before: `@x` names table set `x`. After: the same, unless group `x` exists: "firewall table t term allow-noc source-address @x names both firewall table t set x and policy address-group x ... Fix: rename one of them".
3. Before: `policy route pbr rule 1 from source-address @noc-set` copies one table set. After: `@noc` names the group and works on both families.
4. Before: two peers of wg0 listing 10.1.0.0/24 commit, and the first peer silently loses it. After: refused naming both peers.
5. Before: `allowed-ips 10.0.0.1/24` commits. After: refused, fix `set ... allowed-ips 10.0.0.0/24`.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| A firewall-owned reference source answering table sets and groups | The 2026-12-11 decision forbids a consumer resolving `@name` with code of its own; the local names registered into the core leaf keep one source |
| Expanding a group into the literal anonymous set | Keeps the 128-member and one-family limits, the very limits D-3 removes |
| A group only as the lone member of a term | Loses lists of literals and groups the ruling allows on every leaf; the per-leaf set costs nothing more |
| A second `@@name` spelling for groups in terms | Foundation C-1 option (c); not recommended there |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Foundation C-1, decided in `spec-policy-address-group.md`: `@x` when table set `x` and group `x` both exist | (a) refuse naming both (recommended; AC-3, AC-10 assume it); (b) the table set wins; (c) a separate spelling. (b) turns AC-3 into a precedence; (c) removes the provider registry | follows the foundation |

## Implementation Steps

1. **Phase: Wiring** - `ConfigReads: policy` on the four registrations; `ParseFirewallConfig` and the in-process verifiers take the groups; the wiring `.ci` files written failing.
2. **Phase: local names** - the provider registry in the core leaf, the firewall and policy-route providers, the source change (AC-3, AC-4, AC-10).
3. **Phase: firewall lowering** - per-leaf sets, twin terms, family rules, collapse, the generated-name reservation (AC-1, AC-2, AC-5 to AC-8, AC-15 to AC-17).
4. **Phase: policy route** (AC-9).
5. **Phase: container check** (AC-11).
6. **Phase: WireGuard** - type, resolution, duplicate refusal; convert any repository config with host bits (AC-12 to AC-14).

Each phase edits the pages its change makes wrong before the next starts.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| One resolution | No parse of `@name` outside the core leaf and the source |
| Exact or refuse | No group member dropped or approximated in any lowering |
| Preservation | AC-16's tests unchanged |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Firewall groups | `test/firewall/address-group-sets.ci` |
| Policy-route groups | `test/firewall/policy-route-address-group.ci` |
| WireGuard groups | `test/parse/wireguard-allowed-ips-*.ci` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Fail-open | An unknown group refuses; an empty group matches nothing; no member is skipped |
| Ambiguity | `@x` naming two things is refused |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| A-1 or A-2 broken | Back to DESIGN with the judge |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- A group in a term is a set the firewall builds from config, which is the domain-group shape without its second owner.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| A group lowers to named sets | literal expansion | D-3: no 128 cap, both families |
| Local names registered into the core leaf | a firewall source | One source, per the 2026-12-11 decision |
| Table family selects members | refuse a mixed group in `ip` | Exact: the other family never reaches the table |
| Two peers, one prefix refused | silent last-wins | A silently wrong value must not be reachable |

## Known Limitations
- A URL-fed group (`spec-firewall-remote-group.md`) is refused by these consumers until that spec's seam carries refreshed members.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present
- [ ] No code snippets
- [ ] Subsystems changed names directories, not files
- [ ] AC-N rows carry testable assertions

### Goal Gates (MUST pass)
- [ ] AC-1..AC-17 all demonstrated
- [ ] `./le test unit plugins`, the scoped package tests of each changed package, `./le test firewall`, `./le test functional parse` run by the main thread
- [ ] Every A-N confirmed or broken

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A: no wire protocol)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove plan/post-release/features/spec-address-group-consumers-1-forwarding.md` only
