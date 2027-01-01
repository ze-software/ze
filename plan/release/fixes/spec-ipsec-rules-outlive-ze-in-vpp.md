# Spec: ipsec-rules-outlive-ze-in-vpp

| Field | Value |
|-------|-------|
| Status | design |
| Scope | protocol |
| Priority | P1 |
| Subsystem | ipsec |
| Release reason | An IPsec router whose ze crashes loses its tunnels until VPP restarts |
| RFC gaps | - |
| Depends | `spec-ipsec-vpp-final-entry-before-bind` (its edits in the IPsec component are uncommitted and belong to another session. This spec starts after they land) |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

VPP can run on when ze ends. What ze put there for IPsec is then handled wrongly in two cases. Both were found by reading the code on 1 January 2027. Neither was run.

| Part | Case | What happens today |
|------|------|--------------------|
| 1 | ze is killed or crashes, on any host | The IPsec rules (the SPD) stay in VPP, on the WAN interface. The next ze does not know them. It makes a second SPD, and VPP refuses it, because VPP takes one SPD for each interface. No tunnel comes up until VPP restarts |
| 2 | ze stops, restarts or is upgraded as it should, under systemd | ze takes its rules out of VPP. VPP goes on forwarding with the routes it has. A packet for a protected network can leave in the clear until the next ze binds its rules |

**Goal of part 1:** the next ze takes the rules over, tunnels come back by themselves, and no protected packet leaves in the clear on the way.

**Goal of part 2:** it depends on the answer of Thomas to C-1. This spec is written for the recommended answer: the rules stay when VPP outlives ze.

**What part 1 delivers alone.** After a crash or a kill, IPsec comes back without a restart of VPP. Part 2 needs the same takeover, because rules that stay are rules that the next ze must take over. So part 1 is built first, and it is complete without part 2. If Thomas chooses (b), part 2 shrinks to a warning in the log, and the clear window at each restart of ze stays.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - boundaries, compile tags, persistent state
  → Constraint: `internal/component/ike/dataplane` is ungated, so new answers are declared there and the VPP files hold the code under `ze_vpp`. The VPP component may not name IPsec: IPsec registers with it.
- [ ] `docs/architecture/core-design.md` - Design decisions
  → Constraint: ze always starts. A takeover that fails is reported, and never ends ze.
- [ ] `docs/architecture/ike/README.md`, `docs/architecture/ike/ipsec-7-ikev2-engine.md` - the engine, backend switch, reload, shutdown
  → Constraint: every writer of the engine state holds `applyMu`. Peers start in `OnAllPluginsReady`, after the first apply, so the old rules can be settled before any IKE packet leaves.
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - Facts, SPD dispositions, VPP recovery
  → Decision: the SPD has the lifetime "first apply to exit" (owner decision of 2026-10-20, Q6 B in `releaseSPD`). Part 2 departs from it, for VPP only.
  → Constraint: `ipsec_spd_interface_dump` answers the pool index of an SPD and not its id. So the dump cannot say by itself which SPD an interface holds.
  → Constraint: VPP finds an SPD entry by its whole content. An SA with a reference from an entry stays although its delete answers 0.
- [ ] `docs/architecture/ike/ipsec-dataplane-inspection.md` - what the dataplane views show
  → Constraint: an entry that Ze installs has a role. A new kind of entry needs a role of its own, or the view shows it as unknown.
- [ ] `docs/guide/ipsec.md` - "The catch-all entry", "When the entry is not there"
  → Constraint: the page promises that the engine holds no entry after it stops. Part 2 makes that false for VPP.
- [ ] `docs/architecture/vpp-direct-start.md` - the files in `/run/ze-vpp`, when a ze finds its VPP running
  → Constraint: a file about one VPP process carries the inode of its pidfd, is written by an atomic rename, and counts as absent for any other process.
  → Constraint: under systemd VPP outlives every ze. Without systemd it outlives only a ze that was killed.
- [ ] `docs/research/vpp-deployment-reference.md`, `docs/architecture/vpp-host-tuning.md` - Design decisions on VPP
  → Constraint: a VPP that answers and holds data of Ze is adopted and not killed. So "restart VPP" is no repair for leftover rules.
