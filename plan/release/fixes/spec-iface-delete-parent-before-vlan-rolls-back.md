# Spec: iface-delete-parent-before-vlan-rolls-back

| Field | Value |
|---|---|
| Status | in-progress |
| Priority | P1 |
| Subsystem | forwarding |
| Release reason | Removing a managed parent and its VLAN units must work in one commit regardless of map order. |
| Scope | config |
| Depends | - |
| Phase | 1/1 |
| Handoff | - |
| Updated | 2026-12-28 |

## Task

Removing a managed parent and its VLAN units must work in one commit regardless of map order. Prove the live commit in a Linux guest and check the reconciliation order separately. The operator keeps the same command and configuration.

## Required Reading

- `ai/doors/system.md`, `internal/component/iface/README.md` and `internal/plugins/iface/README.md`
  → Constraint: the kernel backend applies the operator's committed configuration.
- `docs/architecture/iface/management.md` and `docs/architecture/testing/ci-format.md`
  → Decision: exercise the normal transaction and examine the links in its network namespace.

## Current Behavior

The original 2026-10-03 report described iteration over an unordered snapshot and identified the risk by inspection. Commit `58e9d5f988` introduced `pruneOrder`. In `reconcileOnReadyWithJournal`, the loop now takes both VLANs before the parent. `TestPruneOrderDeletesVLANsBeforeTheirParents` checks the order. A live dummy deletion takes the dedicated `remove-interface` operation (`register_kind_dummy.go`, `decomposeIfaceOperations` and `applyIfaceOperation` in `operation.go`). In the guest, all three links disappeared and there were no per-device pruning messages. The guest checks that transaction and its effect. A vanished device is handled by the existing backend cleanup path. No additional error suppression is proposed.

## Existing Mechanisms

| Mechanism | Where | Current role | Use |
|---|---|---|---|
| Ordered pruning | `config_apply.go` in the interface component | `pruneOrder` filters owned removals and sorts VLANs first | Keep it and its existing unit test. |
| Dedicated removal | `operation.go` and `register_kind_dummy.go` | `decomposeIfaceOperations` plans `remove-interface` for a dummy and `applyIfaceOperation` calls `deleteDevice` | Drive it through a real commit and check the transaction journal. |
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
| A-1 | The guest can create the required devices | Linux kernel backend and net-admin grant | Check the initial links before the edit | confirmed by the initial ip link and VLAN ID checks |

| ID | Risk | Mitigation |
|---|---|---|
| R-1 | A test that starts without the VLANs could pass without deleting anything. | Assert the initial kernel state and a surviving control after the commit. |

## Wiring Test

| Entry point | → | Feature code | Test |
|---|---|---|---|
| SSH editor commit | → | Interface configuration apply and Linux netlink backend | `test/reload/iface-delete-parent-vlans.ci` |

## Acceptance Criteria

| AC ID | Input or condition | Expected behavior |
|---|---|---|
| AC-1 | Delete a managed dummy with VLAN 100 and VLAN 200 | The commit succeeds, Linux lists neither the parent nor either VLAN and an unrelated dummy remains. |
| AC-2 | Supply the removed names in arbitrary map order | TestPruneOrderDeletesVLANsBeforeTheirParents requires both VLANs before the parent and excludes foreign and retained names. |

## 🧪 TDD Test Plan

Keep the checkout intact with compiler overlays. Reverse the order in the unit test and skip the parent deletion in a separate guest daemon build. Check that each assertion catches its own fault. Run the draft, stress it in Linux, then run the promoted test. No wire protocol changes.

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
| Feature declaration | Yes | The closure diff adds the Linux test to `features/interfaces.md` and clears this defect from its review. The level stays experimental. |
| User guide, configuration, CLI, API and RPCs | No | The test uses the existing SSH editor and commands. No handler or YANG module changed. |
| Plugin SDK, wire format, RFCs, route metadata and counters | No | Only a guest script runs. No messages, registrations, encodings or metrics changed. |
| Architecture, test infrastructure and discovery | No | The test follows `test/reload/source-access-reload.ci` and uses existing runner options. |
| Comparison, website and wiki | No | The same single-tag VLAN behavior remains available. |

