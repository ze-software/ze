# Spec: bridge-member-removal-never-detaches-port

| Field | Value |
|---|---|
| Status | in-progress |
| Priority | P1 |
| Subsystem | forwarding |
| Release reason | Bridge membership must follow a committed removal so the old bridge stops forwarding on that port. |
| Scope | config |
| Depends | - |
| Phase | 1/1 |
| Handoff | - |
| Updated | 2026-12-28 |

## Task

Bridge membership must follow a committed removal so the old bridge stops forwarding on that port. Use one Linux commit to check the resulting kernel masters. Keep the registered bridge implementation when it meets the contract.

## Required Reading

- `ai/doors/system.md`, `internal/component/iface/README.md` and `internal/plugins/iface/README.md`
  → Constraint: the kernel backend applies the operator's committed configuration.
- `docs/architecture/iface/management.md` and `docs/architecture/testing/ci-format.md`
  → Decision: exercise the normal transaction and examine the links in its network namespace.

## Current Behavior

The 2026-10-03 report described a missing comparison by inspection. Commit `9a0f99601e` added `releaseRemovedBridgeMembers`. The apply calls it before adding members. The previous and current bindings are compared by device. If a prior binding cannot be resolved, the code skips it. If only the new binding is absent, the previous port is eligible for release. The bridge member definition in `ze-iface-conf.yang` requires that release and defers an absent match. The test checks a real commit, with the VPP adapter covered separately by TestVPPBridgeDomainLifecycleAndAdopt. No live VPP result is assumed.

## Existing Mechanisms

