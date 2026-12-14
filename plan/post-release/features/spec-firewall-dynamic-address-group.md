# Spec: firewall-dynamic-address-group

| Field | Value |
|-------|-------|
| Status | design |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Packet-triggered set population is an extension; the existing set flag repair has already landed. |
| Scope | config |
| Depends | `plan/post-release/features/spec-address-group-consumers-1-forwarding.md`, `plan/post-release/features/spec-firewall-remote-group.md` |
| Phase | - |
| Updated | 2026-12-14 |

## Task

A firewall term can learn a packet address for later matches. Define
`policy { address-group recent { dynamic { family ipv4; timeout 60; size 4096; } } }`.
Use `then { add-to-group { group @recent; field source; } accept; }`
and `when { source-address @recent; }` in another term. The definition
belongs to policy. Neither term declares a firewall set.

The firewall registers the dynamic source with the foundation. A definition
selects one family, an expiry in seconds and an entry limit. All three
are required. The proposed ranges are 1 through 86400 seconds and 1 through
65536 entries per group. The source is exclusive with every other source,
including `cidr [ none ]`. A group with no source is a placeholder, never
an insertion target. A dynamic source with zero learned entries is valid.
It matches nobody until the first insertion, including with `invert yes`.
Inversion affects reads only. For the configured family the match requires
at least one unexpired key and the tested address must be absent. Insertion
always writes the actual selected address. The last expiry or loss of all keys
immediately returns the inverted match to nobody. Never invert the whole
mixed list. Check the declared family before merging alternatives.

Require proof that a backend can test nonempty membership and absence
against the same live set for that packet, including concurrent expiry.
An inverted lookup alone cannot distinguish an empty set. A userspace poll
can be stale. Until the backend demonstrates exact semantics, refuse that
combination at verify with the group, backend and fix to remove inversion.
Kernel feasibility remains an implementation prerequisite.

The firewall module augments the policy group with the `dynamic` container
and owns its source registration. Extend remote-group's schema capability
with a distinct packet-set capability for matches and a target-only mode
for insertion. A stored-feed reader gets neither implicitly. Extend the
shared lookup with a typed result for capable readers containing the
ordinary prefix union, stored dependencies and deduplicated packet-set
descriptors (name, family, size, timeout, invert). Include polarity in
descriptor equality and dependency tracking. A polarity-only edit rebuilds
every reading table without changing the insertion key. Verify the new
descriptor before switching. Retain the previous descriptor for compensation.
Rollback restores the previous polarity over the same live keys. The prefixes-only API refuses
packet sets. Never serialize a kernel handle into plugin configuration.

Only firewall address matches and the insertion action can use the dynamic
source. Declare support on those leaves through the source capability
check in the reference walk. A reader of stored feeds alone is insufficient.
A service or route-policy reference fails with the leaf, name and fix to
use a literal group. Keep the action target a typed policy group reference
that requires a name. Reject a literal, a different group kind, an unknown
name, a family mismatch and a non-dynamic target before applying anything.

### Shared learned membership