### Public Pages

Operators see no change. The feature declaration records the new evidence.

## Design presentation

### What changes

Prove the live commit in a Linux guest and check the reconciliation order separately. The operator keeps the same command and configuration.

### Before and after

1. Delete dummy zdparent with VLANs 100 and 200. The original code could delete the parent first and refuse the commit on an absent child. Today the operation removes the dummy in one commit. When the reconciliation pass sees all three devices it orders both VLANs first.

### Alternatives set aside

| Alternative | Why set aside |
|---|---|
| Ignore every deletion error | A real backend failure would leave the configuration out of step with Linux. |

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
| Linux regression | Run `test/reload/iface-delete-parent-vlans.ci` in QEMU, including the draft stress run. |

### Security Review Checklist

| Boundary | Verification method |
|---|---|
| Guest isolation | Verified. The runner creates `zdforeign` inside a per-test namespace. SSH uses loopback, a runner port and a synthetic password. The test has a 90-second limit and stops its daemon. |

### Critical Review Checklist

| Check | What to verify |
|---|---|
| AC-1 | Observe the parent, both VLAN IDs and the control before the edit. Require a successful commit, the three removals and a surviving control in the same guest. |
| AC-2 | Inspect the order assertion in TestPruneOrderDeletesVLANsBeforeTheirParents. An absent child alone cannot establish order. |
| Isolation | Check guest link ownership, runner ports, timeouts and parallel executions. |

## Owned journal rows

None.

## Implementation Summary

### What Was Implemented

`test/reload/iface-delete-parent-vlans.ci` starts a daemon in a Linux network
namespace. It checks the dummy and both VLAN IDs before it deletes the dummy
over SSH. The commit must succeed. The kernel must keep the configured
`zdkeep` and the unrelated `zdforeign` while removing the three target links.

### Bugs Found/Fixed

Commit `58e9d5f988` already ordered VLANs first in `pruneOrder`. No runtime
change was needed. The original report described a risk found by inspection.
The two deliberate faults below test the assertions separately.

### Documentation Updates

The interface declaration now lists the regression. The QinQ plan cites
`pruneOrder` and the live test. The impact record marks item 35 closed.
The documentation and wiki search below found no page that needs a correction.

`./le doc check all` failed outside this change. The command catalog could
not build while two editor files declared `Editor.takesAway`. The configuration
guide cited the absent `listen_override.go`. The check also reported 23
anchor symbols. None named the new test or the edited declaration.

### Deviations from Plan

The first draft expected per-device reconciliation logs. The live transaction
has a dedicated removal operation. The revised design checks the commit and
kernel state, with a separate unit test for ordering.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Expected three reconciliation messages. | `operation.go` plans `remove-interface` for the dummy. Linux removes its VLANs with it. | The guest showed all three links gone without the messages. | Check the committed journal, the SSH reply and the links. Keep the ordering proof separate. |

## Implementation Audit

### Requirements from Task

| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Remove the parent and VLANs in one commit | Done | `operation.go` `decomposeIfaceOperations` and `applyIfaceOperation` | The registered dummy kind supports removal operations. |
| Order the removals during reconciliation | Done | `config_apply.go` `reconcileOnReadyWithJournal` | The loop consumes the sorted result of `pruneOrder`. |

### Acceptance Criteria

| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `iface-delete-parent-vlans.ci` | The editor waits for commit success before the second link listing. |
| AC-2 | Done | `TestPruneOrderDeletesVLANsBeforeTheirParents` | Exact slice equality excludes the retained dummy and the physical device. |

### Tests from TDD Plan

| Test | Status | Location | Notes |
|------|--------|----------|-------|
| Parent first | Done | `config_test.go` | The unit test failed with the reversed producer order. |
| Omitted parent deletion | Done | `test/reload/iface-delete-parent-vlans.ci` | The guest rejected the surviving parent. The original draft passed all 80 stress runs with four workers. |

### Files from Plan