| Mechanism | Where | Current role | Use |
|---|---|---|---|
| Membership difference | `config_bond_apply.go`, `releaseRemovedBridgeMembers` | Resolves the old and new members, skips retained and foreign ports and journals restoration | Drive the existing path with a removed, moved and newly unbound member. |
| Backend detach | `netlink/bridge_linux.go` and `vpp/bridge.go` | `BridgeDelPort` removes the Linux master or looks up the VPP domain and disables membership | Check Linux links directly and run the existing VPP backend unit test. |
| Whole bridge removal | `operation.go`, `applyIfaceOperation` | Removes a managed bridge with its own journal | Check the old port after deleting its bridge. |
| Selector lookup | `interface_targets.go`, `device` | Reports an unbound member without substituting the logical name | Keep a declared selector and change its target to absent hardware. |
| Session editor | `test/reload/source-access-reload.ci` | Edits a running configuration over SSH and waits for commit success | Reuse the same fixture and completion signal. |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|---|---|---|---|---|---|
| `docs/architecture/iface/management.md` | Two layers, not one flat list | Interface model | "A VLAN unit creates a real OS subinterface" | agrees | Kernel names are observed in the test namespace. |
| `standards/rfc/short/rfc9915.md` | Compliance Checklist | Link removal | "[RFC9915-11.2-2] [MUST] Clients and servers using this type of DUID MUST store the DUID-LLT in stable storage and MUST continue to use this DUID-LLT even if the network interface used to generate the DUID-LLT is removed." | agrees | Device removal does not clear DHCP identity. No DHCP client or DUID-LLT is introduced. |
| `docs/features/interfaces.md` | Design decisions | 2026-11-22 | "`ze init` claims every discovered device" | agrees | The test reads kernel links and leaves administrative state and discovery alone. |
| `docs/features/interfaces.md` | Design decisions | 2026-11-22 | "`ze init --confirm` takes only an" | agrees | The test reads kernel links and leaves administrative state and discovery alone. |
| `docs/features/interfaces.md` | Design decisions | 2026-12-06 | "Interface admin state (`up`/`down`), MTU, MAC" | agrees | The test reads kernel links and leaves administrative state and discovery alone. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | 2026-12-02 | "Ze excludes BGP route-flap dampening (RFC" | agrees | Only daemon commit and link lifetime are under test. No BGP peer is configured. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | 2026-11-22 | "Interface and neighbor change re-advertisement runs" | agrees | Only daemon commit and link lifetime are under test. No BGP peer is configured. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | 2026-11-30 | "The unit of an interface or" | agrees | Only daemon commit and link lifetime are under test. No BGP peer is configured. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | 2026-11-30 | "A peer's link scope is published" | agrees | Only daemon commit and link lifetime are under test. No BGP peer is configured. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | 2026-12-24 | "A commit that removes an address" | agrees | Only daemon commit and link lifetime are under test. No BGP peer is configured. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | 2026-12-24 | "The loss of its local address" | agrees | Only daemon commit and link lifetime are under test. No BGP peer is configured. |
| `docs/architecture/core-design.md` | Design decisions | 2026-11-23 | "A commit fails when it configures" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-11-23 | "A configuration that holds such a" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-11-23 | "The VPP firewall verifier, not a" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-11-23 | "Every data-plane selector names the plane" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-12-04 | "Egress export chains configure next-hop rewriting" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-11-23 | "Within an export chain, explicit next-hop" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-12-04 | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-11-23 | "Every automatic filter-chain member Ze inserts" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-11-26 | "Ze always starts. The configuration of" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-11-26 | "The rule of 2026-11-23 above, that" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-11-29 | "The two rows of 2026-11-26 above" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-11-30 | "Each plugin registers its own implied" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-11-30 | "When a plugin whose `mandatory` value" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-12-14 | "Keep existing plugin failure handling. This" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-11-30 | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`)" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-12-18 | "The two reactor commands that write" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-12-01 | "An incomplete BGP peer definition, an" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-12-01 | "An accepted configuration commit retries every" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-12-04 | "A firewall term's `source-address` and `destination-address`" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-11-28 | "Table-0 MPLS ingress pushes flow through" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-12-09 | "Ze provides the built-in `admin` and" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-12-11 | "A BGP prefix-list entry may name" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-12-22 | "Ze accepts by default a second" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-12-23 | "Ze never starts with a policy" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-12-24 | "The two 2026-11-26 and 2026-11-29 rows" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/core-design.md` | Design decisions | 2026-12-27 | "By default a long-lived stale route" | agrees | The test drives the registered interface plugin through the normal daemon commit path. It changes no engine or policy behaviour. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-08-21 | "The pipe wins: a command path" | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-11-30 | "A pipe operation works on the answer of the command before it." | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-01 | "When BGP graceful restart is enabled," | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-06 | "In `\| text` and `\| table` output," | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-08 | "`show bgp peer` and `show bgp family`" | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-06 | "Interface admin state (`up`/`down`), MTU, MAC" | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-08 | "The shell commands `ze interface up`," | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-07 | "Each operational subject owns one rich," | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-07 | "`\| status` and `\| summary` are" | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-07 | "Human rendering (`\| text` and `\| table`)" | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-08 | "Identity-keyed maps no longer exist in" | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-11-24 | "`peer` vs `address` field names across" | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-17 | "Uniform route payload shape and pipe" | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-09 | "Every command that has `\| limit`" | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-09 | "When the one word typed after" | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-09 | "A word left over after a" | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-10 | "Every command declares, for each of" | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-10 | "On `show bgp` and `show bgp rib`," | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-13 | "Before the first release Ze owes" | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-10 | "A command may not register a" | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-11 | "A configured object whose name is" | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-12 | "The one word typed after `show bgp rib`" | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-12 | "`\| limit` is pre-processing: it narrows" | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-14 | "The BGP peers are their own" | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-14 | "`show bgp peer` answers the peer" | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-14 | "`show bgp \| summary` answers the" | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-14 | "In `\| text` and `\| table`," | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-15 | "A transition row of `show bgp peer \| history`" | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-17 | "Every operational JSON key and every" | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-19 | "On `show bgp peer`, the default" | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-19 | "Thomas said (voice-transcribed) “we also want" | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-19 | "On `show bgp peer`, `\| limit asn 65001`" | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-19 | "On `show bgp peer`, `name` selects" | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | 2026-12-21 | "A named commit holds announcements through" | agrees | Only existing commands are invoked. No command registration, selection or answer changes. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | 2026-12-08 | "The token-position rule for operational commands" | agrees | The existing editor grammar and command tree are used unchanged. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | 2026-12-01 | "The BGP Egress Peer Engineering and" | agrees | The existing editor grammar and command tree are used unchanged. |
| `docs/architecture/api/process-protocol.md` | Design decisions | 2026-11-23 | "Every engine operation names the message" | agrees | The test observes the kernel after a commit and changes no plugin messages. |
| `docs/architecture/api/process-protocol.md` | Design decisions | 2026-11-25 | "Engine-to-plugin event delivery never drops events" | agrees | The test observes the kernel after a commit and changes no plugin messages. |
| `docs/architecture/api/process-protocol.md` | Design decisions | 2026-11-28 | "At boot, a plugin that only" | agrees | The test observes the kernel after a commit and changes no plugin messages. |
| `docs/architecture/api/process-protocol.md` | Design decisions | 2026-12-06 | "Narrow exception to the 2026-11-23 bus-filter" | agrees | The test observes the kernel after a commit and changes no plugin messages. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-01 | "we should use/store the hash of" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-01 | "A fresh download generates the built-in" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-02 | "The interactive CLI and config editor" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-10-12 | "The settings a client gives feature" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-11-24 | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`):" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-11-24 | "BFD client grammar across BGP, OSPFv2/OSPFv3," | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-08 | "A session editor (SSH, attached console)" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-08 | "The adoption offer is by identity" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-08 | "Adopting requires the `config set` permission," | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-08 | "Only the sessions of the same" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-09 | "The config editor's session verbs are" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-11 | "The allow and deny source lists" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-11 | "WireGuard, whose socket the kernel holds," | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-11 | "`policy { address-group <name> }` is" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-11 | "Refuse the commit: a deny, drop" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-11 | "One keyword, `none`, may stand alone" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-11 | "A deny, drop or reject rule" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-11 | "The row above that begins "One" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "Every named definition a config references" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "An address group names each source" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "A list may name a defined" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "Keep `address-group` with `cidr`, `port-group` with" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "A nonempty group with no address" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "The longest matching prefix wins across" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "Equal-length matches on both service lists" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "A management access change that would" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "Protect the entire `policy` root against" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "Investigate chained set lookups and XFRM" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "An address group has at most" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "An address group `url` accepts HTTP" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "Use the group-level `invert yes` modifier" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "`invert yes` applies to `cidr`, `dns`," | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-14 | "The 2026-12-12 row above is narrowed" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-18 | "Add `policy { address-pair-group <name> { pair <id> { source <cidr\|host>; destination <cidr\|host>; } } }`" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-18 | "Add `external` as a 6th mutually" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-20 | "The two 2026-12-18 rows above are" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-21 | "When the same YANG structure or" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-21 | "Use `tcp-mss` for the fixed MSS" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-22 | "Every service that contacts a configured" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-22 | "The source address of the row" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-22 | "Ze has no built-in server. It" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-22 | "An IPsec peer that Ze connects" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-22 | "Completion lists the well-known public DNS" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-24 | "On a service that binds its" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-24 | "The 2026-12-12 `policy` root protection row" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-27 | "The shared draft of the session" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-27 | "Pending changes carry no numbers: a" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-27 | "When Ze cannot tell what the" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-27 | "An entry renamed, saved, and renamed" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-27 | "When you delete an entry in" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-27 | "`discard saved all` clears a shared" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-27 | "`discard force <path>` confirms a discard" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-27 | "Resuming a session that clashes with" | agrees | The running daemon validates the candidate through the normal editor. The test adds no schema or editor behaviour. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | 2026-12-01 | "With no daemon running, a command" | agrees | The fixture uses the installed interface backend through its existing registration. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | 2026-12-25 | "Every Ze routing plugin (`bgp`, `bgp-rib`," | agrees | The fixture uses the installed interface backend through its existing registration. |
| `docs/architecture/fleet-config.md` | Design decisions | 2026-11-23 | "A reload that changes the certificate" | agrees | The test commits locally and does not change managed delivery. |
| `docs/architecture/fleet-config.md` | Design decisions | 2026-11-25 | "Thomas chose “Allow first provisioning and" | agrees | The test commits locally and does not change managed delivery. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-11-23 | "Ze refuses to run VPP unmanaged." | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-11-23 | "Ze knows how to manage and" | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-11-23 | "After a failure, when the VPP process is alive," | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-11-23 | "When VPP could have crashed or stopped forwarding," | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-11-23 | "One timer: the alive test and" | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-11-23 | "As soon as a loss is declared," | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-11-23 | ""Recovered" has exactly two forms. (1)" | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-11-23 | "Blackholing during the restart is accepted." | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-11-23 | "systemd configuration: Ze cannot be sure" | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-11-23 | "Two limits. The alive test and" | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-11-23 | "Form (1) adopts on the presence" | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-11-23 | "A recovery deadline and a crash-loop" | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-11-23 | "After a withdrawal Ze keeps retrying" | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-11-23 | "The VPP loss itself triggers no" | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-12-24 | "Ze's own VPP started outside `ze-vpp@<release>.service`" | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-12-24 | "Ze's own VPP build is always shipped" | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-11-28 | "Ze starts only its own VPP," | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-11-28 | "Every Ze patch is ported to" | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-11-28 | "Every appliance image carries Ze's VPP," | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-11-28 | "The DEB "built the usual Debian" | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-11-28 | "VPP is post-release. The first release" | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-12-24 | "Ze starts VPP only in a" | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-12-24 | "Who starts VPP and which VPP" | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-12-24 | "On a Linux server the `ze`" | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-12-24 | "Without Ze's own VPP, Ze refuses" | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-12-24 | "A DEB, an RPM and every" | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-12-24 | "Ze does not work with a" | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-12-24 | "The time between two tries to" | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-12-24 | "After a withdrawal for repeated crashes," | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-12-28 | "Ze detects how to start VPP," | agrees | The test runs on Linux with the kernel backend. It makes no VPP support claim. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | 2026-12-28 | "When a new Ze finds the VPP that an older Ze release started" | agrees | The kernel test starts no VPP process and makes no change to upgrades. |
| `docs/architecture/provisioning/image-server.md` | Design decisions | 2026-12-22 | "An enabled image server names the" | agrees | The daemon serves no images in this test. |
| `docs/architecture/update-building.md` | Design decisions | 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop" | agrees | The guest uses the existing build with no update changes. |
| `docs/architecture/update-building.md` | Design decisions | 2026-11-30 | "A condition-flip rebuild of a direct" | agrees | The guest uses the existing build with no update changes. |
| `docs/architecture/config/syntax.md` | Design decisions | 2026-12-04 | "The short form at the edge" | agrees | The existing syntax is used without parser changes. |
| `docs/architecture/config/syntax.md` | Design decisions | 2026-12-04 | "A list the printer groups into" | agrees | The existing syntax is used without parser changes. |
| `docs/architecture/config/syntax.md` | Design decisions | 2026-12-05 | "A validation hint whose line is" | agrees | The existing syntax is used without parser changes. |
| `docs/architecture/config/syntax.md` | Design decisions | 2026-12-05 | "A deactivated list entry never shares" | agrees | The existing syntax is used without parser changes. |
| `docs/architecture/config/syntax.md` | Design decisions | 2026-12-08 | "`ze config edit -f` refuses a" | agrees | The existing syntax is used without parser changes. |
| `docs/architecture/config/syntax.md` | Design decisions | 2026-12-18 | "`connection md5` of a BGP peer," | agrees | The existing syntax is used without parser changes. |
| `docs/architecture/config/syntax.md` | Design decisions | 2026-12-23 | "A BGP configuration where the address" | agrees | The existing syntax is used without parser changes. |
| `docs/architecture/config/syntax.md` | Design decisions | 2026-12-25 | "A duplicate watchdog route, or a" | agrees | The existing syntax is used without parser changes. |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | 2026-12-27 | "Every `policy route` rule must declare" | agrees | No policy route changes are made. |

## Data Flow

SSH editor → daemon commit → interface plugin → kernel backend → Linux link state.
A separate process in the same test namespace observes the resulting links.

## Risks & Assumptions

| ID | Assumption | Basis | Check | Status |
|---|---|---|---|---|
| A-1 | The guest can create the required devices | Linux kernel backend and net-admin grant | The initial link queries found all seven ports and all three bridge masters. | confirmed |

| ID | Risk | Mitigation |
|---|---|---|
| R-1 | A missing port could look detached or an initially unused port could appear to have been released. | Assert the initial kernel state and a surviving control after the commit. |

## Wiring Test

| Entry point | → | Feature code | Test |
|---|---|---|---|
| SSH editor commit | → | Interface configuration apply and Linux netlink backend | `test/reload/iface-bridge-member-release.ci` |

## Acceptance Criteria

| AC ID | Input or condition | Expected behavior |
|---|---|---|
| AC-1 | Remove a member from a bridge that stays configured | The commit succeeds. The port survives with no master and the retained port stays attached. |
| AC-2 | Move another port to a different bridge | The port has the destination as its only kernel master after the commit. |
| AC-3 | A declared member now selects absent hardware | The old device is released, the missing binding is deferred, and no logical name is used as a substitute. |
| AC-4 | Delete an entire bridge | The bridge disappears, its surviving port has no master and other bridges keep their ports. |

## 🧪 TDD Test Plan

Use a compiler overlay to omit the bridge release. Require the stale kernel master to fail the same test that passes on the ordinary build. Run the draft, stress it in Linux, then run the promoted test. No wire protocol changes.

## Subsystems changed

- `internal/component/iface/` owns the existing implementation under test. Change it only if the regression fails.
- `test/reload/` adds the Linux commit regression.

### Integration Checklist

| Surface | Applies | Reason |
|---|---|---|
| Daemon and kernel | Yes | Drive the current editor, interface plugin and netlink backend. |
| Commands, YANG, SDK, diagnostics | No | No interface changes. |

### Documentation Update Checklist

| Surface | Applies | Evidence |
|---|---|---|
| Feature declaration | Yes | Add the Linux test to Real-path tests in `features/interfaces.md` and close the bridge entry in Defect review. |
| Operator guides, commands, configuration, API, SDK, architecture, test infrastructure, protocols, comparisons, website and wiki | No | The new test uses existing syntax, a registered fixture and kernel operations. No behavior changed. |

### Public Pages

Operators see no change. The feature declaration records the new evidence.

## Design presentation

### What changes

Use one Linux commit to check the resulting kernel masters. Keep the registered bridge implementation when it meets the contract.

### Before and after

1. An operator removes a member. The original report described a stale master on the port. The current apply releases the old port and leaves the bridge and its remaining members intact.

### Alternatives set aside

| Alternative | Why set aside |
|---|---|
| Detach every port and rebuild membership | A retained port would be needlessly disrupted. The previous and next resolved sets already identify which ports left. |

### Documents departed from

None.

### Choices for Thomas

None.

## Implementation Steps

1. Exercise the removal through the SSH editor. Check both commit acknowledgement and the kernel state.
2. Prove discrimination and repeat the case under load. Review the promoted test against the existing producer.

### Deliverables Checklist

| Deliverable | Verification method |
|---|---|
| Linux regression | Run `test/reload/iface-bridge-member-release.ci` in QEMU, including the draft stress run. |

### Security Review Checklist

| Boundary | Verification method |
|---|---|
| Guest isolation | The fixture uses disposable guest links, synthetic credentials and a loopback listener. |

### Critical Review Checklist

| Check | What to verify |
|---|---|
| AC-1 and AC-4 | Assert each original master and each surviving port, including the ports whose masters go away. |
| AC-2 and AC-3 | Observe the new master and the former selector target by device name. Confirm that the candidate really changed. |
| Safety | Preserve membership of controls. Use disposable guest links, assigned ports and the journal. |

## Owned journal rows

None.

## Implementation Summary

### What Was Implemented

The new Linux test uses one SSH commit to remove a port, move another,
change a hardware selector and delete a bridge. It reads each port with
`ip link show dev` before and after the commit, while the daemon runs.

### Bugs Found/Fixed

Commit `9a0f99601e` already added the release step. The test reproduced a
stale master only when a compiler overlay skipped the release of `zbfree`.
No change to the daemon was necessary.

### Documentation Updates

The Real-path tests and Defect review rows of `features/interfaces.md` record
the evidence. Row 34 in `plan/records/release-user-defects-by-impact.md`
closes the report. The pages below describe the same behavior as before.

`./le doc check all` failed outside this change. The wiki command catalog
differed from the live catalog, the configuration guide still named
`listen_override.go`, and two journal entries referred to rule files
absent from HEAD.

### Deviations from Plan

None. The VPP adapter has unit coverage only in this check.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|-----------------------|----------------|--------|
| approach | The draft used `set` for the destination member list. | That replaced the list and removed the control port. | The check for `zbpeer` failed. | Insert `zbmove` after `zbpeer` and keep the control assertion. |
| approach | The original checklist excluded the feature declaration. | The declaration kept an open defect and lacked the new test. | The search for the spec path found the Defect review row. | Correct both rows in this change. |

## Implementation Audit

### Requirements from Task

| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Check membership after one Linux commit | Done | `test/reload/iface-bridge-member-release.ci` | The editor waits for the commit reply before the second set of queries. |
| Keep the existing implementation if correct | Done | `config_apply.go`, `applyConfigPass` | It calls `releaseRemovedAggregatorMembers` before `enslaveBridgeMembers`. |

### Acceptance Criteria

| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `config_bond_apply.go`, `releaseRemovedBridgeMembers` | `netlink/bridge_linux.go`, `BridgeDelPort` clears the master of the departing device. |
| AC-2 | Done | `config_bridge_members.go`, `enslaveBridgeMembers` | `BridgeAddPort` sets the destination as master after release. |
| AC-3 | Done | `config_apply.go`, `bindDevices` and `deviceFor` | A missing target has an empty binding. `enslaveBridgeMembers` warns and skips it. |
| AC-4 | Done | `instance_operation.go`, `removeWhole` | With no named instance, `operation.go`, `applyIfaceOperation` calls `deleteDevice` for the bridge. |

### Tests from TDD Plan

| Test | Status | Location | Notes |
|------|--------|----------|-------|
| Omit release, then use the normal build | Done | Linux draft, sequence 11 | The overlay left `master zbmain` on `zbfree`. The same test passed on the normal build. |
| Repeat and promote | Done | `test/reload/iface-bridge-member-release.ci` | The draft passed all 80 iterations with four workers and separate network namespaces. The promoted test passed once. |

### Files from Plan

| File | Status | Notes |
|------|--------|-------|
| `test/reload/iface-bridge-member-release.ci` | Done | The fixture and the kernel observations are in one case. |

### Audit Summary

All nine items are complete. None were partial, skipped or changed.

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Prove the committed membership on Linux | Functional | The guest ran `le test qemu all test test/reload/iface-bridge-member-release.ci` and reported `PASS 100 iface-bridge-member-release`. The same draft failed at step 31, sequence 11, with the old master present when the overlay bypassed `releasePort` for `zbfree`. |
| Verify the existing implementation | Unit | The focused `./le test unit pkg` run passed in `internal/component/iface` and `internal/plugins/iface/vpp`, including the bridge selector cases and `TestVPPBridgeDomainLifecycleAndAdopt`. No VPP daemon was tested. |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/bridge-member-removal-never-detaches-port-01a2be35-dc2e-7e23-a840-6c156c2b4f21.md` |
| `./le spec review check` | OK, clean, one code file. The record also pins the selected feature hunks and both planning records. |
| Rounds | 1 |
| Reviewer lenses used | Commit and kernel state, selector identity, failure detection, guest isolation and design decisions |

