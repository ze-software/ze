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
| Updated | 2026-12-11 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

<!-- DESIGN and WRITE (up to, not including, the judge) done 2026-12-11 by a
     ze-work agent of session 90d63be0. Next step: the main session runs the
     ze-design-judge agent, then presents the design with the choices under
     "Choices for Thomas". Status stays `design` until he approved. -->

## Task

Two owner rulings of 2026-12-11 (`plan/records/ruling-policy-address-group-everywhere.md`):

1. Thomas (voice-transcribed): "Yes, using a policy statement is a good idea, but it means that we should effectively use it in BGP as well the specification make sure that we are going to reference it from all protocols and other section of the code". The main session's reading, which he confirmed: `policy { address-group <name> }` is Ze's single named address list, and every config place where an operator writes addresses or prefixes to match accepts `@name`, firewall terms included.
2. Relayed by the main session (no transcribed words): a BGP prefix-list entry may name a group; each prefix of the group becomes a route-matching entry carrying that entry's `ge` and `le`; prefix-lists stay the route-filter concept.

Goal: the foundation every consumer stands on, so that a consumer gains named groups by using one YANG type and one resolution, and writes no code of its own for `@name`:

| Owned here | What it is |
|------------|------------|
| The group | `policy { address-group <name> { address [ <member> ... ]; } }` and its verifier |
| The member rule | One declaration, in a core leaf, of what one address member is: a prefix with no host bits, or a bare host that stands for its /32 or /128; host bits, a zone and a non-address refused with a fix. Every parser of an address member takes it, the firewall's included |
| The `@name` syntax | A member `@name` names a group; groups do not name groups |
| The shared type | One typedef of the core types module, a member or `@name`, that carries the group reference, so a leaf of that type is completed and checked with no declaration of its own |
| The reference source | `policy-address-group`: completion offers `@<group>`, commit and `ze config validate` refuse an unknown name and a member that breaks the rule |
| Deletion and rename | A commit that removes a group a leaf still names is refused naming that leaf |
| Delivery | In the daemon, the config tree; in a plugin, in process or forked, the `policy` section it declares in `ConfigReads` |
| Per-family resolution | A list of members (literals and `@name`) resolves into its IPv4 prefixes and its IPv6 prefixes, in written order; a group may hold both families |

Not owned here: every consumer. `plan/post-release/features/spec-service-source-access-lists.md` (a service's `allow-from` and `deny-from`, and WireGuard's) depends on this spec, and so does the consumer spec to be written from a schema census, `plan/post-release/features/spec-address-group-consumers.md` (firewall terms, BGP prefix-list entries under ruling 2, and every other address match), possibly split per subsystem.

### URL-fed groups

`plan/post-release/features/spec-firewall-remote-group.md` (a firewall set whose members are downloaded from a URL) is the one other named address list planned. Under ruling 1 it becomes a source of `policy address-group` members, not a firewall set of its own kind: a group whose members come from a URL. This spec owns the group with its `address` members only. A URL-fed group's members change between commits, which the delivery owned here (config at each commit) does not carry, so the remote-group spec owns the second member source and the seam that carries refreshed members to each consumer, and a consumer that does not follow that seam refuses a URL-fed group at commit (exact or refuse).

### Amendment to another spec

`spec-firewall-remote-group.md` is to gain, in its Task, that the URL-fed list is a `policy address-group` whose members come from a URL, named as `@name` like any group, and an acceptance criterion that a consumer which reads group members only from the commit refuses a URL-fed group at commit, naming the group and the consumer. The exact text is in the session state handoff of `spec-service-source-access-lists` until it is landed there.

## Required Reading

<!-- NEVER tick [ ] to [x] -- these checkboxes are template markers, not progress. -->

### Architecture Docs
- [ ] `ai/doors/system.md` - process boundary, registration over enumeration
  → Constraint: a group reaches a forked plugin only as a delivered config section; a consumer that calls into the policy component's package from a forked process sees nothing
  → Constraint: a central list of the leaves that accept groups is the defect; a leaf gains groups by its type
- [ ] `ai/doors/config-yang.md` - schema, reference walk, delivery
  → Constraint: "an extension on a typedef does not reach the leaves that use it" (Traps): today a `ze:reference` must sit on the leaf; this spec makes a reference declared on a typedef reach every leaf of that type, or the shared type carries nothing
  → Constraint: `ConfigReads` roots never auto-load a plugin and are delivered at commit and SIGHUP (`joinConfigReads`); `ze config validate` runs YANG checks, the reference walk and `InProcessConfigVerifier`, never a live `OnConfigVerify`
- [ ] `ai/doors/core.md` - core leaf placement
  → Constraint: a core leaf imports neither components nor plugins and has no registry side effect; the member rule and the resolution are a library every tier imports