| File | Status | Notes |
|------|--------|-------|
| `test/reload/iface-delete-parent-vlans.ci` | Done | Promoted after the Linux stress run. |

### Audit Summary

All seven items are done. No partial, skipped or changed deliverables.

## Goal Validation

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| One live deletion | Linux guest | `PASS 100 iface-delete-parent-vlans`, one test executed. The draft with `deleteDevice` skipping `zdparent` failed at step 19 when the final `ip link show` still listed it. |
| Order independent of map iteration | Unit and compiler overlay | `TestPruneOrderDeletesVLANsBeforeTheirParents` passed. The parent-first overlay produced `[dum0 dum0.100 dum0.200]` instead of `[dum0.100 dum0.200 dum0]` and failed. |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/iface-delete-parent-before-vlan-rolls-back-01a2be35-dc2e-7e23-a840-6c156c2b4f21.md` |
| `./le spec review check` | OK, clean, hash matches for the one code file. The record pins the selected declaration changes and both planning records too. |
| Rounds | 1 |
| Reviewer lenses used | Transaction and reconciliation, guest isolation, assertion coverage and design agreement |

### Run 1

CLEAN. 0 BLOCKER, 0 ISSUE. `checkCommandAssertions` in
`runner_output_assert.go` checks the final listing separately from the first.
Both control names must appear, so an empty listing fails. The test checks
the journal and the editor reply as well as the kernel. The order assertion
is in the unit test. No protocol, daemon or runner code changed.

`./le spec design check` reported ready to present. `./le test weakened check`
was clean. `./le repo check` reported 18 unrelated issues, one stale configuration
guide reference and 17 exports without a caller in another package.

### Findings fixed

| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|

## Pre-Commit Verification

### Files Exist (ls)

| File | Exists | Evidence |
|------|--------|----------|
| Linux regression | Yes | `ls -1 test/reload/iface-delete-parent-vlans.ci` returned `test/reload/iface-delete-parent-vlans.ci`. |

### AC Verified (grep/test)

| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | The parent and two children disappear, both controls remain | The guest ran `le test qemu all test test/reload/iface-delete-parent-vlans.ci` and reported `ALL PHASES PASSED`. With the draft and `stress 80 stress-parallel 4` it reported `iterations=80 completed=80 executed=80 namespace=per-test`. |
| AC-2 | Only removed, manageable links are deleted, VLANs first | `./le test unit pkg path ./internal/component/iface/ run '^Test(PruneOrderDeletesVLANsBeforeTheirParents\|ReconcileOnReady_PrunesPreviouslyManagedInterface)$'` passed. The second test checks that the retained and operator-owned dummies survive. |

### Wiring Verified (end-to-end)

| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| SSH editor, `delete interface dummy zdparent` and `commit now` | `test/reload/iface-delete-parent-vlans.ci` | `sessionEditorDriver` waits for the script to finish. The interface plugin calls `applyResourceOperation`, which uses `removeWhole` for the dummy. `applyIfaceOperation` calls `deleteDevice`, which reaches `netlinkBackend.DeleteInterface`. The test reads the kernel state before stopping the daemon. |

### Assumptions Resolved

| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Both `ip -d link show` calls saw `zdparent` as the parent and the expected VLAN IDs 100 and 200. |

### Documentation Verified

| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Feature declaration | `features/interfaces.md` names the new test. The device lifecycle in `docs/features/interfaces.md` agrees with `applyIfaceOperation`. The names in `docs/guide/pppoe.md` agree with `unitOSName`. | Yes |
| Guides, config, CLI, API, SDK, wire, RFCs, telemetry and architecture | A search for `source: test/reload/iface-delete-parent-vlans.ci` and `source: features/interfaces.md` in `docs/` and `website/` found no anchor. The changed files contain no runtime or harness source. | No edits needed |
| Website, comparison and wiki | `./le doc pages list path test/reload` linked a different WireGuard test. The listing for `features` linked only a FIB wiki page. Searches for `delete interface dummy`, VLAN removal and the new test in `docs/`, `website/` outside blog and changes, and `../wiki/*.md` found no conflicting claim. | No page behind |