### Run 1

CLEAN. 0 BLOCKER, 0 ISSUE. Each negative master check also requires a
successful lookup of the named port. `runner_output_assert.go`,
`checkCommandAssertions` checks the command output, and the patterns start
with the device index and name. A separate device named `zbalias` exposes
an incorrect fallback to the logical name. The guest uses a loopback SSH
listener, a runner port, disposable links, synthetic credentials and a
90-second timeout. No Go, protocol, schema or harness change was necessary.

`./le spec design check` reported ready to present after the new decision
about VPP upgrades was included. `./le test weakened check` was clean.
`./le repo check` reported one stale
reference in the configuration guide and 20 unrelated exports without
cross-package callers. No RFC test changed.

### Findings fixed

| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|

## Pre-Commit Verification

### Files Exist (ls)

| File | Exists | Evidence |
|------|--------|----------|
| Linux regression | Yes | `ls -1 test/reload/iface-bridge-member-release.ci` returned `test/reload/iface-bridge-member-release.ci`. |

### AC Verified (grep/test)

| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Remove one port | The Linux pass required both ports on `zbmain` initially. After the commit `zbfree` had no master and `zbkeep` still had `zbmain`. |
| AC-2 | Move another | The same pass required `zbmove` to change from `zbmain` to `zbdest` and `zbpeer` to stay on `zbdest`. |
| AC-3 | Defer the missing target | The daemon reported `enslaving deferred`. The old target `zbwire` lost its master. The unrelated `zbalias` had no master before or after the commit. |
| AC-4 | Delete a bridge | The query for `zbport` first showed `master zbgone`, then no master. The final query for `zbgone` exited with status 1. Both other bridges retained their controls. |

### Wiring Verified (end-to-end)

| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `commit now` over SSH | `test/reload/iface-bridge-member-release.ci` | `plugin_fixture_session_editor.go`, `sessionEditorDriver` runs the script. The script waits for `Session committed:`. The case requires the interface journal commit and reads Linux link state before stopping the daemon. |

### Assumptions Resolved

| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | All seven initial queries succeeded in the guest, with six ports attached to the expected three bridges and the spare device free. |

### Documentation Verified

| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Feature declaration | The release order in `docs/features/interfaces.md` agrees with `applyConfigPass` in `config_apply.go`. `features/interfaces.md` lists the new test and keeps the separate monitor defect open. | Yes |
| Guide, syntax, CLI, API, SDK, architecture, wire, RFC and test infrastructure | The search for `source: test/reload/iface-bridge-member-release.ci` and `source: features/interfaces.md` in `docs/` and `website/` found no anchors. The test adds no runtime or harness surface. | No edits needed |
| Website, comparisons and wiki | `./le doc pages list` on the changed directories linked an unrelated WireGuard test and FIB page. Searches for bridge members and `delete interface bridge` in `docs/`, `website/` outside blog and changes, and `../wiki/*.md` found no conflicting claim. | No page behind |