[Decision 11](../../records/ruling-policy-address-group-everywhere.md#shared-learned-membership-2026-12-13)
applies to every firewall table referencing the group. A successful
insertion from any writer is visible to the next lookup in every reader.
Require a writer somewhere in the configuration for a referenced group.
A reader need not insert. Deduplicate equal addresses from different
writers and enforce one capacity and one expiry per key for the group.
An expired key disappears from all readers. Report the group and its
participating tables together. C-3 describes how rebuilds retain live deadlines.

The [firewall ownership design](../../../docs/architecture/firewall/table-ownership-and-shutdown-flush.md#shared-learned-membership)
distinguishes logical membership from kernel table handles. A table-local
handle cannot implement this contract alone. Before enabling the feature,
demonstrate one authoritative live set accessible to every participating
rule, including across logical tables. Verify the whole group before
publication. If the backend cannot provide shared visibility, reject the
configuration with the group, tables and missing capability. Independent
sets and delayed replication both fail AC-9. The backend mechanism still
needs a kernel proof.

### Sliding expiry

[Decision 12](../../records/ruling-policy-address-group-everywhere.md#sliding-expiry-2026-12-13)
sets the deadline to the time of the latest successful `add-to-group`
plus the configured timeout. Any writer can refresh the same key. A
read-only lookup, a failed insertion or a packet that misses the term
leaves the deadline unchanged. A refresh uses no additional slot. After
expiry, a new insertion creates a fresh entry.

The [existing experiment](../../../docs/architecture/firewall/table-ownership-and-shutdown-flush.md#packet-learning-at-capacity)
rules out plain `add`. Test `expr.Dynset` with `NFT_DYNSET_OP_UPDATE`
and the configured timeout for both new and existing keys. Prove renewal
and shared visibility in the packet fixture before accepting the backend.
Reject unsupported behavior at verification. C-3 covers rebuilds separately.

### Membership during a rebuild

Design choice C-3. Keep live membership and the original absolute expiry
when rules change around a group. A 60-second key with 40 seconds left
before an unrelated commit still expires at the original deadline. A
feed refresh, polarity edit or rollback of unrelated rules never counts
as a new insertion. Retain any refresh that races the change.

Keep the authoritative membership alive independently of replaceable
rules. Identify it by policy name and family. Verify that all affected
tables can switch their references without destroying that state. The
current whole-table replacement cannot do this for a set in the replaced
table. A snapshot followed by reinsertion would miss concurrent writes
and could revive expired keys. Require a backend proof of continuous
access to the live state before accepting the feature.

For changes to the same group, apply a new timeout to future insertions
and refreshes only. Refuse a size reduction below current occupancy at
the switch. A different family starts empty. Keep the old state available
until the transaction commits or rolls back, then release unreferenced
state. A completed deletion followed by a new definition starts empty.
Membership is runtime state and does not require persistence across reboot.

## Current Behavior

`internal/component/firewall/config.go` `parseThenBlock` emits modifiers
before the terminal decision. `internal/component/firewall/validate.go`
`validateAction` checks actions in their table and chain. The backend
already lowers the dynamic, constant and timeout flags in `lowerSet`.
The 2026-12-12 reload experiment in the firewall ownership page confirms
that a table rebuild reinstalls configured entries. There is no insertion
action today. The historical claim that the flags are ignored is obsolete.

## Existing Mechanisms

| Mechanism | Where | Current behavior | Extension |
|---|---|---|---|
| Policy definitions | Foundation and forwarding specs | Typed lookup, one set per table and family | Register the packet-fed source. Resolve the insertion target with the same registry as a match. |
| Action ordering | `internal/component/firewall/config.go` `parseThenBlock`, `validate.go` `validateAction` | Modifiers precede terminal verdicts | Validate the target and family and add one modifier. |
| Kernel programming | `internal/plugins/firewall/nft/lower_linux.go` `lowerSet`, `lowerAction` and `backend_linux.go` `applySet` | Creates typed sets and lowers rule actions | Resolve every writer and reader to the shared membership. Preserve existing flag lowering. |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/firewall/nft` | "Refresh the shared expiry of a learned address on each successful insertion" | agrees | AC-3 and AC-8 require a new deadline even at capacity. A lookup leaves it unchanged. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/firewall/nft` | "All firewall tables referencing a dynamic policy group share its learned addresses" | agrees | AC-9 proves cross-table learning and read-only access. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/firewall/nft` | "Static policy groups hold values without per-entry expiry." | agrees | The timeout applies only to learned packet keys. Static alternatives in the same match retain their configured lifetime. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy and firewall contracts | "is Ze's one named list of addresses and prefixes" | agrees | Uses the shared address-group type and reference walk for dynamic. |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy and firewall contracts | "An address group names each source of its members by the form of its entries" | agrees | The dynamic source is distinct from literal cidr entries and DNS names. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy and firewall contracts | "A list may name a defined empty group alongside other members" | agrees | An empty placeholder alongside an address remains valid. An unknown name still fails. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Keep existing plugin failure handling" | agrees | Group validation changes neither plugin selection nor the outcome of startup failures. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Each plugin registers its own implied entry" | agrees | Superseded on 2026-12-14. Group resolution requires no additional plugin registration for failure handling. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "we should use/store the hash of the yang we pre-compiled" | agrees | The membership source uses normal YANG registration and cache generation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "A fresh download generates the built-in YANG cache on its" | agrees | The membership source uses normal YANG registration and cache generation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "The interactive CLI and config editor follow shell key conventions" | agrees | Learning an address has no effect on interactive key bindings. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "The settings a client gives feature X (the BFD timers" | agrees | Learned members add no BFD client or timer configuration. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them together with" | agrees | Learned members add no BFD client or timer configuration. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes: Standardize" | agrees | Learned members add no BFD client or timer configuration. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "A session editor (SSH, attached console) offers adoption when it" | agrees | Learning changes runtime membership only. Editor ownership, permissions and session verbs are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "The adoption offer is by identity (account and origin). It" | agrees | Learning changes runtime membership only. Editor ownership, permissions and session verbs are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "Adopting requires the `config set` permission, the one typing the" | agrees | Learning changes runtime membership only. Editor ownership, permissions and session verbs are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "Only the sessions of the same user and the same" | agrees | Learning changes runtime membership only. Editor ownership, permissions and session verbs are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "The config editor's session verbs are verb first: `show sessions`" | agrees | Learning changes runtime membership only. Editor ownership, permissions and session verbs are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "The allow and deny source lists of a service are" | agrees | Runtime learning does not replace the service check or the WireGuard firewall enforcement path. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "WireGuard, whose socket the kernel holds, offers the same allow" | agrees | Runtime learning does not replace the service check or the WireGuard firewall enforcement path. |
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
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Ze always starts. The configuration of one service never makes" | agrees | This action belongs to the essential firewall. It cannot be omitted as an optional listener. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "is superseded for the start: ze starts, that feature stays off" | agrees | No optional service acquires a kernel-only configuration. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "The essential services, which are the interfaces, the firewall, the FIB" | agrees | Invalid firewall rules fail the start. No rule is pruned. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "ze keeps only the management plane running" | agrees | Superseded on 2026-12-14. Existing service blocks and startup refusals remain in force. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "reaches the peers without the reactor lock" | agrees | No change to peer iteration. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "An incomplete BGP peer definition, an undecodable peer family" | agrees | No peer definition is changed. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "An accepted configuration commit retries every BGP neighbour" | agrees | No BGP retry behavior changes. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "This was chosen over comma text such as the port leaves use" | agrees | Group references remain members of the shared leaf-list. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "Table-0 MPLS ingress pushes flow through" | agrees | No MPLS changes. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "may name them with no definition" | agrees | The owner registers its source. No source-specific lookup is added to the config engine. |
| `docs/architecture/core-design.md` | Design decisions | shared policy and firewall contracts | "A BGP prefix-list entry may name an address group" | agrees | No change to prefix bounds. A prefix-list cannot follow this live source. |
| `docs/architecture/firewall/firewall-domain-group.md` | Design decisions | shared policy and firewall contracts | "Replace `firewall domain-group` with an address group" | agrees | The DNS source belongs to the policy group owner. No table-local DNS definition is introduced. |

| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "The pipe wins: a command path names the subject and stops" | agrees | The action changes configuration and kernel behavior only. It adds no command, pipe, plugin transport or registration dependency. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "Every pipe operation has a generic implementation that works on any answer" | agrees | The action changes configuration and kernel behavior only. It adds no command, pipe, plugin transport or registration dependency. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "reserve storage for its restart marker before it is needed" | agrees | The action changes configuration and kernel behavior only. It adds no command, pipe, plugin transport or registration dependency. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | The action changes configuration and kernel behavior only. It adds no command, pipe, plugin transport or registration dependency. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "continues to confine" | agrees | The action changes configuration and kernel behavior only. It adds no command, pipe, plugin transport or registration dependency. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "are declarative through configuration editing and" | agrees | The action changes configuration and kernel behavior only. It adds no command, pipe, plugin transport or registration dependency. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "they change the machine's state directly, in place of the Unix commands" | agrees | The action changes configuration and kernel behavior only. It adds no command, pipe, plugin transport or registration dependency. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "Each operational subject owns one rich, logically nested data tree" | agrees | The action changes configuration and kernel behavior only. It adds no command, pipe, plugin transport or registration dependency. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "are standard pipe commands across subjects" | agrees | The action changes configuration and kernel behavior only. It adds no command, pipe, plugin transport or registration dependency. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "fits the terminal horizontally" | agrees | The action changes configuration and kernel behavior only. It adds no command, pipe, plugin transport or registration dependency. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "Identity-keyed maps no longer exist" | agrees | The action changes configuration and kernel behavior only. It adds no command, pipe, plugin transport or registration dependency. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "Carry both fields with distinct meanings on all five commands" | agrees | The action changes configuration and kernel behavior only. It adds no command, pipe, plugin transport or registration dependency. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "Uniform route payload shape and pipe lookup" | agrees | The action changes configuration and kernel behavior only. It adds no command, pipe, plugin transport or registration dependency. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "declares one default selector" | agrees | The action changes configuration and kernel behavior only. It adds no command, pipe, plugin transport or registration dependency. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "names a view that command registers" | agrees | The action changes configuration and kernel behavior only. It adds no command, pipe, plugin transport or registration dependency. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "is refused by the dispatcher with a problem, a why and a fix" | agrees | The action changes configuration and kernel behavior only. It adds no command, pipe, plugin transport or registration dependency. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "the type of the key's value, and has its default key" | agrees | The action changes configuration and kernel behavior only. It adds no command, pipe, plugin transport or registration dependency. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "is a registered BGP address-family name only" | agrees | The action changes configuration and kernel behavior only. It adds no command, pipe, plugin transport or registration dependency. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | The action changes configuration and kernel behavior only. It adds no command, pipe, plugin transport or registration dependency. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/firewall` | "A command may not register a view" | agrees | The action changes configuration and kernel behavior only. It adds no command, pipe, plugin transport or registration dependency. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/firewall` | "Every engine operation names the message it carries or" | agrees | The action changes configuration and kernel behavior only. It adds no command, pipe, plugin transport or registration dependency. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/firewall` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | The action changes configuration and kernel behavior only. It adds no command, pipe, plugin transport or registration dependency. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/firewall` | "a plugin that only an optional dependency edge loads" | agrees | The action changes configuration and kernel behavior only. It adds no command, pipe, plugin transport or registration dependency. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/firewall` | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | The action changes configuration and kernel behavior only. It adds no command, pipe, plugin transport or registration dependency. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "A configured object whose name is the word of a child command" | agrees | The action changes configuration and kernel behavior only. It adds no command, pipe, plugin transport or registration dependency. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "is an IP form and only an IP form" | agrees | The action changes configuration and kernel behavior only. It adds no command, pipe, plugin transport or registration dependency. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config/yang` | "is pre-processing: it narrows the command's own data" | agrees | The action changes configuration and kernel behavior only. It adds no command, pipe, plugin transport or registration dependency. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | `internal/plugins/firewall/nft` | "On the Linux test server, a full dynamic set stops evaluation of the rule that tries to add a new key. A drop in that rule is skipped. A separate drop rule after the insertion in a dedicated chain still runs. Adding an existing key does not renew its timeout." | agrees | This experiment uses add. AC-3 requires update to renew the timeout. AC-8 repeats the capacity and verdict checks with update. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | `internal/plugins/firewall/nft` | "Ze's nftables backend submits the desired table changes in one netlink batch. nftables commits that batch as one ruleset change." | agrees | Known batch rejection preserves the previous table. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | `internal/plugins/firewall/nft` | "At each apply the nftables backend deletes every Ze table it is about to program that the kernel already holds, and adds it again in the same batch with its sets and their elements, so every named set is programmed whole from the configuration at every firewall apply." | agrees | This describes the present backend. AC-13 requires separating shared state from replaceable tables before enabling packet learning. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | `internal/plugins/firewall/nft` | "`flags-dynamic` and `flags-constant` are lowered to the kernel set's dynamic and constant flags and change nothing else in Ze: no rule the firewall lowers adds or updates a set element from the packet path, so the elements of a dynamic set come only from the configuration, and Ze never changes a constant set's elements after creation because it adds the whole table again at each apply." | agrees | Retain flag lowering and add a separate insertion expression. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | `internal/plugins/firewall/nft` | "Because each apply adds a set's elements again, a configured element timeout counts from the last firewall apply rather than from the commit that wrote it, and an element the kernel expired is programmed again at the next apply." | agrees | Configured timers restart on apply. Packet-learned entries have no configured keys to reinstall. |

## Data Flow

1. Resolve `@recent` from the delivered policy section. The same validation
   runs at commit, reload, start and offline. The existing backend verifier
   rejects an unsupported plane. The firewall holds boot on invalid rules.
2. Allocate the kernel set before emitting rules. Derive dynamic and timeout
   flags, size and timeout from the definition. Keys are individual hosts.
   Select only the configured packet family in an inet table. A destination
   selector reads the destination address, never the source.
   Resolve each dynamic descriptor against the shared group. For a mixed leaf
   such as `[ @recent @standby 10.0.0.0/8 ]`, retain the ordinary union
   (including any stored feeds under remote-group limits) alongside
   every applicable live handle. A placeholder adds no alternative.
   Per family jump once from the term to a source chain. Each matching
   source alternative uses goto to the destination chain. Each matching
   destination alternative uses goto to the common action chain. An
   absent side transfers unconditionally. A present side with no match
   returns to the next term. Use goto within this sequence so overlapping
   alternatives cannot retry the action. Test other predicates once,
   counters only after both sides succeed. Keep the original terminal
   semantics and reject an unrepresentable control transfer at verify.
   A stored-feed refresh must leave learned state live across all readers.
   The container check reports packet-dependent destinations as
   indeterminate, since learned keys change between packets.
3. Emit a dynamic-set update that inserts a new key or refreshes the
   existing deadline. A packet that does not match never inserts or refreshes.
   Enforce the terminal action even on a full set or duplicate insertion.
   Use the common action chain above, or jump directly to it for a term without live match alternatives.
   Its first rule performs only the insertion. Its next rule executes the
   original modifiers and verdict once, without testing the match again.
   Reject `limit-rate` with insertion at every gate and suggest moving
   the rate decision to a preceding chain. Never learn a packet that
   failed a rate condition. For a read-only dynamic match evaluate
   rate and other modifiers once in the common action chain.
   Separating insertion and verdict prevents saturation from skipping a drop and avoids repeating a
   stateful match. Generate a collision-checked chain name per term and
   family and include it in the same transaction. Allow accept, drop and
   reject. Refuse a control transfer whose return point would change, with
   the fix to split the term. Test the generated chain at the jump depth
   limit before publication.
4. Subsequent matches in all tables read the shared membership. A pre-apply refusal or confirmed batch rejection
   leaves the previous rules and membership in place. Reject unsupported
   backend operations with the group, table and required capability.
   On compensation switch back to the previous rules over retained state.
   After ambiguous receive overflow, reconcile the installed generation
   and live membership before retrying. Report uncertainty until readback
   establishes the outcome. Never flush the group to resolve uncertainty.

### Changed-Wire Census

**Search evidence:** Searched internal, pkg, cmd, test and docs for `add-to-group`, `flags-dynamic`, `lowerAction`. Positive control `internal/plugins/firewall/nft/lower_linux.go` `lowerAction`. The new fields have no existing carriers.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|---|---|---|---|---|
| `dynamic` and `add-to-group` | writer | operator, config clients, `firewall-dynamic-group.ci` | AC-1 through AC-7 | New optional nodes, existing terminal decisions preserved. |
| `dynamic` and `add-to-group` | reader | policy registration and `parseThenBlock` | AC-1 through AC-7 | New optional nodes, existing terminal decisions preserved. |
| Kernel set insertion | writer | nft backend `lowerAction` and `applySet` | AC-1 to AC-3 | Check the update operation, key and timeout for both insertion and renewal. |
| Kernel set insertion | reader | Linux nftables, `nft list ruleset` in the test fixture | AC-1 to AC-3 | Check the update operation, key and timeout for both insertion and renewal. |

## Risks & Assumptions

Verify insert, duplicate, expiry, family guard and full-set behavior on
Linux before enabling the action. Confirm the backend can encode the
set identifier, size and key width. The acceptance tests must fail if
a packet bypasses its intended terminal decision. An operator who needs
durability must use a configured group instead.

## Wiring Test

| Entry Point | → | Feature Code | Test |
|---|---|---|---|
| Matching packet on a term naming `@recent` | → | `parseThenBlock`, `lowerAction`, kernel set | `test/firewall/firewall-dynamic-group.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|---|---|---|---|
| AC-1 | Source insertion on a matching packet | The packet source appears in the named kernel set and the configured verdict is observed | A packet missing the match keeps its ordinary verdict. |
| AC-2 | Later packet from that source | The term matching `@recent` applies its verdict | Other senders keep their treatment. |
| AC-3 | Timeout 60 seconds. Insert in A at 0, refresh in C at 50 and read only in B at 90. | Every reader still matches at 60 and 109. At 110 the address expires everywhere and the fallback verdict applies. | A second address inserted only at 0 expires at 60. No read extends either deadline. |
| AC-4 | Unknown target | Commit names the missing group and suggests defining it under policy | Valid references in the running rules stay active. |
| AC-5 | Literal, static, placeholder or remote target | Commit identifies the target and suggests a dynamic group | Static matches still work. |
| AC-6 | IPv4-only action targeting IPv6 | Verification names both families and suggests a matching definition | Compatible IPv6 rules remain usable. |
| AC-7 | Destination selector | Only the destination appears and matches later packets | The source is unaffected because it was not selected. |
| AC-8 | Full set or duplicate key, accept and drop cases | Packet counters and actual verdict agree with the original action, and a full group refreshes an existing key without consuming a slot. A new key cannot displace it. | Other live entries keep their deadlines. |
| AC-9 | Table A learns a source, B only reads, C also writes. Exercise expiry, rebuild and rejected reload. | The next packet in B matches without a local insertion. A duplicate in C refreshes one shared slot. A new address in C matches in A and B. Expiry and rebuild outcomes agree everywhere. A pre-apply refusal or confirmed batch rejection preserves shared keys. Test post-apply rollback and ambiguous overflow. | Unrelated groups retain their own membership. A backend unable to share must refuse before apply. |
| AC-10 | Overlapping literals, placeholders, stored feeds and multiple live groups on both sides | Either alternative per side suffices. Require both sides, one counter increment and one action. A miss continues. | Verify both families and a source-only hit. |
| AC-11 | Insertion with `limit-rate` | Refuse before apply with the preceding-chain fix. | Rate limits on matches without insertion still run once. |
| AC-12 | Inverted learned group alone and beside a literal, before learning, after insertion and after last expiry | Require an empty group to match nobody, the learned host to miss and another host to match only during the live interval. Reject an incapable backend at verification. | The independent literal still matches. |
| AC-13 | Learn at second 0 with timeout 60. Commit an unrelated rule change at 20, refresh a stored feed, invert and roll back. Race a second key refresh with publication. | All readers retain the first key until 60 and no longer. The second key retains its refreshed deadline. Rollback restores the prior match polarity. An ambiguous result triggers readback without flushing either key. | A new family or a group recreated after committed deletion starts empty because its prior membership belongs to a different definition. |

## TDD Test Plan

- `TestDynamicRebuild` and the packet fixture prove AC-13 with two tables, including a concurrent insertion, expiry during apply, transaction failure, size reduction and a timeout edit. Resetting the timer or flushing the group must fail the test.
- `TestDynamicSlidingExpiry` uses a controlled clock for the AC-3 deadlines. The kernel fixture repeats the sequence with shorter intervals and probes on either side of expiry, with and without a full group. Plain add must fail the renewal test.
- `TestDynamicInversion` and the kernel fixture check AC-12, including expiry racing a packet, an inversion-only reload, rejected verify, successful rebuild and rollback to the previous polarity. Verify both polarities against a retained key without reinserting it.
- `TestDynamicGroupValidation` exercises all refusals, zero, one, maximum
  and maximum plus one for both bounds, and the absence of a writer anywhere. Accept a read-only table when another table writes.
- `TestLowerActionDynset` checks both field offsets, family guards, set
  handle, size, expiry, and terminal action ordering.
- `TestDynamicMixedMatches`, `TestDynamicRateGuard` and `TestDynamicApplyOutcome` cover AC-9 through AC-11 including injected backend failures. Run the overlapping packet cases in the kernel fixture too.
- `test/firewall/firewall-dynamic-group.ci` drives AC-1 through AC-3 and
  AC-7 through AC-9 with packet probes, counters and kernel readback.
- `test/parse/firewall-dynamic-group.ci` proves AC-4 through AC-6 offline
  and through a refused transaction. Removing the insertion must break AC-1.

## Subsystems changed
- `internal/core/policygroup` - typed live descriptors and capability check.
- `internal/component/firewall` - register the source, parse and validate actions, explain transient matches.
- `internal/plugins/firewall/nft` - lower the set and insertion.
- `test/firewall` - packet and kernel proofs.

## Design presentation

### What changes

An operator can ask the firewall to remember a packet address for a limited time.

### Before and after

1. Today a configured set does not learn from packets. Define `policy address-group recent { dynamic { family ipv4; timeout 60; size 4096; } }`. The first matching packet adds its source with `then { add-to-group { group @recent; field source; } accept; }`.
2. A second insertion 50 seconds later keeps the address live until second 110 in every referring table. A `source-address @recent` match alone never extends that time.

### Alternatives set aside

Independent membership would make the same name mean different things in different tables. Asynchronous copying could miss the next packet.

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|---|---|---|
| C-1 | Where learned addresses apply | Shared by all referring tables or independent per table | Shared, decision 11 of 2026-12-13 |
| C-2 | When the timeout starts | First insertion or most recent insertion | Most recent successful insertion, decision 12 of 2026-12-13 |
| C-3 | What a firewall rebuild does to learned addresses | Clear membership or preserve unexpired entries with their remaining time | Preserve remaining time across rule rebuilds. Design choice to prevent an unrelated commit changing packet decisions. |

## Implementation Steps

1. Wire registration, completion and validation with the packet test.
2. Add bounded insertion, both field selectors and kernel readback.
3. Exercise reload, saturation, expiry and shared membership across tables. Document capacity, sliding expiry and retention on rebuild in `docs/guide/firewall.md`.

## Work Not Done and Split Ownership

The 2026-10-22 portfolio split changes planning ownership only. Status, existing dependencies and recorded evidence are retained; no implementation, verification or closure is claimed. Original criteria below the historical boundary are provenance, not a second active owner. Historical implementation steps apply only to the owner assigned in this table. Every test, documentation and review obligation follows its behavior owner.

| Work | Implementation owner |
|------|----------------------|
| Original AC-1 through AC-7, packet-triggered insertion, action validation and action-inserted entry expiry | `plan/post-release/features/spec-firewall-dynamic-address-group.md` |
| Existing dynamic/timeout/constant flag parsing-to-apply fidelity, including `Dynamic`, `HasTimeout` and `Constant` lowering | `spec-firewall-dynamic-set-config-fidelity` (closed) |

Work assigned to `spec-firewall-dynamic-set-config-fidelity` is already closed and is not performed or closed by this spec. Implementation uses the original design constraints and evidence below only for this spec's owned behavior.

## Historical Combined Specification

The complete pre-split body follows, with headings nested one level. It preserves the former mixed Task, criteria, phases, decisions and evidence. It does not override the active ownership above.

### Post-Compaction Recovery

**Re-read these after context compaction:**
1. This spec file
2. `.claude/rules/planning.md`
3. `internal/plugins/firewall/nft/lower_linux.go` - `lowerAction` (rule action lowering)
4. `internal/plugins/firewall/nft/backend_linux.go` - `applySet` (named-set creation)
5. `internal/component/firewall/yang/ze-firewall-conf.yang` - `list set` and its flags

### Task

Ze firewall supports static named sets (address groups) and can match a packet
against them, but it cannot populate a set at runtime. There is no rule action
that adds a matched packet's source or destination address into a named set, so
patterns like automatic offender/blocklists (a rule observes traffic and inserts
the address into a group that later rules drop) are impossible. The nftables
`flags dynamic` / set-level timeout knobs already exist in config and parse, but
are dead on the apply path.

Add a firewall rule action that inserts the matched packet's source or
destination address into a named set at runtime (nftables `set update` /
`expr.Dynset`), and finish wiring the set-level dynamic/timeout flags so the
target set actually holds runtime entries with expiry.

### Required Reading

#### Architecture Docs
- [ ] `docs/architecture/core-design.md` - the canonical architecture reference: the design principles all new code follows
- [ ] `ai/rules/plugins.md` - firewall lowering is self-contained in the kernel backend.
  → Constraint: the new action registers as another `firewall.Action` case in `lowerAction`; no core change.
- [ ] `ai/rules/config.md`, `ai/rules/config.md` - the new rule-action leaf.
  → Constraint: the action names an existing `set`; validation must reject an unknown target set.

**Key insights:**
- The nftables primitive is `expr.Dynset` (emit `add @set { ip saddr }` / `{ ip daddr }`) in the rule's expression list.
- The target set must carry `flags dynamic` (and usually `flags timeout` + a default timeout) for the kernel to accept runtime insertion with expiry.
- Ze already models the flags (`SetFlagDynamic`/`SetFlagTimeout`/`SetFlagConstant`) and reads them back, but `applySet` only wires `Interval`.

### Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/firewall/nft/lower_linux.go` - `lowerAction` (lower_linux.go) switches over every action type (accept, drop, reject, jump, goto, masquerade, notrack, counter, log, limit, mark, connmark, dscp, tcp-mss, flow-offload, snat, dnat, redirect). There is no set-update / add-to-group action and no `expr.Dynset` anywhere in the package.
- [ ] `internal/plugins/firewall/nft/backend_linux.go` - `applySet` (backend_linux.go+) builds the kernel `nftables.Set` but the struct literal (:217-222) sets only `Interval`; it never sets `Dynamic`/`HasTimeout`/`Constant`. The comment at :234 claims the timeout flag is applied "at set construction above", which the literal does not do.
- [ ] `internal/component/firewall/yang/ze-firewall-conf.yang` - `list set` (ze-firewall-conf.yang) with `flags-timeout`/`flags-constant`/`flags-dynamic` containers (:653-663) that parse into model flags but are inert on apply.

**Behavior to preserve:**
- Static named sets, `@set` matching, and per-element values/timeouts keep working unchanged.
- All existing rule actions and their lowering are untouched.
- A set without the dynamic flag behaves exactly as today.

**Behavior to change:**
- A new rule action lowers to `expr.Dynset` populating a named set with `ip saddr`/`ip daddr`.
- `applySet` wires `Dynamic`/`HasTimeout`/`Constant` onto the kernel set so runtime entries (with expiry) are accepted.

### Data Flow (MANDATORY)

#### Entry Point
- Config: a new rule action naming a target `set` and a source/destination selector (which address to insert).
- Config: an existing `set` marked `flags-dynamic` (and typically `flags-timeout` + default timeout).

#### Transformation Path
1. The rule action parses into a new `firewall.Action` value carrying the target set name and the saddr/daddr selector.
2. Validation confirms the named set exists and is a compatible ipv4/ipv6 type and is flagged dynamic.
3. `applySet` creates the kernel set with `Dynamic`/`HasTimeout` so it can hold runtime entries with a default timeout.
4. `lowerAction` emits `expr.Dynset` (plus the payload load for saddr/daddr) so a matching packet inserts its address into the set.
5. Later rules match `@set` as they already do; entries expire per the set timeout.

#### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config ↔ firewall model | new action → `firewall.Action` with set + selector | [ ] |
| Model ↔ kernel backend | `lowerAction` emits `expr.Dynset` | [ ] |
| Backend ↔ kernel | `applySet` sets `Dynamic`/`HasTimeout` on `nftables.Set` | [ ] |

#### Integration Points
- `internal/component/firewall/yang/ze-firewall-conf.yang` - new rule-action leaf in the `then` block.
- `internal/component/firewall/model.go` - new `Action` type (target set + selector).
- `internal/component/firewall/config.go` - parse the action.
- `internal/component/firewall/validate.go` - reject unknown/incompatible/non-dynamic target set.
- `internal/plugins/firewall/nft/lower_linux.go` - `lowerAction` case emitting `expr.Dynset`.
- `internal/plugins/firewall/nft/backend_linux.go` - wire `Dynamic`/`HasTimeout`/`Constant` in `applySet`.

#### Architectural Verification
- [ ] No bypassed layers (runtime insertion goes through the kernel backend like every other action)
- [ ] No unintended coupling (the action names a set by string; no cross-package pointer)
- [ ] No duplicated functionality (reuse the existing set model and matching)
- [ ] Registration over hardcoding - the new action is another `firewall.Action` case in `lowerAction`; no per-feature field added to a core/shared package.

### Risks & Assumptions

#### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The vendored `google/nftables` exposes `expr.Dynset` | package already imports `expr` | need a raw-expr fallback | check the lib API during audit | unvalidated |
| A-2 | `nftables.Set` exposes `Dynamic`/`HasTimeout` fields the readback already reads | readback_linux.go maps them | apply cannot set the flags | audit the struct | unvalidated |
| A-3 | A dynamic set needs a default timeout to be useful | nftables semantics | entries never expire | require/derive a set timeout | unvalidated |

#### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Inserting into a non-dynamic set errors at commit | kernel rejects `add @set` | validate the set is `flags-dynamic` before apply |
| R-2 | Unbounded set growth without a timeout | set fills memory | require flags-timeout + default timeout for dynamic-populated sets |
| R-3 | ipv4 action targeting an ipv6 set (or vice versa) | type mismatch at apply | validate set-type vs rule family |

### Wiring Test (MANDATORY)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| rule action add-to-group (source) on match | → | `lowerAction` emits `expr.Dynset` saddr | `test/ci/firewall-dynamic-group.ci` |
| target set `flags-dynamic` | → | `applySet` sets `Dynamic`/`HasTimeout` | `test/ci/firewall-dynamic-group.ci` |

### Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | rule matches, action adds source to group | matched src appears in the named set |
| AC-2 | later rule matches `@group` | subsequent traffic from that src is actioned |
| AC-3 | set has `flags-timeout` + timeout | runtime entry expires after the timeout |
| AC-4 | action targets an unknown set | commit rejected with a clear error |
| AC-5 | action targets a non-dynamic set | commit rejected with a clear error |
| AC-6 | ipv4 action targeting ipv6 set | commit rejected (family mismatch) |
| AC-7 | destination selector variant | matched dst inserted instead of src |

### End-to-End User Stories (MANDATORY for new features)

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | builds an auto-blocklist: one rule adds offenders to a group, another drops the group | action → `expr.Dynset` → dynamic set → `@set` match | `test/ci/firewall-dynamic-group.ci` |

### 🧪 TDD Test Plan

#### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestLowerActionDynset` | `internal/plugins/firewall/nft/lower_linux_test.go` | add-to-group lowers to `expr.Dynset` saddr/daddr | |
| `TestApplySetDynamicFlags` | `internal/plugins/firewall/nft/backend_linux_test.go` | `applySet` sets Dynamic/HasTimeout | |
| `TestValidateAddToGroupTarget` | `internal/component/firewall/validate_test.go` | unknown/non-dynamic/family-mismatch rejected | |

#### Boundary Tests (MANDATORY for numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| set timeout (seconds) | 0..uint32 | 4294967295 | - | overflow rejected |

#### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `firewall-dynamic-group` | `test/ci/firewall-dynamic-group.ci` | offender auto-added to group, then dropped; entry expires | |

#### Interop Tests (MANDATORY for protocol features)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| N/A - kernel nftables feature; validated by functional test | - | - | dynamic set population is a kernel behaviour | - |

#### Future (if deferring any tests)
- None planned.

### Files to Modify
- `internal/component/firewall/yang/ze-firewall-conf.yang` - add the add-to-group rule action
- `internal/component/firewall/model.go` - new `Action` type (target set + saddr/daddr selector)
- `internal/component/firewall/config.go` - parse the action
- `internal/component/firewall/validate.go` - validate target set exists, is dynamic, family matches
- `internal/plugins/firewall/nft/lower_linux.go` - `lowerAction` case emitting `expr.Dynset`
- `internal/plugins/firewall/nft/backend_linux.go` - wire `Dynamic`/`HasTimeout`/`Constant` in `applySet`

#### Integration Checklist
| Integration Point | Needed? | File |
|-------------------|---------|------|
| YANG schema (new action) | [ ] yes | `ze-firewall-conf.yang` then-block; `ai/rules/config.md` |
| Functional test | [ ] yes | `test/ci/firewall-dynamic-group.ci` |

#### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature? | [ ] yes | `docs/features.md` |
| 2 | Config syntax changed? | [ ] yes | `docs/guide/configuration.md` |

### Files to Create
- `test/ci/firewall-dynamic-group.ci` - functional test
- (unit tests extend existing test files)

### Implementation Steps

#### /implement Stage Mapping
| /implement Stage | Spec Section |
|------------------|--------------|
| 1. Read spec | This file |
| 3. Wiring phase | Wiring Test table |
| 4. Implement (TDD) | Implementation Phases below |

#### Implementation Phases
1. **Phase: Wiring (MANDATORY FIRST)** - add the rule-action leaf + `Action` type (parsed, unused); failing `test/ci/firewall-dynamic-group.ci`.
2. **Phase: Set flags** - wire `Dynamic`/`HasTimeout`/`Constant` in `applySet`; fix the misleading comment.
   - Tests: `TestApplySetDynamicFlags`
3. **Phase: Action lowering** - `lowerAction` case emitting `expr.Dynset` for saddr/daddr.
   - Tests: `TestLowerActionDynset`
4. **Phase: Validation** - reject unknown/non-dynamic/family-mismatch target set.
   - Tests: `TestValidateAddToGroupTarget`
5. **Functional test** - auto-blocklist end to end incl. expiry.
6. **Full verification** → `./le verify current mode full`
7. **Complete spec** → audit, learned summary, two-commit closure.

#### Critical Review Checklist (/implement stage 6)
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N implemented with file:line |
| Correctness | Dynset targets the right set; flags wired; expiry works; non-dynamic rejected |
| No dead knobs | flags-dynamic/timeout now reach the kernel (comment matches code) |
| Registration over hardcoding | new action is a `lowerAction` case; no core/shared change |

#### Deliverables Checklist (/implement stage 10)
| Deliverable | Verification method |
|-------------|---------------------|
| action lowering | `go test ./internal/plugins/firewall/nft -run Dynset` |
| set flags | `go test ./internal/plugins/firewall/nft -run DynamicFlags` |
| functional | `test/ci/firewall-dynamic-group.ci` |

#### Security Review Checklist (/implement stage 11)
| Check | What to look for |
|-------|-----------------|
| Resource bounds | dynamic set requires a timeout to bound growth |
| Input validation | target set name validated; family match enforced |

### Mistake Log
#### Wrong Assumptions
| What was assumed | What was true | How discovered | Impact |
|------------------|---------------|----------------|--------|

### Design Insights
<!-- LIVE -->

### Implementation Summary
#### What Was Implemented
- (fill during implementation)

### Review Gate

<!-- BLOCKING (ai/rules/planning.md Review Gate). Filled by /ze-implement's /ze-review gate: -->
<!-- the final review before closure, run AFTER the inline critical/security/doc reviews, over the complete diff. -->
<!-- Every BLOCKER and ISSUE (severity > NOTE) must be fixed, then re-run /ze-review. -->
<!-- Loop until the review returns 0 BLOCKER/0 ISSUE (only NOTEs, or nothing). Paste the final clean run. -->
<!-- NOTE-only findings do not block — record them and proceed. -->

#### Run 1 (initial)
| # | Severity | Finding | Location | Action |
|---|----------|---------|----------|--------|
|   | BLOCKER / ISSUE / NOTE | [what /ze-review reported] | file:line | fixed in <commit/line> / deferred (id) / acknowledged |

#### Fixes applied
- [short bullet per BLOCKER/ISSUE, naming the file and change]

#### Run 2+ (re-runs until clean)
<!-- Add a new block per re-run. Final run MUST show zero BLOCKER/ISSUE. -->
| # | Severity | Finding | Location | Action |
|---|----------|---------|----------|--------|

#### Final status
- [ ] `/ze-review` re-run shows 0 BLOCKER, 0 ISSUE
- [ ] All NOTEs recorded above (or explicitly "none")

### Checklist

#### Goal Gates (MUST pass)
- [ ] AC-1..AC-7 all demonstrated
- [ ] End-to-End User Stories: every story has a working path and passing test
- [ ] Wiring Test table complete
- [ ] `/ze-review` gate clean
- [ ] `./le verify worktree` passes
- [ ] Feature code integrated (`internal/*`)
- [ ] Documentation Update Checklist answered

#### Quality Gates (SHOULD pass)
- [ ] Implementation Audit complete

#### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (set timeout)
- [ ] Functional tests for end-to-end behavior

### Work Inherited From a Deferral Row

<!-- The deferral directory was deleted on 2026-09-05. A row that named this spec as
     its destination is reproduced here, so the item and the reasoning behind it
     survive the directory. Each row is outstanding work this spec owns. -->

#### From `firewall-remote-group.md`, 2026-08-02

Deferred by spec-firewall-remote-group.

Packet-triggered set population through nftables `dynset`, and finishing the inert `flags-dynamic` lowering