- [ ] `ai/doors/forwarding.md` - the firewall's parser and its kernel-set limits
  → Constraint: the firewall keeps its own limits (128 members, one family per match, no covered member, no member beside a `@set`); only the rule for one member moves
- [ ] `docs/architecture/config/yang-config-design.md`, section 9 "Value Typing"
  → Decision: "Use the shared typedef. Do not re-express the same constraint a second way." The member type is one typedef of `ze-types.yang`
- [ ] `docs/architecture/core-design.md`, section 14b, the literal-prefix paragraph
  → Constraint: the parser refuses host bits with the fix that deletes the member and sets its network; a bare host is stored as its /32 or /128 by `NormalizeLeafListMember` on every write path

**Key insights:**
- The rule for one member lives in two halves today: the write path stores a bare host as its host prefix (`config/setparser.go` `normalizeHostIPToPrefix`, chosen by the member type's shape in `leafNormalizesHostToPrefix`), and the firewall parser refuses host bits, a zone and a non-address (`firewall/address_list.go`). Other parsers refuse host bits on their own (census below). The core leaf becomes the one declaration; each of them calls it.
- `ze:reference` is read from the leaf's own extensions only (`yang/reference_source.go` `GetReferenceExtension`); the walk checks every value of a leaf-list (`validator_instance.go` `walkLeaf`), and a source's `Check` may accept values that are not names.
- Firewall domain groups already show per-family expansion: a term written once gets an IPv6 twin from the same value (`firewall/config.go` `providedV6Twin`, `DomainGroupSetNames`).

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/firewall/address_list.go` `ParseAddressList`, `parseAddressEntry` - per member: a prefix is masked and flagged when it had host bits, a bare host becomes its /32 or /128, a zone is refused with the host prefix as fix, a non-address is refused; then the kernel-set limits and the host-bit refusal in that order
- [ ] `internal/component/firewall/yang/ze-firewall-conf.yang` `typedef ip-prefix` - a union of `zt:ip-prefix`, `zt:ip-address` and the pattern `@[a-zA-Z0-9][a-zA-Z0-9_-]*`, the `@` naming a set of the same table
- [ ] `internal/component/firewall/config.go` `DomainGroupSetNames`, `domainSetMatch`, `providedV6Twin` - a global named list materialised per table and per family
- [ ] `internal/component/config/yang/coreyang/ze-types.yang` `typedef ip-prefix`, `prefix-ipv4`, `prefix-ipv6`, `ip-address`; the module imports `ze-extensions`
- [ ] `internal/component/config/yang/reference_source.go` `ReferenceSource`, `ReferenceAnswer`, `RegisterReferenceSource`, `GetReferenceExtension` - a source answers `Names` for completion and an optional `Check` for commit; the extension is read from the leaf
- [ ] `internal/component/config/yang/validator_instance.go` `walkLeaf`, `checkValue` - every value of a leaf or leaf-list is checked against its source, then against its type
- [ ] `internal/component/config/setparser.go` `NormalizeLeafListMember`, `normalizeHostIPToPrefix`, `leafNormalizesHostToPrefix` - a member type that is a union of a prefix and an address stores a bare host as its host prefix
- [ ] `internal/component/policy/yang/ze-policy-conf.yang` - the always-on `policy` root, extended by augments
- [ ] `internal/component/policy/reference_source.go`, `internal/component/policy/register_reference.go` - the `policy-filter` source, registered from `init()`
- [ ] `internal/component/bgp/plugins/filter_prefix/yang/ze-filter-prefix.yang` - `list prefix-list` under `policy`, `list entry` keyed by `name`, `leaf prefix` (mandatory, prefix-ipv4 or prefix-ipv6), `ge`, `le`
- [ ] `internal/component/plugin/server/startup.go` `joinConfigReads` - a read root is added to the roots delivered at commit and SIGHUP
- [ ] `internal/component/plugin/registry/registry.go` `Registration.ConfigReads`

**Behavior to preserve:**
- Every firewall address refusal keeps its words, its fix and its order of checks (`test/parse/firewall-prefix-host-bits-rejected.ci`, `firewall-address-list-rejected.ci`, `address_list_test.go` stay as written)
- A bare host written in any member leaf of a prefix-or-address union is stored as its /32 or /128
- A firewall `@name` in a term names a set of the same table, as today, until the consumer spec changes it under Choice C-1
- `policy prefix-list` is unchanged here

**Behavior to change:**
- `policy address-group` exists; a member that breaks the rule is refused at commit and in `ze config validate`
- A `ze:reference` declared on a typedef reaches every leaf whose type derives from it

## Existing Mechanisms (MANDATORY)

Searched in the doors, `docs/architecture/` and `plan/learned/DESIGN-HISTORY.md` (named list, reference, host bits, domain group).

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| `policy` root | `internal/component/policy/yang/ze-policy-conf.yang`; `ConfigReads: policy` on twelve registrations | Always-on root of named policy data, augmented by its features, delivered to plugins that read it | Extends: `list address-group` is added to the policy module itself, since the policy component owns the group |
| `ze:reference` sources | `internal/component/config/yang/reference_source.go` `RegisterReferenceSource`; `validator_instance.go` `walkLeaf` | One source drives completion and the commit refusal of a leaf that carries the extension | Extends twice: one source, `policy-address-group`; and the extension read from the leaf's typedef chain when the leaf carries none |
| Write-path host normalization | `internal/component/config/setparser.go` `NormalizeLeafListMember`, `normalizeHostIPToPrefix` | Stores a bare host as its host prefix in a prefix-or-address union member | Extends: the shared type is such a union, so it is normalized with no change of shape; `normalizeHostIPToPrefix` calls the core leaf for the host prefix |
| Firewall address parser | `internal/component/firewall/address_list.go` `ParseAddressList` | One member's rule plus the kernel-set limits | Replaces the member half: per member it calls the core leaf; the limits and their order stay |
| Firewall table sets and `@set` | `ze-firewall-conf.yang` `list set`, `typedef ip-prefix` | Table-local, per-family kernel sets named `@name` in a term | Does not apply here: a set stays a kernel object of one table. What `@x` means in a term when a set `x` and a group `x` both exist is Choice C-1, implemented by the consumer spec |
| Firewall domain groups | `ze-firewall-domain-group.yang`; `firewall/config.go` `DomainGroupSetNames`, `providedV6Twin` | A global list materialised per table and per family | Precedent for the firewall consumer: the per-family resolution owned here is what it materialises |
| `policy prefix-list` | `ze-filter-prefix.yang` | Route match with `ge` and `le`, `ze_bgp` only | Does not apply: a route filter, kept as the route-filter concept by ruling 2; its entries naming a group is the consumer spec's |
| Core-leaf libraries | `internal/core/authlimit`, `internal/core/ipsecinventory` | Shared, always-on, no component import | Placement precedent for `internal/core/addressgroup` |

## Design documents

The pages are DERIVED: `./le spec design documents spec plan/post-release/features/spec-policy-address-group.md` (run 2026-12-11).

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "is Ze's one named list of addresses and prefixes" | agrees | This spec is that list: one definition under `policy`, one shared type that carries the reference, one source; no consumer resolves `@name` with code of its own |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "The client module MUST NOT define X's settings itself" | agrees | The group is defined by the policy module, its owner. A consumer leaf holds the consumer's own match and names a group; it defines nothing of the group's |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "it is not a firewall, it is when there is a UDP/TCP connection to look at the source IP of the packet and use it against the list" | agrees | Different subject (where a service enforces its lists); the groups it names are this spec's |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "wireguard should allow this rule and merge it with the firewall if the firewall is compiled, if the firewall is not present, then it should not be provided" | agrees | Different subject (WireGuard lists) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "we should use/store the hash of the yang we pre-compiled" | agrees | Different subject; the new YANG goes through the same generation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "A fresh download generates the built-in YANG cache on its first build" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "The interactive CLI and config editor follow shell key conventions" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "Standardize all BFD clients on the BGP form" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "The adoption offer is by identity (account and origin)" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "the one typing the same changes needs" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/yang` | "The config editor's session verbs are verb first" | agrees | Different subject; no editor verb is added |
| `docs/architecture/config/yang-config-design.md` | 9. Value Typing | `internal/component/config/yang` | "Use the shared typedef. Do not re-express the same constraint a second way." | agrees | The member type is one typedef of `ze-types.yang`; the section gains its row |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "A BGP prefix-list entry may name an address group" | agrees | The per-family resolution owned here yields the prefixes an entry expands to; the entry's bounds, and the expansion, are the consumer spec's. The group keeps no length bounds, so it stays a list of addresses and prefixes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "This was chosen over comma text such as the port leaves use" | agrees | A group's `address` is a leaf-list, edited one member at a time |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "may name them with no definition" | agrees | Like the authorization profiles, the group names reach the config engine only through a registered reference source, never as names the engine holds |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Different subject: a group programs nothing |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "by one verdict that is the same at each" | agrees | Different subject; the group's refusals are the same at commit, reload, start and validate, because the reference walk and the verifier run at each (A-2) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "Every data-plane selector names the plane it programs" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "are BGP engine steps compiled into" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "use standard last-write-wins folding" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "Explicit next-hop addresses in" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "Every automatic filter-chain member Ze inserts" | agrees | Different subject; nothing implied is inserted |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "Ze always starts. The configuration of one service never makes" | agrees | A group refusal is a refusal of configuration at commit and validate; at start an unresolved reference is refused as any is (A-3), and the consumers that keep running are judged by their own specs |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "is superseded for the start: ze starts, that feature stays off" | agrees | Different subject (data-plane mismatch at start) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "The essential services, which are the interfaces, the firewall, the FIB" | agrees | The firewall's parser keeps every refusal and limit it has; nothing here prunes or drops firewall configuration |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "ze keeps only the management plane running" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "reaches the peers without the reactor lock" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "An incomplete BGP peer definition, an undecodable peer family" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "An accepted configuration commit retries every BGP neighbour" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/policy` | "Table-0 MPLS ingress pushes flow through" | agrees | Different subject |
| `docs/architecture/core-design.md` | 14b. Firewall and Traffic Control | `internal/component/firewall` | "The firewall configuration parser refuses a literal `source-address` or" | agrees | The rule stays as stated; its declaration moves to the core leaf and the paragraph names it there |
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
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/config/yang` | "Every engine operation names the message it carries or" | agrees | No engine operation is added; groups reach a plugin as a config section |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/config/yang` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Different subject |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/config/yang` | "a plugin that only an optional dependency edge loads" | agrees | Different subject; reading `policy` loads no plugin |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/config/yang` | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Different subject |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/config/yang` | "starts each declared external program in query mode, never its run loop" | agrees | Offline validation of a group and of its references runs in the reference walk and the in-process verifier; no program is run for it |
| `docs/architecture/cli/command-completion.md` | Design decisions | `internal/component/config/yang` | "completes its value from that declaration" | agrees | Different subject (pipe keys); `@name` completion comes from the reference source, never from a list in the completer |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config/yang` | "The short form at the edge of the tree is a screen display only" | agrees | Different subject; `address-group` prints by the same rules |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config/yang` | "A list the printer groups into one multi-entry block" | agrees | Different subject |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config/yang` | "A validation hint whose line is the line that opens a context" | agrees | Different subject |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config/yang` | "A deactivated list entry never shares its key with another entry of the same list" | agrees | `address-group` is an ordinary keyed list and follows that rule |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config/yang` | "refuses a config name the folder's store holds as a stored config" | agrees | Different subject |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Config: `policy address-group <name> address <member>` in a file, the editor or an API config session; a consumer leaf whose type is the shared member type holding `@<name>`

### Transformation Path
1. Write path: a member of a prefix-or-address union (the shared type and a group's `address` alike) is stored with a bare host as its host prefix, the host prefix computed by the core leaf.
2. Commit, reload, start and `ze config validate`: the reference walk reaches every value of every leaf whose type derives from the shared typedef and asks the `policy-address-group` source. `Check` accepts a literal that passes the member rule and an `@name` that names a group of the candidate's `policy` root; it refuses anything else with a problem, a why and a fix that names the leaf. The policy component's verifier applies the member rule to each group's `address` and refuses an `@name` there.
3. Delivery: the daemon's consumers read the tree; a plugin that declares `ConfigReads: policy` is delivered the `policy` section at Stage 2 and at every commit or SIGHUP that changes it, in process and forked alike.
4. Resolution, in the consumer's own process: the core leaf takes a list of members and the delivered `policy` section and answers the IPv4 prefixes and the IPv6 prefixes in written order, a group expanded in place; an unknown name is an error, never an empty answer.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config engine ↔ policy component | one registered reference source; the engine names no group | Yes (`RegisterReferenceSource` read) |
| Engine ↔ forked consumer | the `policy` section over the plugin protocol (`ConfigReads`) | Yes (`joinConfigReads` read) |
| Every tier ↔ the member rule | a core leaf import | Placement only (`ai/doors/core.md`) |

### Changed-Wire Census

**Search evidence:** `git grep -I "address-group"` over `internal`, `cmd`, `pkg`, `test`, `docs/architecture`, `docs/guide` (2026-12-11): no code node exists; hits are the two decision rows and the VyOS migration guide's `firewall group address-group` rows. `git grep -l "has host bits set"` over `internal` and `test` (2026-12-11), positive control `internal/component/firewall/address_list.go`: also `internal/component/bgp/policychain/external_intents.go`, `internal/plugins/container/network/verify.go`, `internal/component/firewall/model.go`, `internal/plugins/firewall/nft/lower_linux.go`, `internal/le/interoplab/rsvpte/zenode.go`. Those are other parsers of an address member; each moves to the core rule in the consumer spec, whose census lists them. No RPC and no plugin message changes.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Config node `policy address-group` | writer | the operator's configuration; the new `test/parse/address-group-*.ci` files | this design | New |
| Config node `policy address-group` | reader | `internal/component/policy` (verifier, reference source); the core leaf's resolution in each consumer | this design | New |
| Refusal text of one address member (host bits, zone, not an address) | writer | `internal/component/firewall/address_list.go` `parseAddressEntry`, `refuseAddressHostBits`, `refuseInvalidAddressEntry`, moving to `internal/core/addressgroup` | read | Preserve the words, the fix and the order |
| Refusal text of one address member (host bits, zone, not an address) | reader | `internal/component/firewall/address_list_test.go` `TestParseAddressListRefusals`; `test/parse/firewall-prefix-host-bits-rejected.ci`, `test/parse/firewall-address-list-rejected.ci`; the operator | grep hits | Preserve: these stay as written and green |
| Stored form of a bare host member | writer | `internal/component/config/setparser.go` `normalizeHostIPToPrefix` | read | Preserve; the host prefix comes from the core leaf |
| Stored form of a bare host member | reader | the firewall parser; the editor's member verbs | `core-design.md` 14b | Preserve |
| Stage 2 delivery of the `policy` section | writer | `internal/component/plugin/server/startup.go` `joinConfigReads` and the delivery that walks `WantsConfigRoots` | read | Preserve: format unchanged |
| Stage 2 delivery of the `policy` section | reader | each consumer that declares `ConfigReads: policy` (none in this spec; the first is `spec-service-source-access-lists.md`) | `registry.Registration.ConfigReads` | Preserve |

### Integration Points
- `yang.RegisterReferenceSource` - the `policy-address-group` source, from the policy component's `init()`
- `ze-types.yang` - the shared member typedef, carrying `ze:reference "policy-address-group"`
- `GetReferenceExtension` and completion - read the reference from the leaf, else from its typedef chain
- `registry.Registration.ConfigReads` - how a consumer plugin receives the groups

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers | Yes | A group reaches a consumer only as configuration |
| No unintended coupling | Yes | Consumers import one core leaf; the engine imports nothing of the policy component |
| No duplicated functionality | Yes | The member rule is declared once; the firewall parser and the write path call it |
| Zero-copy preserved where applicable | Yes | Resolution builds two prefix slices once per commit; no per-packet work is defined here |
| Registration over hardcoding, outbound | Yes | Group names reach the engine through a registered source |
| Registration over hardcoding, inbound | Yes | No list of consumer leaves: a leaf gains groups by its type |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The compiled schema keeps a typedef's extensions reachable from a leaf of that type, through a typedef that derives from it and through a union member | `ai/doors/config-yang.md` trap says the walk does not reach them today, which is a statement about the walk; the compiled model of a typedef was not read | The reference cannot ride on the type; each consumer leaf then carries the type and the extension, and a schema check refuses a leaf of the shared type without the extension (alternative set aside) | read the compiled node's type chain in `internal/component/config/yang`; `TestTypedefReferenceReachesLeaf` | unvalidated |
| A-2 | The reference walk runs at commit, reload, start and in `ze config validate` | `reference_source.go` names `Validator.ValidateReferences` as commit's judge; the other callers were not read | A refusal could differ between the doors; the policy verifier then also checks references for the leaves it can see | read the callers of `ValidateReferences` | unvalidated |
| A-3 | At start, an unresolved reference refuses the load as at commit | not read | A start-time exclusion could leave a consumer with an unresolved `@name`; the core leaf's resolution then fails and the consumer refuses its build | read `loadConfig` | unvalidated |
| A-4 | The walk asks a source with the whole root, so `Check` sees the candidate's `policy` section | `ReferenceSource` comment ("asks it once per parent data node") and its `root` argument | `Check` would need the root by another route | the same read as A-2 | partly read |
| A-5 | A leaf-list keeps one copy of each member, so a group never holds an exact duplicate | `core-design.md` 14b ("A set leaf-list keeps one copy of each member") | Resolution drops exact duplicates itself | a parse test | observed on the page |
| A-6 | The `ipv6-address` typedef of `ze-types.yang` accepts a zone, so a zone reaches the member rule and is refused there with its fix | `parseAddressEntry` refuses a zone, so one can arrive | The pattern refuses it first with a type error and no fix; the member rule's zone branch is then reached only from code callers | read the `ipv6-address` typedef pattern | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The firewall's refusals change words or order when the member half moves | `TestParseAddressListRefusals` or a firewall parse `.ci` red | The parser calls the core rule per member and keeps its own order; those tests stay as written (AC-8) |
| R-2 | A typedef-carried reference changes a leaf that already carries its own reference | a leaf with two sources | The schema build refuses a leaf whose own reference differs from its type's, naming both (AC-7) |
| R-3 | `@name` in a firewall term becomes ambiguous once terms take the shared type | a name that is both a table set and a group | Choice C-1, implemented by the consumer spec; nothing changes for terms here |
| R-4 | A consumer reads `@name` as an empty list when resolution fails | an open service or an empty match | Resolution answers an error for an unknown name, never an empty answer (AC-10) |
| R-5 | The foundation lands with no consumer, so `@name` reaches no user | a merged foundation with no `.ci` that resolves `@name` | Closure waits for the first consumer phase (`spec-service-source-access-lists.md` Phase 1), whose `.ci` files prove `@name` end to end (Implementation Steps) |
| R-6 | A large group slows every commit | verify time | Resolution is linear in the members and runs once per consumer per commit |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A firewall refusal text, or a leaf that names an unknown group accepted |
| How is it reverted? | Each phase is its own commit |
| Who else touches this path? | `spec-service-source-access-lists.md`, `spec-address-group-consumers.md` (to be written), `spec-firewall-remote-group.md` (to be amended) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze config validate` on a config with `policy address-group noc address 10.0.0.1/24` | → | the policy verifier and the core member rule | `test/parse/address-group-host-bits.ci` |
| A config file holding `policy address-group noc address 192.0.2.7`, read back | → | the write path's host normalization through the core leaf | `test/parse/address-group-bare-host.ci` |
| A config whose consumer leaf names `@nco` (the first consumer's leaf) through `ze config validate` | → | the typedef-carried reference and the `policy-address-group` source | `test/parse/source-access-unknown-group.ci` (planned by `spec-service-source-access-lists.md` Phase 1) |
| A firewall term with a host-bits member through `ze config validate` | → | `ParseAddressList` calling the core rule | `test/parse/firewall-prefix-host-bits-rejected.ci` (existing, unchanged) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `policy { address-group noc { address [ 198.51.100.0/24 2001:db8:100::/48 192.0.2.7 ]; } }` committed | Accepted; the stored config holds `192.0.2.7/32`; the group resolves to IPv4 198.51.100.0/24 then 192.0.2.7/32, and IPv6 2001:db8:100::/48 | Every member, in its family: a group may mix families |
| AC-2 | A group member `10.0.0.1/24` | Commit and `ze config validate` are refused: the problem names `policy address-group noc address 10.0.0.1/24` as having host bits set, the fix reads `delete policy address-group noc address 10.0.0.1/24`, then `set policy address-group noc address 10.0.0.0/24` | `10.0.0.0/24` and the bare host `10.0.0.1`, which are accepted |
| AC-3 | A group member `@other` | Refused: groups do not name groups; the fix names copying `other`'s members, or naming both groups where the group is used | Literal members of the same group |
| AC-4 | A leaf of the shared type holds `@noc` while `noc` exists; another holds `@nco` | `@noc` is accepted; `@nco` is refused at commit and in `ze config validate`: the problem names the leaf and `nco`, the why says no group of that name is defined, the fix names `set policy address-group nco address <prefix>`; Tab after `@` in that leaf offers `@noc` | Every defined group, offered and accepted |
| AC-5 | A leaf of the shared type holds `10.0.0.1/24`, then `10.0.0.1` | The first is refused with the AC-2 fix naming that leaf; the second is stored as `10.0.0.1/32` | Canonical prefixes and bare hosts |
| AC-6 | A commit deletes `noc` while a leaf names `@noc`; another commit deletes an unreferenced group | The first is refused naming the leaf that still names `@noc` and the fix (delete that reference first); the second is accepted. A rename is a new group, the references moved, then the old deleted | An unreferenced group is deleted freely |
| AC-7 | A leaf whose type derives from the shared typedef and carries no `ze:reference`; a leaf that carries a different `ze:reference` of its own beside that type | The first is completed and checked by `policy-address-group`, through a derived typedef and as a union member too; the schema build refuses the second, naming the leaf and both sources | Leaves of other types keep their own references unchanged |
| AC-8 | The firewall parser after the work | `TestParseAddressListRefusals`, `TestParseAddressListRefusesNoMember`, `TestParseAddressListEntryCap`, `firewall-prefix-host-bits-rejected.ci` and `firewall-address-list-rejected.ci` pass as written; a term accepted before is accepted with the same prefixes | Every limit of the kernel set (no member, 128 members, one family, no covered member, no `@set` beside members) stays the firewall's |
| AC-9 | A table-driven case list of members (valid prefixes, bare IPv4 and IPv6 hosts, host bits, a zone, a non-address) | The core rule, the reference source's `Check`, the group verifier and `ParseAddressList` answer each case with the same prefix or the same refusal words | None: one declaration answers all four |
| AC-10 | Resolution of `[ @noc 192.0.2.0/24 ]` from a delivered `policy` section; of `[ @missing ]`; of `[ @empty ]` where `empty` holds no address | The first answers IPv4 198.51.100.0/24, 192.0.2.7/32, 192.0.2.0/24 and IPv6 2001:db8:100::/48, identical when run on a section decoded from its JSON form as a forked plugin receives it; the second answers an error naming `missing`; the third answers two empty families and no error | A defined empty group: it exists, and what an empty list means is each consumer's rule |
| AC-11 | A group named `noc-1_a`; one named `-x` | The first is accepted and referenced as `@noc-1_a`; the second is refused by the schema, the name pattern being the one the `@` reference takes | Names that the `@` pattern can reference |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Defines the NOC prefixes once | config → policy verifier → stored group | `test/parse/address-group-bare-host.ci` |
| 2 | Mistypes a member with host bits | verifier → refusal with the fix | `test/parse/address-group-host-bits.ci` |
| 3 | Names the group from a service and mistypes its name | reference walk → refusal with the fix | `test/parse/source-access-unknown-group.ci` (first consumer) |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestMemberRule` (`internal/core/addressgroup`), table-driven | AC-2, AC-5, AC-9 | |
| `TestResolvePerFamily`, `TestResolveUnknownNameIsError`, `TestResolveEmptyGroup`, `TestResolveFromDecodedSection` | AC-1, AC-10 | |
| `TestAddressGroupReferenceSource` (`internal/component/policy`) | AC-4, AC-6: names offered with `@`, literals judged by the rule, unknown names refused with the fix | |
| `TestAddressGroupVerifier` | AC-2, AC-3, AC-11 | |
| `TestTypedefReferenceReachesLeaf`, `TestTypedefReferenceThroughUnionAndDerivedTypedef`, `TestLeafWithTwoReferencesRefused` (`internal/component/config/yang`), over a fixture module | AC-7 | |
| `TestNormalizeHostUsesCoreRule` (`internal/component/config`) | AC-1, AC-5 | |
| `TestParseAddressListAgreesWithCoreRule` (`internal/component/firewall`) | AC-9; the existing `TestParseAddressList*` stay as written (AC-8) | |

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
| `firewall-prefix-host-bits-rejected`, `firewall-address-list-rejected` | `test/parse/` (existing, unchanged) | AC-8 | |
| `source-access-unknown-group`, `source-access-group-in-use` | `test/parse/` (planned by the first consumer) | AC-4, AC-6 end to end | |

## Subsystems changed
- `internal/core/addressgroup` - new core leaf: the one member rule and the resolution of a list of members into per-family prefixes
- `internal/component/policy` - the `address-group` list under `policy`, its reference source and its verifier
- `internal/component/config/yang` - the shared member type in the core types module, and a `ze:reference` declared on a typedef reaching every leaf of that type
- `internal/component/firewall` - the address-list parser takes the member rule from the core leaf and keeps only its kernel-set limits

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `list address-group` in `ze-policy-conf.yang`; the member typedef in `ze-types.yang` |
| YANG validation constraints | Yes | The member typedef (prefix, address or `@name` pattern) and its `ze:reference` |
| YANG custom validators | No | The reference source and the policy verifier carry the rules |
| CLI commands/flags | No | No command |
| CLI grammar (keyword before value) | N-A | No command |
| Editor autocomplete | Yes | `@name` from the reference source |
| Functional test for new RPC/API | N-A | No RPC |
| Pipe completeness | N-A | No command |
| Env var registration | No | Configuration only |
| Doctor check for runtime dependencies | N-A | No runtime dependency: a group is configuration |
| Doctor code per problem class | N-A | Every refusal is an `opererr` error at commit and validate |
| Prometheus counters/metrics | No | Nothing runs per packet here |
| BGP family surface | N-A | No BGP family work |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature? | Yes | a `features/` entry for address groups, its level read from `./le feature report` |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`; `docs/architecture/config/yang-config-design.md` section 9 (the member type) and section 4 (a reference on a typedef) |
| 3 | CLI command added/changed? | No | - |
| 4 | API/RPC added/changed? | No | - |
| 5 | Plugin added/changed? | No | - |
| 6 | Has a user guide page? | Yes | `docs/guide/route-policy.md` (the `policy` root gains groups); `docs/guide/firewall.md` (the member rule's home) |
| 7 | Wire format changed? | No | - |
| 8 | Plugin SDK/protocol changed? | No | - |
| 9 | RFC behavior changed? | No | - |
| 10 | Test infrastructure changed? | No | - |
| 11 | Affects daemon comparison? | Yes | `docs/guide/migrating-from-vyos.md`: a VyOS `address-group` or `network-group` gains `policy address-group` as its target once the firewall consumer lands |
| 12 | Internal architecture changed? | Yes | `docs/architecture/core-design.md` 14b (the rule's declaration moves to the core leaf); `ai/doors/config-yang.md` trap on typedef extensions (true now only of `ze:validate`) |
| 13 | Route metadata keys? | No | - |
| 14 | Prometheus counters? | No | - |
| 15 | Registered inventory changed? | Yes | one reference source; the generated inventories refreshed |
| 16 | Changed source referenced by doc anchors? | Yes | found per phase with `./le doc check all` |
| 17 | Existing docs show examples for this area? | Yes | the firewall guide's host-bits example keeps its words |

## Design presentation

### What changes

An operator can name a list of addresses and prefixes once, under `policy`, and refer to it as `@name`. This spec builds the list, its rules and the plumbing every user of it shares; it adds no user of it. A member of a group is a prefix or a single address, written as today in a firewall term: a single address stands for its /32 or /128, and a prefix with host bits is refused with the exact command that fixes it. That rule now lives in one place, and the firewall's parser uses it from there with its words unchanged. Any config leaf whose type is the new shared member type accepts `@name`, offers the defined groups on Tab, and refuses an unknown name or the deletion of a group still in use, with no code in the feature that owns the leaf.

### Before and after

1. Before: no named address list outside a firewall table. After: `policy { address-group noc { address [ 198.51.100.0/24 2001:db8:100::/48 192.0.2.7 ]; } }` is accepted and stored with `192.0.2.7/32`.
2. Before: the firewall alone refused `10.0.0.1/24`. After: the same refusal, the same words, for a group member: "policy address-group noc address 10.0.0.1/24 has host bits set ... Fix: delete policy address-group noc address 10.0.0.1/24, then set policy address-group noc address 10.0.0.0/24".
3. After, in a consumer leaf (the first is a service's `allow-from`): `@nco` at commit is refused with "no address group nco is defined ... Fix: set policy address-group nco address <prefix>"; Tab after `@` offers `@noc`.
4. After: `delete policy address-group noc` while a service names `@noc` is refused, naming that service's leaf.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Groups under `firewall`, beside `domain-group` | Ruling 1 places the one named list under `policy`, which every build carries and every plugin can read |
| Each consumer leaf carrying both the member type and `ze:reference`, a schema check pairing them | Two declarations per leaf for one fact; kept only as the fallback if A-1 fails |
| Groups that name groups | Cycle detection and an order of expansion for no use asked for; a consumer may name several groups |
| The member rule kept in the firewall and imported by others | A component import from every tier, and a core leaf cannot import it |
| A group carrying `ge` and `le` | Ruling 2: the bounds are the prefix-list entry's, and a group stays a list of addresses and prefixes |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | What `@x` means in a firewall term when the table declares a set `x` and `policy` declares a group `x` (implemented by the consumer spec; decided here because this spec owns `@name`) | (a) the commit is refused, naming both, with the fix to rename one (recommended: no silent precedence, and the name always reads one way); (b) the table's set wins, the group is reached only when no set has the name; (c) a different spelling for a group in a term | open |

## Implementation Steps

1. **Phase: core leaf** - the member rule and the resolution, with their unit tests; `normalizeHostIPToPrefix` and `ParseAddressList` call it (AC-8, AC-9).
2. **Phase: group** - `list address-group` in the policy module, its verifier, the reference source (AC-1 to AC-3, AC-6, AC-10, AC-11).
3. **Phase: typedef reference** - A-1 validated first; the member typedef in `ze-types.yang`; `GetReferenceExtension` and completion read a typedef's reference; the two-references refusal (AC-4, AC-5, AC-7).
4. **Phase: first consumer** - this spec closes with `spec-service-source-access-lists.md` Phase 1, whose `.ci` files prove `@name` from a real leaf, through `ze config validate`, in process and forked (R-5).

Each phase edits the pages its change makes wrong before the next phase starts.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| One rule | No parser of an address member outside the core leaf in the changed subsystems |
| Exact refusal | Every refusal is an `opererr` error naming the leaf, why, and the fix |
| Preservation | The firewall tests of AC-8 unchanged |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| The core leaf | its unit tests |
| `policy address-group` | the `test/parse/address-group-*.ci` files |
| The typedef reference | `TestTypedefReferenceReachesLeaf` and the first consumer's `.ci` |
| The firewall unchanged | AC-8's tests |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Fail-open | An unknown name answers an error, never an empty list |
| Input validation | Host bits, zone, non-address, nested `@name`, the name pattern |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| A-1 fails | The fallback of Alternatives set aside, back to DESIGN with the judge |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The rule for one member is a fact about addresses, not about the firewall; it belongs in core where every parser can reach it.
- A group is useful only if a leaf gains it by its type. Putting the reference on the type is what keeps "every address match accepts `@name`" true for a leaf nobody has written yet.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| `policy address-group` with an `address` leaf-list | firewall root; a root of its own | Ruling 1 |
| `@name` as the reference spelling | a separate group leaf | The spelling the firewall taught; one leaf-list holds literals and names |
| The reference rides on the member typedef | per-leaf extension | One declaration per fact |
| No nesting | nested groups | Simplicity; no use asked for |
| Resolution answers an error for an unknown name | an empty answer | A silently wrong value must not be reachable |
| URL-fed members are the remote-group spec's second member source | a firewall set of its own kind | Ruling 1: one named list |

## Known Limitations
- A URL-fed group needs the remote-group spec's seam before any consumer can name it.
- Until the consumer spec lands, a firewall term's `@name` still names only a table set.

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