- [ ] `docs/architecture/cli/plugin-modes.md`, `internal/plugins/systemd/README.md` - the service units
  → Constraint: `ze.service` and `ze-vpp@<release>.service` are two units. Stopping the first one does not stop the second.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4301.md`, and RFC 4301 Sections 4.4.1, 4.4.2.1 and 5 in full text
  → Constraint: Section 4.4.1: the SPD "must be consulted during the processing of all traffic (inbound and outbound), including traffic not protected by IPsec, that traverses the IPsec boundary".
  → Constraint: Section 5: "If no policy is found in the SPD that matches a packet (for either inbound or outbound traffic), the packet MUST be discarded."
  → Constraint: Section 4.4.2.1: an SA has a lifetime, "a time interval after which an SA must be replaced with a new SA (and new SPI) or terminated". VPP ends no SA by itself, so an SA without its ze has no end.

**Key insights:**
- The next ze can know the old rules only from a record. VPP gives an SPD and an SA a number and no name.
- The rules must never be unbound during a takeover. VPP judges no packet on an interface without an SPD.
- An old SA cannot be used on. Its IKE SA was in the memory of the ze that is gone, so nobody can rekey it, delete it or end it in time.
- A rule that only drops can stand in for a tunnel that is away. It needs no key.

## Current Behavior (MANDATORY)

**Source files read:** (the IPsec component as it stands in the working tree, with the uncommitted edits of the spec this one depends on)
- [ ] `internal/component/ike/dataplane/vpp.go` - `newVPPBackend` starts with no SPD id and no SA. `Close` calls `removeInstalled`, the only code that removes what Ze put in VPP. Its comment says that a killed ze leaves the state and that nothing can identify it. `firstFreeSadID` steps over every SA that VPP holds
- [ ] `internal/component/ike/dataplane/vpp_policy.go` - `ensureSPDCreated` and `freeSPDID` take the lowest free id, so a second SPD beside an old one. `bindSPDToInterface` and `vppSPDBindError` turn the answer -12 into `ErrPolicyInterfaceSPDConflict`. `bindPolicyInterfaceLocked` rolls the new SPD back after that
- [ ] `internal/component/ike/dataplane/vpp_restored.go` - replays what this ze holds in memory. It helps after a lost connection, and not after a new ze
- [ ] `internal/component/ike/engine/apply.go` - `shutdown` stops the peers, closes the sockets and calls `releaseSPD`. `applyReloadWithBackendSwitch` and `teardownEmptyPolicyInterfaceCatchAll` remove the rules at a commit
- [ ] `internal/component/ike/engine/register.go` - the deferred end of `runEngine` calls `shutdown` and then `dataplane.CloseBackend`. A removed `vpn` block arrives as an empty one
- [ ] `internal/component/ike/engine/reconcile.go` - `stopPeerSession` removes the Child SA. `Stop` sends no Delete to the peer; only `clear` does
- [ ] `internal/component/ike/engine/auth.go` - the first IKE_AUTH request carries INITIAL_CONTACT, except for an EAP identity. A responder never sends it
- [ ] `internal/component/vpp/startfiles.go` - the files of one VPP process, and the check of their inode
- [ ] `internal/component/vpp/startup_lifecycle.go` - a normal stop of ze ends VPP only without systemd
- [ ] `internal/le/test/deployment/vppevidencememory.go` - `forwardsWithoutZe` kills ze and proves that VPP carries both tunnels on. `zeComesBack` is an empty place after it

Read beside them in `internal/component/vpp`: the identity of a VPP process (`ProcessLease`), and how features and checks register by name (`StartupFeature`, `RegisterPresenceCheck`).

### Do both defects hold?

| Part | By reading | What the operator sees today |
|------|------------|------------------------------|
| 1 | Yes. A new backend has the SPD id 0, takes the next free id, and its bind is refused. The same is written as a known problem in `docs/guide/vpp.md` | The finding `doctor-ipsec-spd-interface-conflict`. Its fix is a look at VPP, and the guide says to restart VPP. The old SAs carry packets until the peer drops them: when a new IKE session replaces the old one, or at its dead peer detection |
| 2 | Yes. `releaseSPD` and `removeInstalled` empty and unbind the SPD. `fib-vpp` keeps the routes, and the links stay up | Nothing. No message says that the protection ended and that VPP forwards |

**Behavior to preserve:**
- The order of the spec this one depends on: the final entries are in before any bind.
- A VPP that restarted, a first start, and the kernel backend, in every path.
- A commit that deletes `vpn ipsec` or switches the backend takes everything out of VPP.
- A bind that VPP refuses for an SPD that Ze did not record is a conflict, and that SPD is left alone.
- A stop of ze sends no Delete to the peer.

**Behavior to change:**
- A new ze takes over the rules of an earlier one (part 1).
- A stop of ze leaves the rules in a VPP that runs on, without keys (part 2, C-1).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Files that belong to one VPP process | `internal/component/vpp/startfiles.go`, `writeStartFile`, `checkStartFileOwner` | Atomic write, and a file of another pidfd inode counts as absent | Extends: a record of a named owner, by the same two functions |
| Persistent runtime state of the daemon | `statestore`, `ai/doors/system.md`, "Shared machinery you use rather than rebuild" | Keeps state in the database, across a reboot and in backups | Does not apply. The record is true for one process only. A pidfd inode can come again after a reboot, while `/run` is emptied at a reboot, and a copied database must not carry it |
| Comparison of two VPP processes | `incarnation.Tracker` | Says inside one ze whether VPP is the same process | Does not apply across two ze: it holds an open pidfd |
| Bind with the final entries first | `BindPolicyInterface`, from `spec-ipsec-vpp-final-entry-before-bind` | Makes the SPD, fills it, binds it | Extends: it starts from a taken-over SPD when there is one |
| Move to another interface | `bindPolicyInterfaceLocked` | Binds the new interface before it unbinds the old one | Extends: serves a WAN interface that changed while no ze ran |
| Add before delete of an entry | `deleteSupersededSPDEntries` | Puts the new form in before the old one goes | Extends to entries that an earlier ze installed |
| Recovery inside one ze | `reconcileDesiredStateLocked` | Replays the memory of this ze | Does not apply: a new ze has no memory. It stays for later reconnects, and it replays a hold as any other entry |
| Removal at the end | `vppBackend.Close`, `removeInstalled` | Removes everything | Stays for a deleted `vpn ipsec`, a backend switch and a failed load. Part 2 adds a second way to end |
| Registration of features with the VPP component | `RegisterPresenceCheck`, `StartupFeature` | Others register by name and the component calls them | Extends the pattern: the owner of a record registers what removes it |
| Start of VPP traffic control over leftovers | `cleanupStartupOrphans`, `internal/plugins/traffic/vpp/backend_linux.go` | Finds leftovers by the name that Ze gave them | Does not apply: an SPD and an SA have no name |
| Links that wait for a filter | `vpp.LinkHold` | Holds links down for the VPP firewall | Does not apply: here the rules are in VPP already |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | covering door | "Always-on code MUST NOT import a gated package." | agrees | The contract is declared in the ungated dataplane package. The VPP component offers a record to any named owner and names none |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | SPD dispositions | `internal/component/ike/engine` | "not acting as an IPsec implementation then (owner decision 2026-10-20)." | departs | The October decision (Q6 B) says that Ze holds no SPD entry after its exit. Part 2 keeps the rules in a VPP that runs on. The kernel backend keeps the decision. Only Thomas can change it: C-1 |
| `docs/guide/ipsec.md` | When the entry is not there | `internal/component/ike/engine` | "Before the first configuration is applied, and after the engine stops" | departs | Part 2 makes this row false for VPP. The page gets a row of its own for a VPP that runs on (C-1) |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike/dataplane` | "In VPP v26.06, `ipsec_spd_interface_dump` (`vl_api_ipsec_spd_interface_dump_t_handler`) emits each bound interface's 0-based `im->spds` pool index (`spd_index`), not the user-assigned `spd_id` (`ipsec_spd_dump` resolves `spd_id` through `im->spd_index_by_spd_id`)." | agrees | So the takeover does not read an id from that dump. It needs the recorded SPD to be the only one in VPP |
| `docs/architecture/vpp-direct-start.md` | Facts | `internal/component/vpp` | "VPP v26.06 takes one IPsec SPD (the list of IPsec policies) for each interface. While one is bound, the API message `ipsec_interface_add_del_spd` refuses to add any SPD, also the same one, and answers -12 (`VNET_API_ERROR_SYSCALL_ERROR_2`)." | agrees | The cause of part 1. The takeover sends no bind for an interface that is bound already |
| `docs/architecture/vpp-direct-start.md` | The files in `/run/ze-vpp` | `internal/component/vpp` | "inode counts as absent." | agrees | The record follows the same rule |
| `docs/architecture/vpp-direct-start.md` | When a ze finds its VPP running | `internal/component/vpp` | "VPP outlives a `ze` that died, on every host, and with systemd also one that stopped." | agrees | These are the two cases of this spec |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | `internal/component/ike/dataplane` | "[RFC4301-5-1] [MUST] If no policy is found in the SPD that matches a packet (for either inbound or outbound traffic), the packet MUST be discarded (§5)" | agrees | With rules that stay, VPP goes on judging each packet on the WAN while no ze runs. The gaps that this row records for other paths stay as they are |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | `internal/component/ike/engine` | "The IPsec engine (the `ike` plugin) runs inside the daemon only" | agrees | The takeover, the record and the holds live in the daemon |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Each Docker interop suite and scenario checks only the kernel ca" | agrees | No interop suite changes |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "End the historical 4.2 api-flow comparison when the first route " | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Repair the scoped VPN helper startup race in spec #4. Thomas cho" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "we should use/store the hash of the yang we pre-compiled and che" | agrees | No YANG structure changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A fresh download generates the built-in YANG cache on its first " | agrees | No YANG structure changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The interactive CLI and config editor follow shell key conventio" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The settings a client gives feature X (the BFD timers or the BFD" | agrees | No setting is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them t" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes:" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A session editor (SSH, attached console) offers adoption when it" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The adoption offer is by identity (account and origin). It does " | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Adopting requires the `config set` permission, the one typing th" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Only the sessions of the same user and the same origin are offer" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The config editor's session verbs are verb first: `show sessions`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The allow and deny source lists of a service are checked by the " | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "WireGuard, whose socket the kernel holds, offers the same allow " | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "`policy { address-group <name> }` is Ze's one named list of addr" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Refuse the commit: a deny, drop or reject rule that names an emp" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "One keyword, `none`, may stand alone in any address list and mea" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A deny, drop or reject rule whose own address list is the litera" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is superseded where it refuses a blocking rule naming a group th" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Every named definition a config references by `@name` lives unde" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group names each source of its members by the form of" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A list may name a defined empty group alongside other members. W" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A nonempty group with no address of the table’s family is refuse" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The longest matching prefix wins across service `allow-from` and" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Equal-length matches on both service lists deny access. This app" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A management access change that would lock out the committing se" | agrees | No commit changes. The operator's `bypass` entries stay in force through a takeover, so a session that they let in goes on |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Protect the entire `policy` root against data-plane pruning at s" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Investigate chained set lookups and XFRM marks before setting an" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group has at most one membership source among `cidr`," | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group `url` accepts HTTP and HTTPS without a scheme w" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Use the group-level `invert yes` modifier for the complement of " | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The 2026-12-12 row above is narrowed under the Linux `nf_tables`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Add `policy { address-pair-group <name> { pair <id> { source <cidr\|host>; destination <cidr\|host>; } } }`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Add `external` as a 6th mutually exclusive firewall-augmented me" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The two 2026-12-18 rows above are superseded where they add `policy address-pair-group`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When the same YANG structure or type is needed in two places, fa" | agrees | No YANG structure changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Use `tcp-mss` for the fixed MSS in firewall and policy routing r" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Every service that contacts a configured server states the sourc" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The source address of the row above is set on each server, not o" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Ze has no built-in server. It contacts no outside service, a DNS" | agrees | A takeover sends nothing to the network |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An IPsec peer that Ze connects to follows the source address rul" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Completion lists the well-known public DNS servers (Google, Clou" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "outbound `source-address` also accepts `listener` to send from the listener's binding address" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The 2026-12-12 `policy` root protection row above stands with th" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The shared draft of the session editor keeps the full text of ev" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Pending changes carry no numbers: a change is new when its line " | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When Ze cannot tell what the operator meant, or a commit would o" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An entry renamed, saved, and renamed again shows as two pending " | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When you delete an entry in which a colleague had saved an edit," | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "`discard saved all` clears a shared draft that Ze cannot read. I" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "`discard force <path>` confirms a discard that Ze stopped. Thoma" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Resuming a session that clashes with the current one saves the d" | agrees | Not touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "With no daemon running, a command that parses a config starts ea" | agrees | A command without a daemon takes nothing over and writes no record |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "runs as one VRF-aware process serving all network instances (Option B2)" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Every engine operation names the message it carries or `none` wi" | agrees | No engine operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Engine-to-plugin event delivery never drops events on queue over" | agrees | No event is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "At boot, a plugin that only an optional dependency edge loads (o" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Static policy groups hold values without per-entry expiry. This " | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "All firewall tables referencing a dynamic policy group share its" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Refresh the shared expiry of a learned address on each successfu" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "The 2026-12-13 cross-table row above is narrowed under the Linux" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Preserve learned `dynamic` group entries and remaining timeouts " | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "A commit fails when it configures a feature that programs only t" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "A configuration that holds such a mismatch is refused at daemon " | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "The VPP firewall verifier, not a YANG annotation, decides whethe" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every data-plane selector names the plane it programs, `kernel` " | agrees | The two planes end differently: `kernel` releases its rules, `vpp` keeps them (C-1) |
| `docs/architecture/core-design.md` | Design decisions | derived | "BGP egress next-hop rewriting belongs exclusively in the export " | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Egress export chains configure next-hop rewriting through one un" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Within an export chain, explicit next-hop sets" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Auto-appended trailing `next-hop:auto` applies only to forwarded" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every automatic filter-chain member Ze inserts" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | A takeover that fails leaves IPsec reported with its fix, and ze runs |
| `docs/architecture/core-design.md` | Design decisions | derived | "The rule of 2026-11-23 above, that a configuration which holds a" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two rows of 2026-11-26 above hold for the additional service" | agrees | IPsec is an additional service, so its takeover never holds the boot |
| `docs/architecture/core-design.md` | Design decisions | derived | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "When a plugin whose `mandatory` value is `yes` fails at boot, ze" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Keep existing plugin failure handling. This supersedes both plug" | agrees | Unchanged |
| `docs/architecture/core-design.md` | Design decisions | derived | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two reactor commands that write to a peer's session under th" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "An incomplete BGP peer definition, an undecodable peer family or" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "An accepted configuration commit retries every BGP neighbour who" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "A firewall term's `source-address` and `destination-address` are" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` i" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze provides the built-in `admin` and `read-only` authorization p" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one prefix" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze accepts by default a second BGP session whose neighbor presen" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze never starts with a policy route (`policy route`) left out be" | agrees | Not touched. The same thought supports C-1 (a): traffic that goes where it should not is worse than traffic that stops |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two 2026-11-26 and 2026-11-29 rows above stand with the earl" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "By default a long-lived stale route is to be withheld from every" | agrees | Not touched |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | derived | "When Ze does not believe the host has enough resources for VPP t" | agrees | Not touched |
| `docs/architecture/vpp-direct-start.md` | Design decisions | derived | "Ze starts VPP directly from the bytes in the ze binary." | agrees | The start of VPP is unchanged |
| `docs/architecture/vpp-direct-start.md` | Design decisions | derived | "A preloaded wrapper answers the file calls of a program that sta" | agrees | VPP is not changed |
| `docs/architecture/vpp-direct-start.md` | Design decisions | derived | "A build of Ze without VPP needs no C compiler" | agrees | No C code |
| `docs/architecture/vpp-direct-start.md` | Design decisions | derived | "Two services may run it." | agrees | The two services are why VPP outlives ze |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze refuses to run VPP unmanaged. When VPP is external, the opera" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze knows how to manage and restart an external VPP" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "After a failure, when the VPP process is alive, forwarding conti" | agrees | VPP is kept. Ze continues from what it can read: the rules. An IKE session of a ze that died is not in VPP, so there is none to continue, and its SAs are replaced |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "When VPP could have crashed or stopped forwarding, Ze reflects i" | agrees | VPP did not stop here |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "One timer: the alive test and the loss declaration use the same " | agrees | Recovery unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "As soon as a loss is declared, Ze makes sure the process is term" | agrees | Recovery unchanged. A new process makes the record void |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "has exactly two forms. (1) Inside the single timer Ze reconnects" | agrees | Recovery unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Blackholing during the restart is accepted." | agrees | The same preference as C-1 (a), for another case |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "systemd configuration: Ze cannot be sure that an OS update will " | agrees | No unit setting is read or required |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Two limits. The alive test and the loss declaration use the same" | agrees | Recovery unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "We should take the presence of data as a sign that the software " | agrees | The takeover repairs the rules in a VPP that stays |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "A recovery deadline and a crash-loop limit (N restarts inside a " | agrees | Recovery unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "After a withdrawal Ze keeps retrying recovery with a growing bac" | agrees | Recovery unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "The VPP loss itself triggers no withdrawal" | agrees | Recovery unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze's own VPP started outside `ze-vpp@<release>.service` (proven " | agrees | It is adopted as today, so its rules are taken over too |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze's own VPP build is always shipped with Ze" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze starts only its own VPP, the one installed with Ze." | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Every Ze patch is ported to VPP version 26" | agrees | No patch is added |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "asked whether every image carries VPP, test images included, (a) yes" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "nFPM stays the tool that assembles the package" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "VPP is post-release. The first release ships the Linux kernel da" | agrees | Superseded on 2026-12-30, as the page says. This is release work |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze starts VPP only in a way that it controls" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Who starts VPP and which VPP runs are two questions." | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "On a Linux server the `ze` program carries Ze's VPP and the hash" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Without Ze's own VPP, Ze refuses to run the VPP backend." | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "A DEB, an RPM and every other package carry the same single `ze`" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze does not work with a VPP that is not its own" | agrees | No record is written for, and no rule is taken from, such a VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "The time between two tries to start VPP doubles" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "After a withdrawal for repeated crashes, the VPP-backed interfac" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze detects how to start VPP, and no configuration setting choose" | agrees | The IPsec stop does not ask how VPP was started |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "When a new Ze finds the VPP that an older Ze release started" | agrees | That VPP ends, and its rules with it. No interface of it forwards then |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Every appliance image carries Ze's VPP unless its appliance.json" | agrees | Not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "D-1, a VPP API loss with the process alive, is resolved by the V" | agrees | Not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "When Ze adopts the VPP, retained owners are read back by exact i" | agrees | The same care: the process is proven the same, and a deletion is confirmed by a read |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "Adoption happens only inside the single VPP loss timer: a reconn" | agrees | Superseded, as the page says. PPPoE is not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "D-1 (a VPP API loss with the process alive) resolves on the VPP " | agrees | Not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "E-1 (unknown-outcome PPPoE session creation during a Form 1 reco" | agrees | Not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "C-1 (configured subscriber rate for PPPoE on VPP and kernel)" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The pipe wins: a command path names the subject and stops" | agrees | No command is added |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A pipe operation works on the answer of the command before it." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "When BGP graceful restart is enabled, reserve storage for its re" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "a record holding scalar keys beside a nested list renders its sc" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "are retired into `show bgp`" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "are declarative through configuration editing and `commit`" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The shell commands `ze interface up`, `down`, `mtu` and `mac` st" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Each operational subject owns one rich, logically nested data tr" | agrees | The holds appear in the existing view of the dataplane policies |
| `docs/architecture/api/commands.md` | Design decisions | derived | "are standard pipe commands across subjects." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "fits the terminal horizontally." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Identity-keyed maps no longer exist in `show bgp*` or anywhere i" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "field names across all five `show bgp` peer-row commands" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Uniform route payload shape and pipe lookup" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "keys declares one default selector" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "When the one word typed after a command names a view that comman" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A word left over after a command's declared grammar" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "keys, the type of the key's value, and has its default key" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "key has the BGP address family as its type" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Before the first release Ze owes no backward compatibility to it" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A command may not register a view" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A configured object whose name is the word of a child command" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "is an IP form and only an IP form, as on other routers" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "is pre-processing: it narrows the command's own data" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The BGP peers are their own subject" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "answers the peer rows themselves, a list, not the overview recor" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "answers the BGP summary as the summary command of the other NOSe" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "the state cell of each peer of" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A transition row of" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Every operational JSON key and every displayed CLI table heading" | agrees | No key is added. The new role is a lower-case word with a hyphen, as the others are |
| `docs/architecture/api/commands.md` | Design decisions | derived | "the default key is `name`." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "we also want to be able to filter per the destination ip (ip)" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "selects peers in remote AS 65001." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "selects a configured name only." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A named commit holds announcements through its own action" | agrees | Not touched |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | derived | "Proactive dataplane drift sweep interval is configured by YANG l" | agrees | Not touched |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | derived | "drift checks compare `missing`, `extra`, and `mismatch`" | agrees | Not touched |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | derived | "Dataplane drift checks use one subsystem name per dataplane owne" | agrees | The `ipsec` check gets the holds from the engine's own list, so a hold is no drift |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The first bind of a ze whose VPP was there before it (part 1).
- The adoption of a VPP whose record belongs to a feature that the configuration no longer uses (part 1).
- The end of the IPsec engine (part 2).

### The record

One file in `/run/ze-vpp`, beside `start-check`. It holds no key and no address.

| Field | Type | Meaning |
|-------|------|---------|
| Process | pidfd inode | The VPP process that the record is about. Another process makes the record absent |
| Format | number | A ze that does not know it takes nothing over, and reports the conflict |
| SPD | SPD id | The SPD that Ze made |
| SA ranges | list of first and last SAD id | The blocks from which Ze takes the ids of its SAs |

| Rule | Reason |
|------|--------|
| The SPD id is written before VPP is asked to make the SPD. A block of SA ids is written before the first id of it is used | A ze that is killed between the two leaves a record that names too much, and never an SPD or an SA that no record names |
| A block holds 1024 ids | A rekey then writes no file. A block starts above the highest id that VPP holds |
| The record goes when the SPD and the SAs are gone | No stale claim stays |
| A record that cannot be written does not stop IPsec | The tunnels matter more. A warning says that a later ze cannot take these rules over, and a stop then releases the rules as today (AC-10, AC-18) |

### When the next ze may take the SPD over

All of these hold, else it is a conflict, and VPP is left as it is.

| Condition | Read from |
|-----------|-----------|
| The record is about the process that Ze is connected to | The pidfd inode of the connection |
| VPP holds the recorded SPD, and no other SPD | `ipsec_spds_dump` |

The second condition answers the gap in `ipsec_spd_interface_dump`, which names an SPD by another number. When there is one SPD only, every bound interface in that dump holds it.

### Transformation Path

**Takeover (part 1).** "Old" is what the earlier ze left.

1. Ze reads the record, the SPD, its entries and the bound interfaces. It remembers the old entries, and it uses the old SPD as its own. It sends no unbind and no second bind.
2. It adds the IKE entries of the WAN interface and the final entries. An entry that VPP holds already with the same content is kept and counts as Ze's own.
3. When the WAN interface changed, it binds the new one, and then unbinds the old one, as at a commit.
4. The engine installs the operator's entries, as at any start. The old ones still work, so a session that they let in goes on.
5. **The old rules are settled,** before the first peer starts. For each old tunnel entry, Ze puts a hold in, then removes the entry. Then it removes each other old entry that the configuration does not ask for, and then every SA of the recorded ranges. It asks VPP whether they are gone.
6. The peers start. Each tunnel negotiates new keys.

**A hold** is an entry that drops, in the same direction and with the same addresses, protocol and ports as the tunnel entry it stands for. Its rank is the next one after that entry. Its role is `tunnel-hold`.

| Question | Answer |
|----------|--------|
| Why is the final `discard` entry not enough? | With `unmatched bypass` the packet would leave in the clear. With `discard` it would too, when an operator entry such as the ICMP `bypass` of the guide matches it after the tunnel entry |
| When does a hold end? | When a tunnel entry that overlaps it is in force, or at an apply that leaves no peer whose selectors overlap it |
| What does it cost? | With `unmatched bypass`, traffic for that tunnel is dropped until the tunnel is back. Without a hold it would pass in the clear |
| Why not keep the old tunnel entry and its SA? | See "Alternatives set aside" |

**A record that nobody asks for (part 1).** The operator can delete `vpn ipsec`, or choose `backend kernel`, while no ze runs. Then no IPsec backend for VPP is loaded, and the old rules would block traffic for ever. So the owner of a record registers with the VPP component two answers: whether the configuration still uses it, and how to remove it. When Ze adopts a VPP and the configuration no longer uses the record, the rules, the SAs and the record go.

**A normal end of the engine (part 2, C-1).**

1. Ze tells the VPP backend that it leaves. From then on, each tunnel entry that goes is replaced by a hold first.
2. The peers stop and the sockets close, as today. Each SA goes, with its keys.
3. The IKE entries, the operator's entries, the holds and the final entries stay, and the SPD stays bound. The record stays.
4. The backend closes its channel.

### The rules for each end

| Event | Backend `vpp` | Backend `kernel` |
|-------|---------------|------------------|
| ze stops, restarts or is upgraded, under systemd | The rules stay without keys (C-1). Today: all go | All rules go, as today. The kernel's SPD is for the whole host, and would go on acting for a daemon that is gone |
| ze stops, without systemd | The rules stay until ze ends VPP, a moment later. IPsec stops before VPP does | As above |
| The IPsec plugin restarts inside a running ze | The rules stay (C-1), and the plugin takes them over | As today |
| ze is killed or crashes | Everything stays, SAs included, as today. The next ze takes over (part 1) | As today |
| A commit deletes `vpn ipsec` | Rules, SAs and record go, as today | As today |
| A commit switches to another backend | The same | As today |
| VPP ends or restarts | Everything ends with it. The record is void | Not concerned |
| The record could not be written, and ze stops | All rules go, as today, with a warning | Not concerned |

### The SAs and their keys

| Time | What stays in VPP | For how long | Who removes it |
|------|-------------------|--------------|----------------|
| After a kill | Both SAs of each tunnel, with keys and counters. VPP goes on encrypting and decrypting with them | Until the next ze settles the old rules, or VPP ends. Nothing in VPP ends them earlier | The next ze, in step 5, before it starts a peer |
| After a normal stop | No SA and no key | - | The ze that stops |

**What the peer sees.**

| Time | The peer |
|------|----------|
| After a kill | The tunnel works on for the moment, and IKE is silent |
| The new ze settles the old rules | Packets stop in both directions |
| Ze starts the negotiation | Its first IKE_AUTH says INITIAL_CONTACT, and the peer drops its old session at once. For an EAP identity Ze may not say it (RFC 7296 Section 2.4), so the old session of the peer ends by its dead peer detection. The new tunnel works meanwhile |
| The peer must start the negotiation | It does so when its dead peer detection ends the old session. Until then the tunnel is down |
| After a normal stop | The same as today: no Delete, no answer, and a new session when ze is back |

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ dataplane package | Two more calls: "the first apply is done, settle the old rules" and "the engine leaves". The kernel backend answers both with nothing to do | No |
| Dataplane package ↔ VPP component | A record by owner name for the connected process, and the registration of its owner | No |
| Ze ↔ VPP | The IPsec messages that Ze uses today, and `ipsec_spd_interface_dump` | No |

### Changed-Wire Census

Two formats: the new record file, and one new value of an existing answer. No packet and no VPP message changes, and no YANG node: one description names the roles.

**Search evidence:** searched `ike-bypass` and `ospf-catch-all` (two roles of today) in `internal`, `pkg`, `cmd`, `test` and `website/data`, `PolicyRoleChildSA` and `PolicyRoleCatchAll` in `internal`, and `start-check` in `internal`, `test` and `docs` for the folder of the record, on 2027-01-01. Positive control: `policyRoleNames`, the producer of the role names, is found by the first search.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| The record file | writer | The VPP component, for the IPsec dataplane | New file, written as `writeStartFile` does | New. Other files of the folder are unchanged |
| The record file | reader | The VPP component, for the next ze | New | A file of another process or of another format is not used |
| `role` of `show vpn ipsec dataplane policy` | writer | `internal/component/ike/dataplane/policy_role.go`, `policyRoleNames` | The one list of role names | Adds `tunnel-hold`. The other values stay |
| `role` of `show vpn ipsec dataplane policy` | reader | `internal/component/ike/yang/ze-ipsec-cmd.yang`, the description of the command | Names the roles for the operator | The new role is added to the text |
| `role` of `show vpn ipsec dataplane policy` | reader | `internal/le/test/deployment/vppevidenceipsec_policy.go` and `vppevidenceipsec_tunnel.go` | Judge the rows of an established tunnel | Preserved: no hold exists once the tunnel is up. The new lab check reads the new role |
| `role` of `show vpn ipsec dataplane policy` | reader | `internal/le/site/terminaldemo/validate_topic_ipsec.go` | Judges the kernel backend | Preserved: the kernel backend makes no hold |
| `role` of `show vpn ipsec dataplane policy` | reader | `test/ipsec/dataplane-policy-spd-role.ci` | Expects roles of the kernel backend | Preserved |
| `role` of `show vpn ipsec dataplane policy` | reader | Operators and API clients outside the repository | The command registry serves it on every interface | One more value, while a hold exists. Ze is not released |

### Integration Points
- `BindPolicyInterface`, `reconcileDesiredStateLocked`, `allocSadID`, `ensureSPDCreated` - start from the record, and write it.
- `vppBackend.Close` - stays the full removal. The second way to end is beside it.
- `ikeEngineState.shutdown`, `applyConfigLocked` - say when the engine leaves, and when the first apply is done.
- The adoption in `internal/component/vpp` - asks the owners of records.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The engine calls the dataplane contract. Only the VPP backend speaks with VPP |
| No unintended coupling (components stay isolated) | Yes | The VPP component knows a record and its owner's name, and no word of IPsec |
| No duplicated functionality (extends existing, does not recreate) | Yes | The bind, the move, the add before delete and the file functions exist |
| Zero-copy preserved where applicable (refs, not copies) | N-A | No packet path |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | The owner of a record registers by name, as presence checks do |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | The role is added to `policyRoleNames`, the one list, and to the description that names the roles. The codes are registered by the engine's package |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Both defects are as read | The code named in Current Behavior, and the known problem in `docs/guide/vpp.md` | The design answers another problem | Phase 1: the lab check `ipsec-after-ze-killed` is red before any change | unvalidated |
| A-2 | An adopted VPP keeps the interface number of the WAN interface | The interfaces are in the same VPP process, and the next ze finds them by name | The SPD would hold another interface than the configured one | `ipsec-after-ze-killed` | unvalidated |
| A-3 | VPP judges a hold after the tunnel entry, and before an entry of a later rank | Ze patch 0109 orders entries by priority (`vppSameSPDScope`) | A hold would drop the traffic of a tunnel that is up | `TestHoldRanksAfterItsTunnel`, and the lab check | unvalidated |
| A-4 | No operator entry that overlaps a tunnel has the rank of its hold | `verifySPDOrder` refuses an overlap at the rank one below a tunnel-mode peer | Two entries of one rank would decide by chance | `TestHoldRanksAfterItsTunnel` | unvalidated |
| A-5 | The IPsec plugin ends before VPP does | It names `vpp` as an optional dependency. That plugins stop in reverse order was not read | Without systemd the removal of the SAs would fail. VPP ends anyway, so only log lines would be wrong | `TestEngineLeavesBeforeVPPEnds` | unvalidated |
| A-6 | A deleted `vpn` block reaches the engine as an empty one before the plugin ends | Comment at `OnConfigVerify` in `register.go` | The end of the plugin would leave the rules of a deleted configuration | `TestDeletedIPsecLeavesNothing` | unvalidated |
| A-7 | An SA with no entry that names it is gone after its delete, and its key with it | The fact on `ipsec_sad_entry_del`, and `deleteSADAndVerify` reads it back | Keys of a dead ze stay in VPP | `TestTakeoverRemovesTheOldSAs`, and the lab check reads the SAs | unvalidated |
| A-8 | `spec-ipsec-vpp-final-entry-before-bind` lands with the contract read here | Its uncommitted code in the working tree | The entry points of the takeover move | Read again when it has landed | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The takeover opens a window in the clear | A clear packet in the capture of the lab | No unbind is sent, and no old entry goes before its stand-in is in (AC-2, AC-3) |
| R-2 | Ze takes over an SPD that is not its own | The SPD of an operator loses its entries | The record must match the process, and the recorded SPD must be the only one (AC-5) |
| R-3 | ze is killed in the middle of a takeover | Old entries beside new ones | The record still names the SPD and all ranges, so the next ze does the same again (AC-8) |
| R-4 | A hold stays for a peer that never comes back | Traffic that `unmatched bypass` would pass is dropped | The finding `doctor-ipsec-tunnel-hold` names the networks and the ways out (AC-11) |
| R-5 | An operator stops ze for good and wonders why the WAN passes little (C-1) | A support question | The last log line says that the rules stay and gives the command that ends VPP. The guide says it too |
| R-6 | VPP refuses a hold or the delete of an old entry | An error from VPP in step 5 | The old tunnel entry stays when its hold is refused: it lets nothing out in the clear. `doctor-ipsec-spd-undo-incomplete` names what is left and the restart of VPP |
| R-7 | Ze's SPD holds an entry that an operator made with `vppctl` | An entry that no configuration names | It is removed in step 5: the SPD is Ze's. The guide says so |
| R-8 | The edits collide with the uncommitted edits of the spec this one depends on | A conflict in `vpp_policy.go`, `vpp_restored.go`, `apply.go` | This spec starts after they have landed |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Protected traffic leaves in the clear, or the WAN of a router is blocked after a restart of ze |
| How is it reverted? | Part 1 and part 2 are separate commits, and part 2 alone can go back. No configuration changes form |
| Who else touches this path? | `spec-ipsec-vpp-final-entry-before-bind` and `spec-ipsec-waits-for-vpp` in the same component. When IPsec waits for VPP, its late apply runs the same takeover |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze start` beside the VPP of a ze that was killed | → | Record, takeover, settlement, peers | The check `ipsec-after-ze-killed` of `./le test deployment vpp scenario ipsec-wireguard-vpp-memory`, and `test/vpp/vpp-ipsec-takeover.ci` |
| `ze start` without `vpn ipsec` beside such a VPP | → | The owner of the record, asked at the adoption | `test/vpp/vpp-ipsec-takeover-unwanted.ci` |
| A normal stop of ze (C-1) | → | The end of the engine that leaves the rules | `test/vpp/vpp-ipsec-stop-keeps-rules.ci` |

## Acceptance Criteria

AC-1 to AC-12 are part 1 and do not depend on C-1. **AC-13, AC-14 and AC-18 depend on C-1 (a).** AC-15 to AC-17 must hold with either answer.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | ze is killed with a tunnel up on VPP, and ze starts again, with systemd and without | The tunnel comes up and carries packets both ways, with the same VPP process and without a command of the operator. VPP holds one SPD, bound to the WAN interface | A VPP that Ze must replace, such as one of another release, ends with its rules. Then the start is an ordinary one |
| AC-2 | A host behind ze sends to the protected network from before the kill until the new tunnel is up | The packets cross the WAN encrypted before the kill, until ze settles the old rules, and again once the new tunnel is up. Those in between are dropped, and the capture of the WAN shows none in the clear. The SPD stays bound the whole time | IKE packets, and what an operator entry with `bypass` lets out for other addresses: both are clear by design |
| AC-3 | The same with `unmatched bypass`, and with `unmatched discard` beside an ICMP `bypass` entry of a later rank | The same as AC-2: a ping to the protected network is dropped until the tunnel is back, and is answered through the tunnel then | Traffic that no tunnel covered passes, as `unmatched bypass` says |
| AC-4 | The new ze has settled the old rules | When the first IKE packet of the new ze leaves, VPP's list of SAs is free of those of the earlier ze. The operator's entries and the final entries are those of the configuration | An SA that VPP refuses to delete is named in `ze show doctor` |
| AC-5 | VPP holds an SPD on the WAN interface, and there is no record, or the record is about another process, or VPP holds a second SPD | `doctor-ipsec-spd-interface-conflict` names the cause and the command that restarts VPP. ze and its other services run. Those SPDs keep their entries and their interface | The foreign SPD stays in force, because Ze cannot prove that it is its own |
| AC-6 | While no ze ran, the operator changed the WAN interface, `unmatched`, or the `policy` entries | After the start VPP holds the rules of the new configuration. The new interface is bound before the old one is released | None of the old rules: each would contradict the configuration |
| AC-7 | While no ze ran, the operator deleted `vpn ipsec` or wrote `backend kernel` | When ze adopts VPP, it removes the SPD, the SAs and the record, and the log says so. Traffic on the former WAN interface passes again | A VPP firewall stays in force, because it is not IPsec's |
| AC-8 | ze is killed at any step of a takeover | The next ze ends in the state of AC-4, and the tunnel comes up | None: a second SPD or an old SA would be the defect again |
| AC-9 | VPP refuses a final entry during a takeover | The old final entry of that direction and family stays in force until the new one is in. `doctor-ipsec-spd-catch-all-missing` reports it, and the retry of the other spec goes on | The old final entry, because without it unmatched packets pass |
| AC-10 | The record cannot be written | IPsec runs. A Warn line and `ze show doctor` name `doctor-ipsec-spd-record`, the file and the cause | The tunnels: a file must not cost them |
| AC-11 | A hold is in force | `show vpn ipsec dataplane policy` lists it with the role `tunnel-hold`. `ze show doctor` names `doctor-ipsec-tunnel-hold` with its networks. Both end when the tunnel is up, or when a commit removes the peer | A hold of another tunnel that is still away stays |
| AC-12 | VPP restarts, or ze starts with a new VPP | An ordinary start: the record is void, and the messages to VPP are those of before this work, in the same order | The record of the new process is written |
| AC-13 | `systemctl stop ze` with a tunnel up on VPP (C-1) | VPP keeps the SPD on the WAN interface with the IKE, operator and final entries, and a hold for each tunnel. Its list of SAs is empty. A ping to the protected network is dropped in VPP. The last IPsec line of the log says that the rules stay and how to end them | Traffic that an operator entry lets through passes, as while ze ran |
| AC-14 | ze starts again after AC-13, or after an upgrade that keeps VPP (C-1) | The takeover of AC-1, and the tunnel is up | The same as AC-1 |
| AC-15 | A commit deletes `vpn ipsec`, or switches to `backend kernel`, while ze runs | VPP's lists of SPDs and SAs are empty, and the record is gone. With `backend kernel` the tunnels come up in the kernel | None: the operator removed it |
| AC-16 | ze stops with `backend kernel` | The kernel's lists of policies and states are free of Ze's entries, as today | An entry that the kernel refuses to remove keeps the final entry beneath it, as today |
| AC-17 | ze stops without systemd | VPP ends with ze. The capture of the WAN shows no clear packet for the protected network between the two ends | None: VPP is gone |
| AC-18 | ze stops and the record is missing (C-1) | The rules are released as today, and a Warn line says that protected traffic can now leave in the clear | None: rules that nobody can take over would block the next ze |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Nothing. ze crashes and systemd starts it again | Adoption, record, takeover, holds, new tunnels | `ipsec-after-ze-killed` |
| 2 | Upgrades or restarts ze on a router with IPsec | The engine leaves, the rules stay, takeover (C-1) | `ipsec-after-ze-stopped` |
| 3 | Deletes `vpn ipsec` from the file while ze is down, and starts ze | Adoption, the owner of the record, removal | `test/vpp/vpp-ipsec-takeover-unwanted.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestTakeoverUsesTheRecordedSPD` (`dataplane`) | AC-1, AC-2: one SPD, no bind, no unbind, the order of the messages. Red today: the bind of a second SPD | |
| `TestTakeoverRefusesAnUnprovenSPD` (`dataplane`) | AC-5: no record, another process, a second SPD, an unknown format. VPP gets no message that changes anything | |
| `TestTakeoverRemovesTheOldSAs` (`dataplane`) | AC-4: every SA of the ranges, also one that no entry names | |
| `TestHoldReplacesATunnelEntry` (`dataplane`) | AC-3: the hold is in before the entry goes. A refused hold keeps the entry | |
| `TestHoldRanksAfterItsTunnel` (`dataplane`) | A-3, A-4 | |
| `TestHoldEndsWithItsTunnelOrPeer` (`engine`) | AC-11 | |
| `TestTakeoverAfterAChangedConfiguration` (`dataplane`) | AC-6 | |
| `TestKilledTakeoverIsRepeated` (`dataplane`) | AC-8: stops after each message in turn, and starts again | |
| `TestRefusedFinalKeepsTheOldOne` (`dataplane`) | AC-9 | |
| `TestRecordIsWrittenBeforeVPPChanges` (`dataplane`) | The rules of the record, AC-10 | |
| `TestOldRulesAreSettledBeforeThePeers` (`engine`) | AC-4: no peer before the settlement | |
| `TestUnwantedRecordIsRemoved` (`dataplane`) | AC-7 | |
| `TestOwnerRecordBelongsToOneProcess` (`vpp`) | AC-12: the record file, its owner and its registration | |
| `TestEngineLeavesTheRulesInVPP` (`engine`, `dataplane`) | AC-13, AC-18 (C-1) | |
| `TestEngineLeavesBeforeVPPEnds` (`engine`) | A-5, AC-17 | |
| `TestDeletedIPsecLeavesNothing` (`engine`) | A-6, AC-15 | |
| `TestKernelBackendReleasesAtAStop` (`engine`) | AC-16 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| SA id of a range in the record | 1 to 4294967294 | 4294967294 | 0 | 4294967295, and a last id below the first |
| SPD id in the record | 1 to 4294967294 | 4294967294 | 0 | 4294967295 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `vpp-ipsec-takeover` | `test/vpp/vpp-ipsec-takeover.ci` | The stand-in for VPP outlives a killed ze and refuses a second SPD, as VPP does. The next ze reports no conflict, and the stand-in holds one SPD | |
| `vpp-ipsec-takeover-unwanted` | `test/vpp/vpp-ipsec-takeover-unwanted.ci` | The next ze has no `vpn ipsec`. The stand-in holds no SPD after the start | |
| `vpp-ipsec-stop-keeps-rules` (C-1) | `test/vpp/vpp-ipsec-stop-keeps-rules.ci` | ze stops. The stand-in holds the SPD and no SA | |

### Interop Tests (Scope: protocol)

No message on the wire changes, so no run against another implementation is owed. The proof is on real VPP v26.06. The peer there is a second ze on the Linux kernel.

| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `ipsec-wireguard-vpp-memory`, at its place `zeComesBack` | `internal/le/test/deployment/` | ze with the kernel backend | Check `ipsec-after-ze-killed`: a long ping runs, ze starts beside its VPP, and the capture of the WAN holds no clear packet. VPP has the same PID and one SPD, no old SA, and both tunnels carry packets. Once more with `unmatched bypass`. Red today: the conflict, and no tunnel | |
| The same | `internal/le/test/deployment/` | ze with the kernel backend | Check `ipsec-hold-shows-cleartext`, the negative control: when the lab deletes the holds with `vppctl`, the same capture shows clear packets with `unmatched bypass` | |
| `./le test qemu vpp-unit`, the guest with systemd (C-1) | `internal/le/test/qemu/` | A peer in a network namespace of the guest | Check `ipsec-after-ze-stopped`: `systemctl stop ze`, a ping that VPP drops, `systemctl start ze`, and the tunnel is back | |

## Subsystems changed
- `internal/component/ike/dataplane` - the takeover, the use of the record, the holds and their role, and the second way to end the VPP backend
- `internal/component/ike/engine` - the settlement between the first apply and the peers, the end of a hold, the end of the engine, the doctor codes
- `internal/component/ike/yang` - the description that names the roles
- `internal/component/vpp` - the record of a named owner for one VPP process, and the question to its owner at an adoption

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No setting: the operator has nothing to choose. One description in `internal/component/ike/yang/ze-ipsec-cmd.yang` names the new role |
| YANG validation constraints | N-A | No leaf |
| YANG custom validators | N-A | No leaf |
| CLI commands/flags | No | Existing views show the holds |
| CLI grammar (keyword before value) | N-A | No new word is typed |
| Editor autocomplete | N-A | No leaf |
| Functional test for new RPC/API | Yes | The three `test/vpp/vpp-ipsec-*.ci` files above |
| Pipe completeness | No | The views keep their path |
| Env var registration | No | None |
| Doctor check for runtime dependencies | Yes | `internal/component/ike/engine`: runtime checks for the record file and for the holds, in `engineDoctorChecks` |
| Doctor code per problem class | Yes | New: `doctor-ipsec-spd-record` (the record cannot be written or read) and `doctor-ipsec-tunnel-hold` (traffic of a tunnel is dropped until it is back). Changed fix: `doctor-ipsec-spd-interface-conflict`. Used as it is: `doctor-ipsec-spd-undo-incomplete`, for an old entry or SA that VPP does not remove |
| Prometheus counters/metrics | No | The findings carry the state |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/ikev2-engine.md` |
| 2 | Config syntax changed? | No | - |
| 3 | CLI command added/changed? | No | - |
| 4 | API/RPC added/changed? | No | - |
| 5 | Plugin added/changed? | No | - |
| 6 | Has a user guide page? | Yes | `docs/guide/ipsec.md` ("The catch-all entry", "When the entry is not there", "Reading the kernel dataplane"), `docs/guide/vpp.md` ("When Ze restarts and VPP does not", and the table of doctor codes) |
| 7 | Wire format changed? | No | - |
| 8 | Plugin SDK/protocol changed? | No | - |
| 9 | RFC behavior implemented, changed, or newly proven? | No | The rows of RFC 4301 keep their gaps |
| 10 | Test infrastructure changed? | No | New checks in an existing scenario |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | See "Public Pages" |
| 12 | Internal architecture changed? | Yes | `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (lifetime of the SPD, takeover), `docs/architecture/ike/ipsec-7-ikev2-engine.md` (shutdown), `docs/architecture/vpp-direct-start.md` (the files in `/run/ze-vpp`) |
| 13 | Route metadata keys added/changed? | No | - |
| 14 | Prometheus counters added/changed? | No | - |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | - |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | The three architecture pages above, and `docs/architecture/ike/ipsec-dataplane-inspection.md` for the role. Run `./le spec citation anchors` at each phase for the others |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | The roles that `docs/guide/ipsec.md` names |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/ikev2-engine.md` | That tunnels on VPP come back after a crash of ze | 3 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/vpp.md`, `docs/guide/ipsec.md` | The "Known problem" of the VPP guide ends. The IPsec guide says that nothing stays after a stop | 3 and 4 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none: grep -rln "engine stops" website/use-cases website/faq` | No page says what stays after a stop | - |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `none: grep -il "ipsec" docs/comparison.md website/compare/nos.md` | Neither page names IPsec | - |
| Wiki (`grep -il "ipsec" ../wiki/*.md`) | `../wiki/ipsec.md`, `../wiki/vpp.md` | They follow the two guides | wiki sync |

## Design presentation

### What changes

**Part 1.** When ze dies and VPP does not, the next ze takes its own IPsec rules over. The rules never leave the WAN interface. Traffic for a tunnel is dropped for the moment that the tunnel needs to come back, and it never leaves in the clear.

**Part 2, if Thomas agrees (C-1).** When ze stops as it should and VPP runs on, the rules stay in VPP and the keys go. Traffic for the tunnels is dropped until ze is back.

| Part of Ze | Role |
|------------|------|
| VPP component | Keeps one small record for each VPP process, and asks the owner of a record whether it is still wanted |
| VPP backend of IPsec | Writes the record, takes the old rules over, puts holds in |
| IPsec engine | Says when the first apply is done, when a tunnel is up, and when it leaves |

### Before and after

The texts of "after" are the intended ones.

1. The log after a crash (part 1).

| Before | After |
|--------|-------|
| `ERROR ike: vpp: cannot bind IPsec SPD to interface "wan": the interface already holds another VPP SPD code=doctor-ipsec-spd-interface-conflict`. No tunnel until VPP restarts | `INFO ike: took over the IPsec rules that an earlier ze left in VPP interface=wan`, then `INFO ike: removed what the earlier ze left entries=9 sas=2 holds=2`, then `ike peers started`, as at any start |

2. `ze show doctor` after a crash (part 1).

| Before | After |
|--------|-------|
| `doctor-ipsec-spd-interface-conflict`, for as long as VPP runs | For the seconds until the tunnel is up: `doctor-ipsec-tunnel-hold`, "Traffic between 10.1.0.0/24 and 10.2.0.0/24 is dropped, because its tunnel is not back yet. An earlier ze had it, and Ze lets nothing of it out in the clear. Look at the peer with `ze show vpn ipsec`. To end the hold, delete the peer and commit." Then nothing |

`ze doctor` runs in a process of its own and cannot see the engine. It reports neither.

3. `ze show vpn ipsec` after a crash (part 1).

| Before | After |
|--------|-------|
| Peers without a working Child SA | Each peer with its Child SA, as before the crash, with new SPIs |

4. `ze show vpn ipsec dataplane policy` while a tunnel is away.

| Before | After |
|--------|-------|
| The tunnel has no entry | Two entries for the tunnel, `in` and `out`, action `discard`, role `tunnel-hold` |

5. `systemctl stop ze` under systemd (part 2, C-1). While ze is stopped, no ze command can answer, so the log is the place.

| Before | After |
|--------|-------|
| No message. VPP forwards, and a packet for the protected network leaves in the clear when a route takes it | `INFO ike: VPP runs on, so the IPsec rules stay in it and protected traffic is dropped until ze is back. No key stays. end-vpp="sudo systemctl stop ze-vpp@<release>.service"`, with the release of this host in the command |

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Unbind the old SPD and bind a new one | Between the two, VPP judges no packet, and protected traffic leaves in the clear |
| Fill a second SPD and change the binding at once | VPP has no message for that. It refuses a second SPD while one is bound, and the unbind opens the window |
| Restart VPP when old rules are found | All traffic of the router stops, for a VPP that works. The decisions on VPP recovery forbid it |
| Know the SPD from `ipsec_spd_interface_dump` | That dump answers the place of the SPD in VPP's memory and not its id. A reviewer proposed this read. The record with the rule of one SPD replaces it |
| Take every SPD in Ze's own VPP as Ze's | An operator can make one with `vppctl`. Without a record Ze would delete it |
| Keep each old tunnel entry and its SA until the new one is in | The reviewer's proposal for `unmatched bypass`. The SA has no lifetime any more, which RFC 4301 Section 4.4.2.1 asks for, and nobody can rekey or delete it. With a peer that never comes back it stays for ever. A hold lets as little out, and holds no key. The price: a tunnel whose peer must start the negotiation is down until that peer notices, where the old SA could have carried packets on |
| Holds for `unmatched bypass` only | An operator `bypass` entry of a later rank matches protected traffic with `discard` too |
| Store the keys, so that the next ze goes on with the IKE session | Keys on a disk or in `/run`, and two ends whose message numbers no longer agree |
| The record in Ze's database | It would survive a reboot and travel in backups, and it is true for one process only |

### Documents departed from

- `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, section "SPD dispositions". **This departs from the owner decision of 20 October 2026 (Q6 B).** The page says that after the exit Ze holds no SPD entry and no SA and is "not acting as an IPsec implementation then (owner decision 2026-10-20)." That decision was made for the Linux kernel. Its SPD is for the whole host, and an entry left there acts for a daemon that is gone. VPP is another case: it is the router's forwarding, it runs on by design, and the next ze takes the rules over. After this work the page says: the kernel backend releases its SPD at every exit, as decided. The VPP backend keeps its rules, without keys, when it leaves a VPP that runs on. Before: a packet for a protected network, sent during `systemctl restart ze`, leaves in the clear. After: it is dropped. **If Thomas chooses (b), this departure falls away and the page stays.**
- `docs/guide/ipsec.md`, section "When the entry is not there". The row "Before the first configuration is applied, and after the engine stops" says that the engine holds no SPD entry and no SA. After this work that is so for the kernel. A new row says for VPP: after a stop under systemd the rules stay in force, without keys, and traffic for the tunnels is dropped. It depends on C-1 as well.

### Choices for Thomas

**C-1 is open. Thomas was asked and has not answered (1 January 2027).** Part 1 does not wait for it. The question: when you stop, restart or upgrade ze on a router where VPP runs on, may the IPsec rules stay in VPP, so that traffic for the tunnels is dropped instead of leaving in the clear?

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | What stays in a VPP that runs on when ze stops | (a) Recommended: the rules stay and the keys go. They end when VPP ends, when `vpn ipsec` is deleted, and when IPsec moves to the kernel. (b) The rules go, as today and as decided on 20 October 2026 | Open |

| Question | (a) The rules stay | (b) The rules go |
|----------|--------------------|------------------|
| What does the operator see at `systemctl restart ze`? | The tunnels pause and come back. Nothing leaves in the clear | The tunnels pause and come back. In between, packets for the protected networks can leave in the clear. Today no message says so; with (b) this spec adds a Warn line |
| What is blocked while ze is stopped? | What was blocked while ze ran, and the tunnels. With `discard`, everything on the WAN that no `policy` entry lets through: SSH, BGP and ping too, unless the operator wrote a `bypass` for them | Nothing. VPP forwards every packet that has a route |
| How does an operator stop ze for good? | The operator also stops the unit of VPP, with the command in the log, or deletes `vpn ipsec` first | The operator stops ze. VPP goes on forwarding without protection |
| What does RFC 4301 say? | VPP is then still the place where the boundary is enforced. Section 4.4.1: the SPD "must be consulted during the processing of all traffic". Section 5: a packet with no policy "MUST be discarded". (a) does both | The sections read say nothing about a stopped IKE daemon. (b) holds only if the router is read as no IPsec implementation while ze is stopped, as the decision of October says. But it forwards the same networks over the same link meanwhile |
| Cost | The WAN stays restricted until ze is back. That is the point, and the risk R-5 | The clear window at each restart and upgrade, for as long as ze needs to come back |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)**. Fill `zeComesBack` with the check `ipsec-after-ze-killed`, write `vpp-ipsec-takeover.ci`, and see both red. Add the record of a named owner to the VPP component, and the two calls to the dataplane contract.
   - Tests: `ipsec-after-ze-killed`, `vpp-ipsec-takeover`, `TestOwnerRecordBelongsToOneProcess`
   - Verify: red, because VPP refuses the second SPD. This settles A-1
2. **Phase: The takeover (part 1)**. Write the record, take the SPD over, holds, settlement, the refusals.
   - Tests: the `dataplane` rows of the unit tests, `TestOldRulesAreSettledBeforeThePeers`, `TestHoldEndsWithItsTunnelOrPeer`
   - Verify: the two tests of phase 1 get green
3. **Phase: Leftovers that nobody wants, and what the operator reads (part 1)**. The owner asked at an adoption, the doctor codes, the pages for part 1. The known problem leaves `docs/guide/vpp.md`.
   - Tests: `TestUnwantedRecordIsRemoved`, `vpp-ipsec-takeover-unwanted`, `ipsec-hold-shows-cleartext`
   - Verify: part 1 is complete and can be committed without an answer to C-1
4. **Phase: The stop (part 2, only after C-1 is answered)**. With (a): the end that leaves the rules, its log line, the two pages departed from. With (b): the Warn line at a stop, and nothing else.
   - Tests: `TestEngineLeavesTheRulesInVPP`, `TestEngineLeavesBeforeVPPEnds`, `TestDeletedIPsecLeavesNothing`, `TestKernelBackendReleasesAtAStop`, `vpp-ipsec-stop-keeps-rules`, `ipsec-after-ze-stopped`

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Each row of "The rules for each end" has code and a test |
| Correctness | No message to VPP takes an old entry away before its stand-in is in |
| Security | No key in the record, in the log or in a finding. No path reports a protection that is not in force |
| Ownership | No message changes an SPD that the record does not prove |
| Locks | The settlement runs under `applyMu`. No call from the backend into the engine while it holds its own lock |
| Operator errors and doctor codes | Each finding gives a command that can be pasted, with the release of this host in the name of the unit |
| Stale comments | The comments that say a killed ze leaves state that nothing can identify (`vppBackend.Close`), and that the SPD is released on every exit (`releaseSPD`, `runEngine`), are corrected |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Tunnels come back after a kill | `./le test deployment vpp scenario ipsec-wireguard-vpp-memory` |
| The rules of the takeover and of the stop | `./le test unit pkg path ./internal/component/ike/dataplane path ./internal/component/ike/engine path ./internal/component/vpp` |
| The operator's view | The three `test/vpp/vpp-ipsec-*.ci` files |
| The codes are registered | `ze show diagnostic doctor-ipsec-tunnel-hold` and `ze show diagnostic doctor-ipsec-spd-record` print their description |
| A stop under systemd (C-1) | `./le test qemu vpp-unit` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Fail open | No unbind during a takeover, and no time with a tunnel entry gone and no hold in |
| Forged record | Who may write `/run/ze-vpp`. A record can name an SPD and numbers of SAs, and nothing that lets traffic pass |
| Input validation | A record with an id out of range, an unknown format or too many ranges is not used |
| Keys | After a stop, and after a settlement, VPP lists no SA of the earlier ze |

### Failure Routing
| Failure | Route To |
|---------|----------|
| The lab check is green before any change | Back to A-1: read why VPP did not refuse |
| A hold drops the packets of a tunnel that is up | Back to A-3 and A-4 |
| Clear packets in the capture during a takeover | STOP. Read the order of the messages before another change |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| None taken over | - | - |

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| A record in `/run/ze-vpp`, by the VPP component | The database of Ze, a marker inside VPP | It lives as long as VPP does. VPP has no name field for an SPD or an SA |
| The recorded SPD must be the only one in VPP | Read which SPD is bound | The dump answers another number than the id |
| One mechanism, the hold, for both parts and both values of `unmatched` | Old entries kept for `bypass`, removed for `discard` | One rule to test, no key without an owner, and no clear packet through a later `bypass` entry |
| The old rules are settled before the peers start | Settle when the new tunnels are up | The order is the same at each start, and no old key meets a new session |
| The stop leaves the rules without asking whether VPP outlives ze | Ask the VPP component first | Without systemd VPP ends a moment later and takes them with it. The stop needs no knowledge of systemd |

## Known Limitations
- **Between a kill and the next ze, VPP encrypts with the old SAs and without a lifetime.** Nothing in VPP ends an SA by time. If nobody starts ze again, the keys stay until VPP ends.
- **The first boot has a clear window of its own:** the links come up before IPsec binds its rules. `spec-ipsec-waits-for-vpp` describes it in its Known Limitations and says that it needs a spec that does not exist yet. This spec does not close it.
- **Rules of a ze from before this work have no record.** The first ze with this work reports the conflict, and VPP restarts once. Ze is not released, so no router in service meets it.
- **`ze doctor` in a process of its own does not see a hold.** `ze show doctor` does.

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4301 Section 5 | `unmatched discard`: a packet that no policy matches is discarded during a takeover, and while no ze runs (C-1) | `unmatched bypass` passes what no tunnel covered | `ipsec-after-ze-killed`, `ipsec-after-ze-stopped` | `ipsec-after-ze-killed` with `unmatched bypass` |
| RFC 4301 Section 4.4.2.1 | An SA whose IKE session is gone is ended by the next ze, before it starts a peer | None | `TestTakeoverRemovesTheOldSAs` | None: no option changes it |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-18 all demonstrated, or AC-13, AC-14 and AC-18 dropped by the answer to C-1
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests: the real VPP scenario

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/release/fixes/spec-ipsec-rules-outlive-ze-in-vpp.md` only, in the same `./le commit create` script (commit A preserves the spec in history)
