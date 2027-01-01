# Spec: ipsec-rules-outlive-ze-in-vpp

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | protocol |
| Priority | P1 |
| Subsystem | ipsec |
| Release reason | An IPsec router whose ze crashes loses its tunnels until VPP restarts |
| RFC gaps | - |
| Depends | `spec-ipsec-vpp-final-entry-before-bind` (its code is on `main` since `f153abcc31`, and this spec is written against it) |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

VPP runs on when ze is killed or crashes, on any host. The IPsec rules (the SPD) then stay in VPP, on the WAN interface. The next ze does not know them. It makes a second SPD, and VPP refuses it, because VPP takes one SPD for each interface. No tunnel comes up until VPP restarts. This was found by reading the code on 1 January 2027. It was not run.

**Goal:** the next ze takes the rules over, tunnels come back by themselves, and no protected packet leaves in the clear on the way.

**How:** Ze gives its SPD and its SAs fixed numbers, which VPP lets it choose. The next ze finds its own rules in VPP's lists by these numbers. Nothing is stored beside VPP.

Two rules hold for the whole takeover:

| Rule | Reason |
|------|--------|
| No protected packet leaves in the clear | That is what IPsec is for |
| The rules are never unbound from an interface that the configuration still uses and where VPP judges packets | VPP judges no packet on an interface without an SPD. Two unbinds remain. When the configuration names another WAN interface, the old one is released after the new one is bound. A dead binding, where VPP judges nothing, is taken away and made again |

**Words.** A *tunnel entry* is the rule that sends packets into a tunnel (`PROTECT`). An *operator entry* comes from `vpn ipsec policy`, and a *final entry* from `unmatched`. A *hold* drops the traffic of one peer until its tunnel is back. *Old* is what an earlier ze left. The *rank* is an `order` or a `policy-priority`: VPP tries the lower number first.

**When VPP outlives ze.**

| How ze ends | VPP | The IPsec rules in VPP | This spec |
|-------------|-----|------------------------|-----------|
| It is killed or crashes, on any host | Runs on | Stay, with their SAs | The takeover |
| A self-update, which replaces the ze process by `exec` and ends nothing first | Runs on. The next ze replaces it when its release carries another VPP | Stay, with their SAs | The same takeover |
| A planned restart (`ze request restart`), with systemd | Runs on | ze takes them out on its way out (by reading, not run) | Unchanged. A later part, see C-1 |
| A stop, and `systemctl restart ze`, on any host; `ze request restart` without systemd | Ends with ze | End with VPP | Not concerned |

Thomas ruled on 1 January 2027 that VPP stops when ze stops (`plan/records/ruling-vpp-stops-with-ze.md`). So nothing forwards after a stop.

**This spec also owns the dead binding while ze runs.** When the WAN interface is deleted and made again with the same number, VPP still lists the binding but judges no packet there. Ze takes that listing for a working binding, at a start and while it runs (AC-15, AC-16).

**Nothing here waits for an answer.** The one open question, C-1, concerns the planned restart alone. It is a later part with a spec of its own.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - boundaries, compile tags, persistent state
  → Constraint: `internal/component/ike/dataplane` is ungated, so new answers are declared there and the VPP files hold the code under `ze_vpp`. The VPP component may not name IPsec: IPsec registers with it.
- [ ] `docs/architecture/core-design.md` - Design decisions
  → Constraint: ze always starts. A takeover that fails is reported, and never ends ze.
- [ ] `docs/architecture/ike/README.md`, `docs/architecture/ike/ipsec-7-ikev2-engine.md` - the engine, backend switch, reload, shutdown
  → Constraint: every writer of the engine state holds `applyMu`. Peers start in `OnAllPluginsReady`, after the first apply, so the old rules can be settled before any IKE packet leaves.
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - Facts, SPD dispositions, VPP recovery
  → Decision: the SPD has the lifetime "first apply to exit" (owner decision of 2026-10-20, Q6 B in `releaseSPD`). This spec keeps it: an exit that runs `releaseSPD` still takes the rules out.
  → Constraint: a dump of SPD entries carries no address family, and VPP answers "IPv4" for an address whose first 12 octets are zero. A delete must name the family, so the takeover puts it back (`vppRestoreSPDFamily` in `vpp_readback.go`) before it treats an old entry as its own.
  → Constraint: `ipsec_spd_interface_dump` answers the pool index of an SPD and not its id. So the dump cannot say by itself which SPD an interface holds.
  → Constraint: VPP finds an SPD entry by its whole content. An SA with a reference from an entry stays although its delete answers 0.
  → Constraint: VPP ends no SA by time, and gives an SPD and an SA no name ("Facts", two rows of 2027-01-01). Each has only the number that its creator chose.
  → Constraint: VPP takes any 32-bit number that is not in use, for an SPD and for an SA. An SPD number is free once the SPD is deleted. An SA number is free only when nothing refers to the SA any more, and a second delete takes the reference of an entry that still uses it ("Facts", rows of 2027-01-01 on the ids). So Ze deletes an SA only when no entry names it.
  → Constraint: VPP keeps the binding of an interface number when that interface is deleted, and a new interface with that number then reads as bound while VPP judges none of its packets ("Facts", row of 2027-01-01). So a listed binding is no proof that VPP judges packets there.
  → Constraint: of two outbound entries of one priority, VPP tries the one added last first. Inbound, DISCARD wins ("Facts", third row of 2027-01-01).
  → Constraint: inbound, an ESP packet finds its tunnel entry by SPI and addresses before any `DISCARD` is asked, and a decrypted packet passes on a mark (Ze patches 0106 and 0109, `third_party/vpp-patches-v26.06/README.md`). So an inbound `DISCARD` of any rank stops clear packets, and no tunnel.
  → Constraint: two peers may overlap, and their `policy-priority` orders them. At one priority Ze refuses the second tunnel ("Policy ownership", `innerSelectorRegistry`).
  → Constraint: for IPv4 outbound, VPP can pass over an entry that stands in one group of four with an earlier entry of the same addresses and another protocol or port ("Facts", fourth row of 2027-01-01).
- [ ] `docs/architecture/ike/ipsec-dataplane-inspection.md` - what the dataplane views show
  → Constraint: an entry that Ze installs has a role. A new kind of entry needs a role of its own, or the view shows it as unknown.
- [ ] `docs/guide/ipsec.md` - "The catch-all entry", "When the entry is not there"
  → Constraint: the page promises that the engine holds no entry after it stops, and that at a stop the `policy` entries go and the catch-all goes last. Both stay true. A ze that is killed is a case that the page does not name yet.
- [ ] `docs/architecture/vpp-direct-start.md` - when a ze finds its VPP running
  → Constraint: a ze adopts only a VPP of its own with the same files. Two releases of ze can carry the same VPP, so the next ze can be another release.
  → Constraint: VPP outlives a ze that died, on every host, and with systemd also one that announced a planned restart. It never outlives a ze that stopped.
- [ ] `docs/research/vpp-deployment-reference.md`, `docs/architecture/vpp-host-tuning.md` - Design decisions on VPP
  → Constraint: a VPP that answers and holds data of Ze is adopted and not killed. So "restart VPP" is no repair for leftover rules.
- [ ] `plan/records/ruling-vpp-stops-with-ze.md` - what Thomas ruled, and what is still open
  → Decision: a stop of ze ends VPP on every host. Whether the rules of IPsec stay through `ze request restart` is asked and not answered.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4301.md`, and RFC 4301 Sections 4.4.1, 4.4.2.1 and 5 in full text
  → Constraint: Section 4.4.1: the SPD "must be consulted during the processing of all traffic (inbound and outbound), including traffic not protected by IPsec, that traverses the IPsec boundary".
  → Constraint: Section 5: "If no policy is found in the SPD that matches a packet (for either inbound or outbound traffic), the packet MUST be discarded."
  → Constraint: Section 4.4.2.1: an SA has a lifetime, "a time interval after which an SA must be replaced with a new SA (and new SPI) or terminated". VPP ends no SA by itself, so an SA without its ze has no end.
- [ ] `standards/rfc/short/rfc7296.md`, and RFC 7296 Section 2.4 in full text
  → Constraint: INITIAL_CONTACT lets the peer delete its other IKE SAs with Ze ("MAY"), and does not oblige it.

**Key insights:**
- VPP gives an SPD and an SA a number and no name, and lets Ze choose the number (Facts of `ipsec-8-ikev2-child-xfrm.md`). Ze runs only its own VPP, so a number that Ze always uses says whose the rules are.
- The rules must never be unbound during a takeover. VPP judges no packet on an interface without an SPD.
- An old SA cannot be used on. Its IKE SA was in the memory of the ze that is gone, so nobody can rekey it, delete it or end it in time.
- A rule that only drops can stand in for a tunnel that is away. It needs no key.

## Current Behavior (MANDATORY)

**Source files read:** (read on 1 January 2027, with the code of the spec this one depends on)
- [ ] `internal/component/ike/dataplane/vpp.go` - `newVPPBackend` starts with no SPD id and no SA. `Close` calls `removeInstalled`, which removes what this ze put in VPP and nothing else. The comment of `Close` says that a killed ze leaves the state and that nothing can identify it. `firstFreeSadID` steps over every SA that VPP holds
- [ ] `internal/component/ike/dataplane/vpp_policy.go` - `ensureSPDCreated` and `freeSPDID` take the lowest free id, so a second SPD beside an old one. `bindPolicyInterfaceLocked` puts the IKE entries and the final entries in before it binds. `bindSPDToInterface` and `vppSPDBindError` turn the answer -12 into `ErrPolicyInterfaceSPDConflict`, and then the new entries and the new SPD are rolled back. When the SPD is bound to the right interface already, `bindPolicyInterfaceLocked` sends no bind: it refreshes the IKE entries and, with `bestEffort`, puts a missing final entry in. `deleteSupersededSPDEntries` removes the earlier form of an entry after the new one is in. `vppSPDEntryMatchesDump` compares an entry of Ze with one that VPP lists. `vppSameSPDScope` takes an entry without a recorded role for one of the same scope, so an operator entry with the selector of an old tunnel entry would delete it. `bindPolicyInterfaceLocked` and `PolicyInterfaceBound` compare the interface number with their own memory, and do not ask VPP whether it judges packets there
- [ ] `internal/component/ike/dataplane/vpp_readback.go` - `vppRestoreSPDFamily` puts back the address family that a dump lacks, and answers "either" when nothing decides it. It refuses an entry that mixes the families. `dumpSADLinksLocked` reads the tunnel ends of each SA, and a tunnel entry names its SA. So an old tunnel entry tells the address of its peer
- [ ] `internal/component/ike/engine/spd_order.go` - `peerConfiguredPolicies` gives each configured selector of a peer at its `policy-priority`, outbound from local to remote and inbound from remote to local. `spdOrderRefusals` refuses an operator entry that overlaps one of them at that rank. One rank below, a tunnel-mode peer has only the entries that a Linux kernel needs for forwarding, so an operator entry from local to remote is accepted there. A start is not refused: `warnSPDOrderAtStart` logs the same pairs and both go in
- [ ] `internal/component/ike/engine/child.go` - `installChildDataplane` puts the entries of a Child SA in one by one, inbound first, and takes them all back when one is refused. `childPairPolicy` gives each the name of its peer and the `policy-priority`
- [ ] `internal/component/ike/dataplane/vpp_restored.go` - `reconcileDesiredStateLocked` replays what this ze holds in memory. It helps after a lost connection, and not after a new ze
- [ ] `internal/component/ike/engine/apply.go` - `applyPolicyInterface` binds with the final entries at the first apply. `retryPolicyInterface` tries a refused bind again. `shutdown` stops the peers, closes the sockets and calls `releaseSPD`. `applyReloadWithBackendSwitch` and `teardownEmptyPolicyInterfaceCatchAll` remove the rules at a commit
- [ ] `internal/component/ike/engine/final_entry_retry.go` - a refused bind, final entry or operator entry is tried again every 10 seconds, on VPP too (`finalEntryRetry`, `retryRefusedFinalEntries`). It cannot end the conflict of this spec, because the old SPD stays bound
- [ ] `internal/component/ike/engine/register.go` - the deferred end of `runEngine` calls `shutdown` and then `dataplane.CloseBackend`. It does not ask whether ze stops or restarts. The callback of `OnAllPluginsReady` starts the peers after the first apply
- [ ] `internal/component/ike/engine/reconcile.go` - `stopPeerSession` removes the Child SA. `Stop` sends no Delete to the peer; only `clear` does
- [ ] `internal/component/ike/engine/auth.go` - the first IKE_AUTH request carries INITIAL_CONTACT, except for an EAP identity. A responder never sends it
- [ ] `internal/component/vpp/runningvpp.go` - `settleOldVPP` adopts the VPP that an earlier ze left, or ends it. `endVPPLeftByManager` ends VPP when ze stops, and leaves it at a planned restart with systemd
- [ ] `internal/component/config/system/selfupdate.go` - `defaultRestart` replaces the ze process by `exec`
- [ ] `internal/test/vppstub/vppstub_ipsec_pppoe_vrrp.go` - the stand-in for VPP. `ipsecInterfaceAddDelSPD` accepts a second SPD on an interface, which real VPP refuses. `ipsecSPDEntryAddDel` keeps one entry for each priority, direction and SA, so the final entries of IPv4 and IPv6 are one entry there. Nothing answers `ipsec_spd_interface_dump`
- [ ] `internal/le/test/deployment/vppevidencememory.go` - `forwardsWithoutZe` kills ze and proves that VPP carries both tunnels on. `zeComesBack` is an empty place after it

Read beside them in `internal/component/vpp`: `useConnectedVPP` and `runManagedStartupSteps` in `lifecycle.go` and `startup_cli.go`, which run between the adoption of a VPP and its ready event, and how features and checks register by name (`StartupFeature`, `RegisterPresenceCheck`).

### Does the defect hold?

By reading, yes. A new backend has the SPD id 0, takes the next free id, and its bind is refused. `docs/guide/vpp.md` has it as a known problem ("When Ze restarts and VPP does not").

The operator sees the finding `doctor-ipsec-spd-interface-conflict`. Its fix is a look at VPP, and the guide says to restart VPP. The old SAs carry packets until the peer drops them: when a new IKE session replaces the old one, or at its dead peer detection.

**Behavior to preserve:**
- The order of the spec this one depends on: the final entries are in before any bind.
- A VPP that restarted, a first start, and the kernel backend, in every path.
- A commit that deletes `vpn ipsec` or switches the backend takes everything out of VPP.
- A bind that VPP refuses for an SPD that does not have Ze's number is a conflict, and that SPD is left alone.
- An end of ze that runs its cleanup takes the rules and the SAs out of VPP, a planned restart too.
- A stop of ze sends no Delete to the peer.

**Behavior to change:**
- A new ze takes over the rules of an earlier one that did not clean up.
- Ze asks VPP whether it judges packets on the WAN interface before it calls the rules bound there, at a start and while it runs.
- The SPD and the SAs of Ze have fixed numbers, in place of the lowest free SPD number and of the SA numbers above the highest one in VPP.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The number of Ze's SPD | `ensureSPDCreated`, `freeSPDID` in `vpp_policy.go` | Takes the lowest number that VPP does not hold | Replaces: `freeSPDID` goes, and the SPD has one fixed number |
| The numbers of Ze's SAs | `allocSadID`, `firstFreeSadID` in `vpp.go` | One above the highest number in VPP, then counting up | Extends: the same, inside Ze's range |
| Files that belong to one VPP process | `internal/component/vpp/startfiles.go`, `writeStartFile` | Keep what one process of Ze must tell another about VPP | Does not apply: VPP's own lists say it. See "Alternatives set aside" |
| Comparison of two VPP processes | `incarnation.Tracker` | Says inside one ze whether VPP is the same process | Does not apply across two ze: it holds an open pidfd. It is not needed, because a new VPP holds no rules |
| Bind with the final entries first | `BindPolicyInterface` in `vpp_policy.go` | Makes the SPD, fills it, binds it. Sends no bind for an interface that holds this SPD already | Extends: it starts from a taken-over SPD when there is one, and then its "already bound" path serves |
| Move to another interface | `bindPolicyInterfaceLocked` | Binds the new interface before it unbinds the old one | Extends: serves a WAN interface that changed while no ze ran |
| Add before delete of an entry | `deleteSupersededSPDEntries` | Puts the new form in before the old one goes | Extends for the final entries alone: a new final entry goes in before the old one goes. No other install removes an old entry. Only the settlement does, because VPP does not say what role an old entry had |
| Comparison of an entry with what VPP lists | `vppSPDEntryMatchesDump`, `vppRestoreSPDFamily` | Compare in the form of the dump, and put back the lost family | Extends: the takeover reads old entries with them |
| Retry every 10 seconds | `retryRefusedFinalEntries`, `retryPolicyInterface` | Tries a refused bind, final entry or operator entry again | Extends: a takeover that could not be finished is tried again there |
| Recovery inside one ze | `reconcileDesiredStateLocked` | Replays the memory of this ze | Does not apply: a new ze has no memory. It stays for later reconnects, and it replays a hold as any other entry |
| Removal at the end | `vppBackend.Close`, `removeInstalled` | Removes everything that this ze installed | Extends: it also removes what it took over, and what else has Ze's numbers when the takeover did not finish |
| Registration of features with the VPP component | `RegisterPresenceCheck`, `StartupFeature` | Others register by name and the component calls them | Extends the pattern: IPsec registers what removes its rules when the configuration no longer uses them |
| Start of VPP traffic control over leftovers | `cleanupStartupOrphans`, `internal/plugins/traffic/vpp/backend_linux.go` | Finds leftovers by the name that Ze gave them | Extends the idea: an SPD and an SA have no name, so the number does that job |
| Question whether a VPP feature is on | `feature_is_enabled`, generated in `internal/component/l2tp/pppoe/dataplane/vpp/binapi/feature` | PPPoE and traffic control ask VPP with it | Extends: each place that calls the SPD bound asks whether VPP judges packets on the WAN interface |
| Links that wait for a filter | `vpp.LinkHold` | Holds links down for the VPP firewall | Does not apply: here the rules are in VPP already |
| Refusal of two overlapping entries that share an order | `verifySPDOrder`, `peerConfiguredPolicies` in `internal/component/ike/engine/spd_order.go` | Refuses an operator entry that overlaps a configured selector of a peer at its `policy-priority` | Unchanged, and it covers the holds: a hold lies inside a configured selector of its peer, at the same rank |
| Tunnel ends of an SA | `dumpSADLinksLocked` in `vpp_readback.go` | Reads the two addresses of each SA, for the view of the tunnel entries | Extends: the far end tells which peer an old tunnel entry belongs to |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | covering door | "Always-on code MUST NOT import a gated package." | agrees | The contract is declared in the ungated dataplane package. The doctor check for leftovers registers itself from the dataplane package, and the VPP component names nobody |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | SPD dispositions | `internal/component/ike/engine` | "not acting as an IPsec implementation then (owner decision 2026-10-20)." | agrees | Each exit that runs its cleanup still takes the rules out, on both backends. A killed ze runs none, and the next one takes over what it left |
| `docs/guide/ipsec.md` | When the entry is not there | `internal/component/ike/engine` | "Before the first configuration is applied, and after the engine stops" | agrees | True as it is. The page gets a row of its own for a ze that was killed beside VPP |
| `docs/guide/ipsec.md` | The catch-all entry | `internal/component/ike/engine` | "engine stops, every tunnel is torn down first, then your `policy` entries are" | agrees | The order at a stop is unchanged |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike/dataplane` | "VPP v26.06 ends no IPsec SA by time. An SA goes when its last reference goes: the one of its creator, and one for each SPD entry or tunnel protection that names it. An outbound SA at its last sequence number drops its packets and stays." | agrees | So an old SA stays until the next ze removes its entry and deletes it |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike/dataplane` | "VPP v26.06 gives an IPsec SPD and an IPsec SA no name, tag or owner. Each has the number that its creator chose, and no message that adds or dumps one carries a text." | agrees | So the number is the only mark that Ze can leave on its rules |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike/dataplane` | "VPP v26.06 takes any 32-bit number as the id of an IPsec SPD. It refuses one that is in use with -116 (`ENTRY_ALREADY_EXISTS`), and the delete of an unknown one with -6 (`NO_SUCH_ENTRY`). 0 is an ordinary id. The API also takes 4294967295, but the CLI refuses that number." | agrees | Ze's SPD can have a fixed number, below 2147483648 so that the CLI prints it as it is |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike/dataplane` | "VPP v26.06 takes any 32-bit number as the id of an IPsec SA, apart from the SPD ids. It refuses one that is in use with -116, and the delete of an unknown one with -6. 0 is an ordinary id. In `ipsec_spd_dump`, the SA id 4294967295 asks for every entry. The `ikev2` plugin of VPP gives its own SAs the ids from 2147483648." | agrees | Ze's SAs can have a range of their own, below the numbers of that plugin |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike/dataplane` | "In VPP v26.06 an IPsec SPD id is free again when its delete answers 0. An SA id is free again only when the last reference to the SA is gone. The delete of an SA drops one reference, answers 0, and does not check whose reference it was. So a second delete takes the reference of an SPD entry that still uses the SA." | agrees | The one SPD number can be used again at once. An old SA is deleted only when no entry names it, and a new SA never takes the number of one that is still there |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike/dataplane` | "In VPP v26.06 the delete of an IPsec SPD first takes it off each interface. It frees the lists of entries and not the entries, so an SA that a PROTECT entry named keeps the reference of that entry and stays." | agrees | Ze removes each entry before the SPD. When a person deleted Ze's SPD by hand, the SAs are still found by their numbers |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike/dataplane` | "VPP v26.06 keeps the IPsec SPD of an interface number when the interface is deleted, and turns the IPsec features of that number off. A new interface can get the same number. `ipsec_spd_interface_dump` then lists it as bound, VPP judges none of its packets, and it refuses to bind an SPD there with -12 until the old binding is taken away. VPP refuses an unbind for a number that no interface has with -2. `feature_is_enabled` answers whether the features are on." | agrees | Ze asks VPP whether the features are on before it relies on a binding, at a start (AC-15) and while it runs (AC-16) |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike/dataplane` | "In VPP v26.06, `ipsec_add_del_policy` puts a new SPD entry ahead of the entries of its type with the same priority, so of two outbound entries of one priority the one added last is tried first. Inbound, with Ze patches `0106` and `0109`, DISCARD wins at equal priority." | agrees | A hold has the rank of its peer, and the new tunnel entry goes in later. So outbound the tunnel entry is tried first, and the tunnel works before the hold is gone. No accepted configuration gives an operator entry that rank (A-4) |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike/dataplane` | "In VPP v26.06 the IPv4 outbound lookup (`ipsec_output_policy_match_n`) reads the SPD entries in groups of four, in priority order. In each group it tries only the first entry whose addresses match. When the protocol or the ports of that entry do not match, it goes to the next group, and the other entries of the group are not tried. The IPv6 outbound lookup tries every entry." | agrees | VPP can pass over a hold, as it can pass over a tunnel entry today. The takeover does not cause it and cannot repair it (R-9, Known Limitations) |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike/dataplane` | "In VPP v26.06, `ipsec_spd_interface_dump` (`vl_api_ipsec_spd_interface_dump_t_handler`) emits each bound interface's 0-based `im->spds` pool index (`spd_index`), not the user-assigned `spd_id` (`ipsec_spd_dump` resolves `spd_id` through `im->spd_index_by_spd_id`)." | agrees | So the takeover does not read an id from that dump. It needs Ze's SPD to be the only one in VPP |
| `docs/architecture/vpp-direct-start.md` | Facts | `internal/component/vpp` | "VPP v26.06 takes one IPsec SPD (the list of IPsec policies) for each interface. While one is bound, the API message `ipsec_interface_add_del_spd` refuses to add any SPD, also the same one, and answers -12 (`VNET_API_ERROR_SYSCALL_ERROR_2`)." | agrees | The cause of the defect. The takeover sends no bind for an interface that is bound already |
| `docs/architecture/vpp-direct-start.md` | When a ze finds its VPP running | `internal/component/vpp` | "It never outlives a `ze` that stopped." | agrees | So the takeover serves a ze that died, and nothing is needed for a stop |
| `docs/architecture/vpp-direct-start.md` | Design decisions | derived | "VPP stops when Ze stops, with systemd too." | agrees | No rule is meant to outlive a stop |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | `internal/component/ike/dataplane` | "[RFC4301-5-1] [MUST] If no policy is found in the SPD that matches a packet (for either inbound or outbound traffic), the packet MUST be discarded (§5)" | agrees | The rules stay bound after a kill and through the takeover, so VPP goes on judging each packet on the WAN. A hold has the rank of the tunnel it stands for and goes in before any operator entry. A dead binding is found and made again. The gaps that this row records for other paths stay as they are |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | `internal/component/ike/engine` | "The IPsec engine (the `ike` plugin) runs inside the daemon only" | agrees | The takeover and the holds live in the daemon |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A management access change that would lock out the committing se" | agrees | No commit check changes. The operator's `bypass` entries stay in force through a takeover, so a session that they let in goes on |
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
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "With no daemon running, a command that parses a config starts ea" | agrees | A command without a daemon takes nothing over |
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
| `docs/architecture/core-design.md` | Design decisions | derived | "Every data-plane selector names the plane it programs, `kernel` " | agrees | The takeover belongs to `vpp` alone. `kernel` is unchanged |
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
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze never starts with a policy route (`policy route`) left out be" | agrees | Not touched. The hold follows the same thought: traffic that goes where it should not is worse than traffic that stops |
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
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "As soon as a loss is declared, Ze makes sure the process is term" | agrees | Recovery unchanged. A new process holds no rules to take over |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "has exactly two forms. (1) Inside the single timer Ze reconnects" | agrees | Recovery unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Blackholing during the restart is accepted." | agrees | Recovery unchanged. A hold drops traffic for a moment in the same way |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "systemd configuration: Ze cannot be sure that an OS update will " | agrees | No unit setting is read or required |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Two limits. The alive test and the loss declaration use the same" | agrees | Recovery unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "We should take the presence of data as a sign that the software " | agrees | The takeover repairs the rules in a VPP that stays |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "A recovery deadline and a crash-loop limit (N restarts inside a " | agrees | Recovery unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "After a withdrawal Ze keeps retrying recovery with a growing bac" | agrees | Recovery unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "The VPP loss itself triggers no withdrawal" | agrees | Recovery unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze's own VPP started outside `ze-vpp@<release>.service` (proven " | agrees | It is adopted as today, so its rules are taken over too |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze's own VPP build is always shipped with Ze" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze starts only its own VPP, the one installed with Ze." | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Every Ze patch is ported to VPP version 26" | agrees | No patch is planned. When the run of R-9 is red, one is added, for v26.06 |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "asked whether every image carries VPP, test images included, (a) yes" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "nFPM stays the tool that assembles the package" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "VPP is post-release. The first release ships the Linux kernel da" | agrees | Superseded on 2026-12-30, as the page says. This is release work |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze starts VPP only in a way that it controls" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Who starts VPP and which VPP runs are two questions." | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "On a Linux server the `ze` program carries Ze's VPP and the hash" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Without Ze's own VPP, Ze refuses to run the VPP backend." | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "A DEB, an RPM and every other package carry the same single `ze`" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze does not work with a VPP that is not its own" | agrees | This is why a fixed number says whose a rule is: no other program of Ze's VPP makes one, and only a person with `vppctl` can |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "The time between two tries to start VPP doubles" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "After a withdrawal for repeated crashes, the VPP-backed interfac" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze detects how to start VPP, and no configuration setting choose" | agrees | The takeover does not ask how VPP was started |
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
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | derived | "Dataplane drift checks use one subsystem name per dataplane owne" | agrees | The `ipsec` check compares the SAs of each tunnel that is up, and no SPD entry (`driftAnswerFrom` in `internal/component/ike/engine/drift_check.go`), so a hold is no drift |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | derived | "Drift is checked periodically, and by hand once at any time." | agrees | Not touched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The first bind of a ze whose VPP was there before it.
- The adoption of a VPP that holds rules of Ze, when the configuration no longer uses IPsec on VPP.

### The numbers

| What | Number | Why this one |
|------|--------|--------------|
| Ze's SPD | 1000000000 | VPP's CLI prints it as it is, because it is below 2147483648. Nobody types it by chance |
| Ze's SAs | 1000000000 to 1999999999 | Below the numbers of VPP's `ikev2` plugin. SPDs and SAs have separate numbers in VPP, so the two may overlap |

| Rule | Reason |
|------|--------|
| Every SPD and every SA that Ze makes in VPP has such a number, also in a new VPP | The next ze then needs nothing but VPP's lists |
| The numbers are declared once, in the dataplane package, and stay the same in later releases | The next ze can be another release that carries the same VPP |
| Ze takes the next SA number above the highest one of its range that VPP holds, or the first of the range. It counts up from there, as today | A new SA never meets an old one, also not one that VPP refused to delete |
| At the end of the range Ze refuses the SA, as today at the end of all numbers | It is far away: 1000 tunnels with a new pair of SAs each hour need 57 years, and a ze that starts again begins low again |

### What the next ze finds

Ze reads `ipsec_spds_dump` first. "Ze's SPD" is the one with Ze's number.

| VPP holds | What Ze does |
|-----------|--------------|
| No SPD | An ordinary start: make the SPD, fill it, bind it. SAs of Ze's range without an SPD go in step 6 |
| Ze's SPD, and no other | The takeover, whether it is bound to the WAN interface, to another one or to none |
| Ze's SPD and a second one | A conflict, and VPP is left as it is. `ipsec_spd_interface_dump` names an SPD by another number, so Ze cannot tell which of the two judges the WAN. No peer starts. Once a person removed the second one, the 10 second retry takes over |
| Not Ze's SPD, but one on the WAN interface | A conflict, as today. That SPD is left alone |
| Not Ze's SPD, but one on another interface | An ordinary start, as today |

Only a person with `vppctl`, or a command in `vpp startup-cli-file`, can make a second SPD, because Ze runs only its own VPP. While ze runs, a second one on another interface disturbs nothing, as today.

**A person who uses a number of Ze.** Ze takes it as its own. At the next start, an entry in Ze's SPD that the configuration does not ask for goes, and so does an SA of Ze's range. When the SPD or the SA is made while ze runs, VPP refuses the second of the two: an SA of Ze then fails, its tunnel reports it as today, and the next negotiation takes the next number. The guide names the numbers.

### Transformation Path

**Takeover.**

1. Ze reads its SPD, the entries, the bound interfaces, and the SAs of its range. It puts the address family of each old entry back, remembers what is old, and uses the SPD as its own. It does this before it looks for the WAN interface, and it changes nothing in VPP. From here on, `Close` also removes what is old.
2. It adds the IKE entries of the WAN interface and the final entries, on the path that `bindPolicyInterfaceLocked` has for an SPD that is there. An entry that VPP holds already with the same content is kept and counts as Ze's own. When the SPD is bound to the WAN interface, and VPP says that its IPsec features are on there, Ze sends no bind and no unbind.
3. When the WAN interface changed, it binds the new one, and then unbinds the old one, as at a commit.
4. **The holds go in,** before any new operator entry. From here on, the traffic of the old tunnels is dropped where the hold ranks before the old tunnel entry, or beside it.
5. The engine installs the operator's entries, as at any start. The old ones still work, so a session that they let in goes on. An operator entry never removes an old entry, because VPP does not say which role an old entry had.
6. **The old rules are settled.** Ze removes each old entry that is not its own by now, in this order: those that let packets pass, the tunnel entries, those that drop. A tunnel entry that goes earlier would open the way for an old `bypass` behind it. Then Ze removes every old SA. It asks VPP whether they are gone.
7. The peers start. Each tunnel negotiates new keys.

**The takeover waits** when Ze cannot bind or cannot put a hold in. Every old rule then stays in force, no new operator entry goes in, and no peer starts. The 10 second retry goes on from step 2. From step 5 on, nothing holds the peers back.

| When a step cannot be done | What Ze does |
|----------------------------|--------------|
| VPP does not answer a question of step 1 | The takeover waits, from step 1 |
| The WAN interface of the configuration is not in VPP yet, or has no address that Ze can read | The takeover waits |
| VPP refuses a final entry | The takeover goes on, as a start does today. The old final entry of that direction and family stays until the new one is in (AC-9) |
| VPP refuses a hold | The takeover waits. The old tunnel entry alone is not enough, because a new operator entry can rank before it |
| VPP refuses an operator entry | As at any start: it is reported, and the 10 second retry tries it again |
| VPP refuses to remove an old entry or an old SA | The peers start. What is left is reported as `doctor-ipsec-spd-undo-incomplete`, and the 10 second retry tries it again. Holding the tunnels back would repair nothing. An old tunnel entry sends into the old tunnel or drops, and never lets a packet out in the clear. An old `bypass` can, so the finding names it with the command that removes it |
| Ze cannot read an old entry: it mixes the address families, or has an action that Ze does not know | That entry stays as it is, and so does an SA that it names. It is reported under the same code. The takeover goes on with the others |
| Nothing decides the address family of an old entry (`vppSPDFamilyEither`, a range in `0.0.0.0/8` or its IPv6 twin) | The same. No host has such an IPv4 address, and no peer overlaps it in practice |
| The SPD is listed on the WAN interface, but its IPsec features are off | That interface was deleted and made again with the same number, and VPP judges none of its packets. Ze takes the dead binding away and binds again, after step 2. It opens nothing, because nothing was judged |
| The old WAN interface is gone from VPP | VPP refuses the unbind with -2. There is no interface to release, so Ze goes on |
| An entry of another SPD names an old SA | The SA stays, and is reported as `doctor-ipsec-spd-undo-incomplete`. A delete would take the reference of that entry |
| VPP comes back while ze runs, Ze cannot prove that it is the same process, and it holds Ze's SPD | The replay (`reconcileDesiredStateLocked`) starts with step 1, puts back what this ze holds, its tunnel entries and holds included, and then settles what is old |

**A hold** is an entry that drops. It stands for one configured peer, in one direction. Its role is `tunnel-hold`.

| What | Value | Reason |
|------|-------|--------|
| Rank | The `policy-priority` that its peer has in the configuration of the running ze | The new tunnel entry will have that rank. So the traffic of the tunnel meets the same operator entries before and after the tunnel is back. The rank of the old entry says nothing about the new configuration |
| Addresses, protocol and ports | What the old entry and a configured selector of the peer have in common, one hold for each such pair | The old entry says what the tunnel carried, also when the far end had narrowed it or a `virtual-ip-pool` had given the address. The configuration says what it will carry. A peer without selectors accepts all, so the old entry decides alone |

Example: the peer has `0.0.0.0/0`, and its far end had narrowed the tunnel to `10.1.0.0/16`. The hold drops `10.1.0.0/16`, and the other traffic goes on as before.

**Which peer an old entry belongs to.** VPP keeps no name. A peer is a candidate when one of its selectors overlaps the entry. Ze takes the first rule that finds a candidate, and every candidate that this rule finds:

| Order | Rule |
|-------|------|
| 1 | For a tunnel entry: the far end of its SA is the `remote-address` of the candidate |
| 1 | For an entry that drops: its rank is the `policy-priority` of the candidate. A takeover that was killed leaves such a hold |
| 2 | Every candidate. This is the case for a peer named by DNS, behind a NAT or with a new address |

With several candidates, each one gets a hold at its own rank, and each hold waits for its own peer. That can drop more than needed, and lets nothing out. Holds with the same content are one entry in VPP, which goes with the last of them. An entry without a candidate gets no hold: no configured tunnel will carry that traffic, and it follows the operator's entries and `unmatched`, as after a commit that removes a peer.

An old entry that drops and that the configuration does not ask for can also be a deleted operator entry. Ze cannot tell, so it counts as a hold, for the traffic of the candidate alone. An old final entry has a rank that nothing else has (`PriorityUnmatched`), and never counts as a hold.

| Question | Answer |
|----------|--------|
| Why is the final `discard` entry not enough? | With `unmatched bypass` the packet would leave in the clear. With `discard` it would too, when an operator entry such as the ICMP `bypass` of the guide matches it after the tunnel entry |
| When does a hold end? | When the tunnel of its own peer is in force: every entry of its Child SA is in, in both directions. Ze installs them as one unit, so an inbound entry alone ends nothing. It does not matter which networks or which address the peer comes back with. What the new tunnel does not carry then follows the configuration, as for every tunnel. No other peer ends a hold |
| Does the hold stop its own tunnel in the moment when both are in? | No. Outbound the tunnel entry was added last and is tried first. Inbound VPP finds an ESP packet by its SPI, and a decrypted packet passes |
| Does it stop another tunnel? | Only as the configuration says. When two peers overlap, the one with the lower `policy-priority` gets the traffic they share. While that one is away, its hold drops the shared part, and the other tunnel carries the rest |
| What does a commit do? | When it deletes the peer, or leaves it nothing of what the old entry covered, the hold ends. When it changes the peer in another way, Ze makes the hold again from the new configuration: the new one goes in before the operator entries of that commit, and the old one goes after the commit is accepted. A refused commit takes the new one out again. So a commit that repairs the peer lets nothing out |
| Can an operator entry have the rank of a hold and overlap it? | Not in an accepted configuration. A hold lies inside a configured selector of its peer, at the same rank, and the commit check refuses an operator entry there (A-4). So a hold needs no check of its own |
| Why not keep the old tunnel entry and its SA? | See "Alternatives set aside" |

**What a hold costs, and the way out.** Until its tunnel is back, the traffic of that peer is dropped. In the clear, a hold stops nothing that the tunnel entry did not stop: VPP drops a clear packet that arrives for a tunnel (patch 0106). But a person who reached the router through that tunnel is out, and with a hold on `0.0.0.0/0` and `unmatched bypass` the router can be reached only past an operator entry with a lower `order`. The finding says so, and gives the command for the console of the router: delete the peer and commit. The guide shows the other way, a `bypass` for the management network with an `order` below the `policy-priority`.

**Rules that nobody asks for.** The operator can delete `vpn ipsec`, or choose `backend kernel`, while no ze runs. Then no IPsec backend for VPP is loaded, nobody takes the old rules over, and they judge packets until VPP ends.

Ze leaves them alone and reports them. Thomas decided this on 1 January 2027. The design before it removed the rules when Ze was certain that nobody asks for IPsec. An independent review found starts in which Ze is wrong about that, while the operator still wants the tunnels: after a downgrade recovery, after a pushed configuration that was set aside, and after a reload that was refused once every plugin had committed. Option A was "Ze leaves them alone. `ze doctor` reports them and gives the command that removes them, which restarts VPP". His words: "1 A".

The dataplane package registers one doctor check, `ipsec-old-rules`, with the code `doctor-ipsec-old-rules-kept`. It asks VPP when the doctor asks: VPP holds Ze's SPD, and no IPsec backend of this ze uses it. So it also covers a VPP that came late, and a switch or a deletion whose removal VPP refused. It waits at most 2 seconds, and says nothing when VPP does not answer. The finding has two readers. One wants the tunnels: he corrects `vpn ipsec` and commits, or runs `ze signal reload` for a file, and Ze takes the rules over. He must not restart Ze or VPP, because that ends the rules. The other wants no IPsec on VPP, and gets the command that restarts VPP.

### A dead binding while ze runs

The WAN interface is deleted and made again, and VPP gives it the same number. The event of the new interface wakes the address worker, as today. `PolicyInterfaceBound` and `bindPolicyInterfaceLocked` then ask VPP whether the IPsec features are on, and so does the replay after a lost connection.

| Answer of VPP | What Ze does |
|---------------|--------------|
| The features are on | Nothing: the binding works |
| The features are off | Ze takes the dead binding away and binds the same SPD again. The final entries, the operator entries, the tunnel entries and the holds are still in it |
| No answer, or a refused bind | It is recorded as a refused bind, and the 10 second retry asks again. Ze unbinds nothing that it cannot judge |

Between the new interface and the new binding VPP judges no packet there. `spec-ipsec-links-wait-for-the-spd` owns that moment, with the link that waits for its rules.

### The rules for each end

The kernel backend is unchanged in every row.

| Event | Rules and SAs in VPP |
|-------|----------------------|
| ze is killed or crashes, or a self-update replaces it | All stay, as today. The next ze takes over |
| ze announces a planned restart with systemd, and its cleanup ends in time | All go, as today. The next start is an ordinary one |
| The same, and the cleanup does not end in time | What is left stays. The next ze takes over |
| ze stops | ze takes them out, and then VPP ends |
| The IPsec plugin restarts inside a running ze | All go, as today |
| A commit deletes `vpn ipsec`, or switches to another backend | All go, as today |
| A commit deletes `vpn ipsec`, or switches to another backend, before the old rules were settled | All go, the old ones too |
| VPP ends or restarts | Everything ends with it |

### The SAs and their keys

After a kill, both SAs of each tunnel stay in VPP, with keys and counters. VPP goes on encrypting and decrypting with them until the next ze puts its holds in and settles the old rules, or VPP ends. Nothing in VPP ends them earlier. The next ze removes them in step 6, before it starts a peer.

**What the peer sees.**

| Time | The peer |
|------|----------|
| After a kill | The tunnel works on for the moment, and IKE is silent |
| The new ze settles the old rules | Packets stop in both directions |
| Ze starts the negotiation | Its first IKE_AUTH says INITIAL_CONTACT. RFC 7296 Section 2.4 lets the peer act on it and does not oblige it: "the recipient MAY use this information to delete any other IKE SAs it has to the same authenticated identity without waiting for a timeout". A peer that does not, and one that authenticates Ze with an EAP identity (where Ze MUST NOT say it), keeps the old session until its dead peer detection ends it. Ze's side of the new tunnel does not wait for that |
| The peer must start the negotiation | It does so when its dead peer detection ends the old session. Until then the tunnel is down |

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ dataplane package | Three calls: "these are the configured peers, put the holds in", before the operator entries of each apply; "settle the old rules", after them; "the tunnel of this peer is in force", once a Child SA is installed. The kernel backend has nothing to do for them | No |
| Dataplane package ↔ VPP component | The registration of what removes IPsec's rules, and the question at an adoption | No |
| Ze ↔ VPP | The IPsec messages that Ze uses today, `ipsec_spd_interface_dump` and `feature_is_enabled` | No |

### Changed-Wire Census

Two values change: the numbers of Ze's SPD and SAs in the VPP messages, and one new role in an existing answer. No packet and no message format changes, and no YANG node: one description names the roles.

**Search evidence:** searched `ike-bypass` and `ospf-catch-all` (two roles of today) in `internal`, `pkg`, `cmd`, `test` and `website/data`, and `PolicyRoleChildSA` and `PolicyRoleCatchAll` in `internal`. For the numbers: `SpdID: <digit>`, `SadID: <digit>`, `spd <digit>` and `vpp-spd-<digit>` in `internal`, `test` and `docs`, and `freeSPDID` and `firstFreeSadID` in `internal` and `docs`. All on 2027-01-01. Positive controls: `policyRoleNames`, the producer of the role names, and `vpp_policy_test.go`, which pins SPD 1, are found.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| SPD id and SA id in the VPP API | writer | `internal/component/ike/dataplane`, `ensureSPDCreated`, `allocSadID` | The only producers in Ze. OSPFv3 installs nothing in VPP (`ErrNotSupported`) | The new numbers, for each SPD and SA |
| SPD id and SA id in the VPP API | reader | `internal/component/ike/dataplane`, the next ze | New | Finds its rules by them |
| SPD id and SA id in the VPP API | reader | `internal/component/ike/dataplane/vpp_policy_test.go` and the other unit tests that expect SPD 1 or SA 1 from Ze | Found by the search | They expect Ze's numbers, from the one declaration. What they prove stays |
| SPD id and SA id in the VPP API | reader | `internal/le/test/deployment/vppevidenceipsec_tunnel.go`, which reads `vppctl show ipsec spd` and `show ipsec sa` | Its samples hold `spd 1`. Whether a check depends on the number was not read | Phase 1 reads it. A check that does gets Ze's number |
| SPD id and SA id in the VPP API | reader | `vppForeignSPDLabel` in `internal/component/ike/dataplane/vpp_readback.go`, for `show vpn ipsec dataplane policy` | Shows an SPD that is not bound as `vpp-spd-<number>` | Preserved: Ze's bound SPD shows the name of its interface |
| `role` of `show vpn ipsec dataplane policy` | writer | `internal/component/ike/dataplane/policy_role.go`, `policyRoleNames` | The one list of role names | Adds `tunnel-hold`. The other values stay |
| `role` of `show vpn ipsec dataplane policy` | reader | `internal/component/ike/yang/ze-ipsec-cmd.yang`, the description of the command | Names the roles for the operator | The new role is added to the text |
| `role` of `show vpn ipsec dataplane policy` | reader | `internal/le/test/deployment/vppevidenceipsec_policy.go` and `vppevidenceipsec_tunnel.go` | Judge the rows of an established tunnel | Preserved: the hold of a tunnel is gone once that tunnel is up. The new lab check reads the new role |
| `role` of `show vpn ipsec dataplane policy` | reader | `internal/le/site/terminaldemo/validate_topic_ipsec.go` | Judges the kernel backend | Preserved: the kernel backend makes no hold |
| `role` of `show vpn ipsec dataplane policy` | reader | `test/ipsec/dataplane-policy-spd-role.ci` | Expects roles of the kernel backend | Preserved |
| `role` of `show vpn ipsec dataplane policy` | reader | Operators and API clients outside the repository | The command registry serves it on every interface | One more value, while a hold exists. Ze is not released |

### Integration Points
- `BindPolicyInterface`, `reconcileDesiredStateLocked`, `allocSadID`, `ensureSPDCreated` - use Ze's numbers, and start from what VPP holds.
- `vppBackend.Close` - stays the full removal, of what was taken over too.
- `applyConfigLocked` and `retryPolicyInterface` - put the holds in between the bind and the operator entries, and settle the old rules after them. The callback of `OnAllPluginsReady` in `runEngine` starts no peer while the takeover waits; the retry that ends the wait starts them.
- `installChildDataplane` - says that the tunnel of its peer is in force, once every entry is in.
- `PolicyInterfaceBound`, `bindPolicyInterfaceLocked` and `reconcileDesiredStateLocked` - ask VPP whether it judges packets on the interface before they call the SPD bound.
- `useConnectedVPP` in `internal/component/vpp/lifecycle.go` - after `settleOldVPP` adopted a VPP, and before its ready event, each registered owner is asked. The VPP plugin then reads `vpn` too, as it reads `firewall` for the startup features, and a commit in `vpn` restarts no VPP.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The engine calls the dataplane contract. Only the VPP backend speaks with VPP |
| No unintended coupling (components stay isolated) | Yes | The VPP component knows the name of a registered owner, and no word and no number of IPsec |
| No duplicated functionality (extends existing, does not recreate) | Yes | The bind, the move and the add before delete exist, and VPP's own lists are the only store |
| Zero-copy preserved where applicable (refs, not copies) | N-A | No packet path |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | IPsec registers by name what removes its rules, as presence checks do |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | The role is added to `policyRoleNames`, the one list, and to the description that names the roles. The codes are registered by the engine's package |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The defect is as read | The code named in Current Behavior, and the known problem in `docs/guide/vpp.md` | The design answers another problem | Phase 1: the lab check `ipsec-after-ze-killed` is red before any change | unvalidated |
| A-2 | An adopted VPP keeps the interface number of the WAN interface | The interfaces are in the same VPP process, and the next ze finds them by name | The SPD would hold another interface than the configured one | `ipsec-after-ze-killed` | unvalidated |
| A-3 | A tunnel works while the hold of its own peer, at the same rank, is still in | Outbound VPP tries the entry first that was added last (Facts). Inbound the ESP packet finds its tunnel entry by SPI before any `DISCARD`, and the decrypted packet passes on a mark (patches 0106 and 0109). Read, not run | Ze would have to end the hold first, and a clear packet could leave in between | `TestHoldEndsWithItsTunnelOrPeer` for the order, and the lab check on real VPP | unvalidated |
| A-4 | No accepted configuration holds an operator entry that overlaps a hold at its rank | `peerConfiguredPolicies` gives each configured selector at the `policy-priority`, outbound from local to remote and inbound from remote to local, and `spdOrderRefusals` refuses an overlap there. These are the two directions of a hold. A peer with `vti bind` is left out of that check, and VPP refuses its tunnel (`vppUnsupportedSA`). A start is not refused: see Known Limitations | Traffic of a tunnel that is away would leave through an operator `bypass` | `TestCommitCheckCoversEveryHold` | unvalidated |
| A-5 | `vppRestoreSPDFamily` puts the right address family back for each entry that Ze installs | Its comment and `vppInferSPDFamily`. The final entry `::/0` reads back with an IPv4 start and an IPv6 stop, and that decides | A delete of an old entry would miss it, and the old rule would stay | `TestTakeoverAfterAChangedConfiguration`, with an IPv6 final entry of another disposition | unvalidated |
| A-6 | A deleted `vpn` block reaches the engine as an empty one before the plugin ends | Comment at `OnConfigVerify` in `register.go` | The end of the plugin would leave the rules of a deleted configuration | `TestDeletedIPsecLeavesNothing` | unvalidated |
| A-7 | An SA with no entry that names it is gone after its delete, and its key with it | The fact on `ipsec_sad_entry_del`, and `deleteSADAndVerify` reads it back | Keys of a dead ze stay in VPP | `TestTakeoverRemovesTheOldSAs`, and the lab check reads the SAs | unvalidated |
| A-8 | VPP v26.06 treats the numbers and a deleted interface as the five new Facts rows say | Read in the source of VPP, not run | Ze could take a number that VPP refuses, or trust a dead binding | `realVPPIPsecNumbers`, on real VPP in phase 1 | unvalidated |
| A-9 | After a self-update the next ze meets VPP as after a kill | `defaultRestart` in `selfupdate.go` calls `exec`, and no step before it in `restart` ends the engine | The next ze would find other leftovers than the ones of a kill | `TestTakeoverUsesZesOwnSPD`, which starts from what VPP holds and not from the way ze ended | unvalidated |
| A-10 | A WAN interface that is made again while ze runs wakes the address worker | The worker follows `interface/created` and the address events, and VPP's interfaces report on that bus (`startAddressWorker`) | The dead binding would stay until another event | `TestRemadeWANInterfaceIsBoundAgain` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The takeover opens a window in the clear | A clear packet in the capture of the lab | No unbind is sent where VPP judges packets, and no old entry goes before its stand-in is in (AC-2, AC-3) |
| R-2 | Ze takes over an SPD that is not its own | The SPD of an operator loses its entries | Ze touches its own number only, and a second SPD in VPP stops the takeover (AC-5). A person who takes Ze's number loses that SPD at the next start, and the guide says so (AC-10) |
| R-3 | ze is killed in the middle of a takeover | Old entries beside new ones | The numbers are the same, so the next ze does the same again (AC-8) |
| R-10 | The listed binding of the WAN interface is a dead one, and Ze believes that VPP judges its packets | The dump lists it, and clear packets pass | Ze asks VPP whether the features are on (AC-15, AC-16) |
| R-4 | A hold stays for a peer that never comes back. On `0.0.0.0/0` it can keep the operator out of the router | Traffic that `unmatched bypass` would pass is dropped | The finding `doctor-ipsec-tunnel-hold` names the peer, the networks and the command for the console (AC-11) |
| R-6 | VPP refuses a hold, or the delete of an old entry | An error from VPP in step 4 or 6 | Without a hold the takeover waits, with every old rule in force. An old entry that stays holds no peer back, and is reported and tried again |
| R-7 | Ze's SPD holds an entry that an operator made with `vppctl` | An entry that no configuration names | It is removed in step 6: the SPD is Ze's. The guide says so |
| R-9 | VPP passes over a hold for IPv4, because an entry before it in the same group of four has the same addresses and another protocol or port. With `unmatched bypass` the packet then leaves in the clear | A clear packet in the capture of `ipsec-after-ze-killed` with an operator entry for one protocol ahead of the tunnel | Read, not run. **This spec owns that run,** in phase 2. When it is green, the risk is closed. When it is red, AC-3 is not met, so this spec stays open and gets one more phase: a Ze patch to VPP's IPv4 outbound lookup, which then tries each entry of a group, as the IPv6 lookup does. That patch also repairs the tunnel entries, which VPP can pass over in the same way today |
| R-11 | Ze gives a hold to the wrong peer, or to more peers than one | A hold stays although the tunnel that carried its traffic is back | The rule takes every candidate when it cannot tell, so nothing leaves in the clear. The finding names the peer of each hold |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Protected traffic leaves in the clear, or the WAN of a router is blocked after a crash of ze |
| How is it reverted? | By a revert of its commits, and one restart of VPP, because the earlier code does not know the numbers. No configuration changes form |
| Who else touches this path? | `spec-ipsec-vpp-final-entry-before-bind`, `spec-ipsec-waits-for-vpp` and `spec-ipsec-links-wait-for-the-spd` in the same component. When IPsec waits for VPP, its late apply runs the same takeover |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze start` beside the VPP of a ze that was killed | → | Ze's numbers, takeover, settlement, peers | The check `ipsec-after-ze-killed` of `./le test deployment vpp scenario ipsec-wireguard-vpp-memory`, and `test/vpp/vpp-ipsec-takeover.ci` |
| `ze start` without `vpn ipsec` beside such a VPP | → | The doctor check `ipsec-old-rules` | `test/vpp/vpp-ipsec-takeover-unwanted.ci` |

## Acceptance Criteria

None of them depends on C-1. The number AC-14 is not used.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | ze is killed with a tunnel up on VPP, and ze starts again, with systemd and without | The tunnel comes up and carries packets both ways, with the same VPP process and without a command of the operator. VPP holds one SPD, bound to the WAN interface | A VPP that Ze must replace, such as one of another release, ends with its rules. Then the start is an ordinary one |
| AC-2 | A host behind ze sends to the protected network from before the kill until the new tunnel is up | The packets cross the WAN encrypted before the kill, until the next ze puts its holds in or settles the old rules, and again once the new tunnel is up. Those in between are dropped, and the capture of the WAN shows none in the clear. The SPD stays bound the whole time | IKE packets, and what an operator entry with `bypass` lets out for other addresses: both are clear by design |
| AC-3 | The same with `unmatched bypass`, and with `unmatched discard` beside an ICMP `bypass` entry of a later rank | The same as AC-2: a ping to the protected network is dropped until the tunnel is back, and is answered through the tunnel then | Traffic that no tunnel covered passes, as `unmatched bypass` says |
| AC-4 | The new ze has settled the old rules | When the first IKE packet of the new ze leaves, VPP's list of SAs is free of those of the earlier ze. The operator's entries and the final entries are those of the configuration | An entry or SA that VPP refuses to delete, and an entry that Ze cannot read with the SA that it names. Each is named in `ze show doctor`, the peers start all the same, and the 10 second retry tries the refused ones again |
| AC-5 | VPP holds an SPD with another number on the WAN interface, or a second SPD beside Ze's | `doctor-ipsec-spd-interface-conflict` names each SPD that is not Ze's, `vppctl show ipsec spd bindings`, which lists the interface of each, and `vppctl ipsec spd del` with the number of the SPD to remove. ze and its other services run. Every SPD keeps its entries and its interface. Once the other SPD is gone, the 10 second retry brings the tunnels up, without a restart of VPP | The other SPD stays in force until a person removes it, because Ze did not make it. Beside it, Ze's old rules stay in force too |
| AC-6 | While no ze ran, the operator changed the WAN interface, `unmatched`, or the `policy` entries | After the start VPP holds the rules of the new configuration. The new interface is bound before the old one is released. The entry of a tunnel whose peer the operator removed goes without a hold | A deleted operator `discard` that overlaps a configured peer can go on as a hold for the traffic of that peer, until its tunnel is up, because VPP does not say whether it was a hold. Every other old rule goes: it would contradict the configuration |
| AC-7 | While no ze ran, the operator deleted `vpn ipsec` or wrote `backend kernel` | Ze changes none of the old rules. `ze show doctor` reports `doctor-ipsec-old-rules-kept` with what the rules do, the way to take them over, and the command that restarts VPP with its condition beside it. The finding is absent while a backend of this ze uses the SPD and when VPP holds none, and a silent VPP holds the doctor up for 2 seconds at most. With `backend kernel` the tunnels come up in the kernel | The old rules and SAs, until Ze takes them over or VPP ends: Ze cannot be certain that nobody wants the tunnels (Thomas, 1 January 2027: "1 A") |
| AC-8 | ze is killed at any step of a takeover | The next ze ends in the state of AC-4, and the tunnel comes up | None: a second SPD or an old SA would be the defect again |
| AC-9 | VPP refuses a final entry during a takeover | The old final entry of that direction and family stays in force until the new one is in. `doctor-ipsec-spd-catch-all-missing` reports it, and the 10 second retry goes on | The old final entry, because without it unmatched packets pass |
| AC-10 | A person made an entry in Ze's SPD, or an SA with a number of Ze's range, with `vppctl`, and ze starts beside that VPP | Both go in the settlement, as what an earlier ze left. The tunnels come up | An entry that drops and overlaps a configured peer, as in AC-6. An entry that Ze cannot read stays, is reported as `doctor-ipsec-spd-undo-incomplete`, and stops no takeover |
| AC-11 | A hold is in force | `show vpn ipsec dataplane policy` lists it with the role `tunnel-hold`. `ze show doctor` names `doctor-ipsec-tunnel-hold` with its peer and its networks, and with the command that ends it from the console. Both end when the tunnel of that peer is up, also when the peer comes back with another address or other networks, or when a commit deletes the peer. A commit that changes the peer is accepted, and the traffic that the old tunnel carried and the changed peer still covers does not leave in the clear before its tunnel is up | The hold of another peer that is still away stays |
| AC-12 | VPP restarts, or ze starts with a new VPP | An ordinary start: the messages to VPP that change something are those of before this work, in the same order, with Ze's numbers in them | The reads before them, which find nothing |
| AC-13 | A commit deletes `vpn ipsec`, or switches to `backend kernel`, while ze runs, also while the old rules are not settled yet. Or the engine ends and its cleanup runs, as at a planned restart | VPP holds no SPD and no SA with a number of Ze. With `backend kernel` the tunnels come up in the kernel. The next start is an ordinary one | An entry or SA that VPP refuses to remove stays, and the next ze takes it over by its number |
| AC-15 | While no ze ran, or at the start of the next ze, the WAN interface was deleted and made again, and VPP gave it the same number | VPP judges the packets of the new interface before the first peer starts: its IPsec features are on, and its SPD is Ze's | None: a dead binding protects nothing |
| AC-16 | The same happens while ze runs, with a tunnel up | After the event of the new interface, VPP judges its packets: the IPsec features are on, and the SPD with all its entries is Ze's. The tunnel carries packets again, without a commit and without a restart | Packets between the new interface and the new binding are not judged (`spec-ipsec-links-wait-for-the-spd`) |
| AC-17 | Two peers overlap: A has `0.0.0.0/0`, and B has `10.5.0.0/16` with a lower `policy-priority`. Both had a tunnel when ze was killed. B comes back first | B's tunnel carries its packets, and B's hold is gone. A's hold stays in both directions: a packet to another network is dropped, and none leaves in the clear, until A's tunnel is up. The same in the other order, where A's tunnel does not end B's hold | None: each hold waits for its own peer |
| AC-18 | The peer had `policy-priority 2000`, and an operator `bypass` of order 1000 overlaps it. While no ze ran, the operator set `policy-priority 500` | The hold has rank 500, and it is in before the new ze installs any operator entry. From then until the tunnel is up, no packet that the old tunnel entry covered leaves in the clear | Before the hold is in, the old `bypass` passes these packets, as the configuration of that time said |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Nothing. ze crashes and systemd starts it again | Adoption, Ze's numbers, takeover, holds, new tunnels | `ipsec-after-ze-killed` |
| 2 | Deletes `vpn ipsec` from the file while ze is down, and starts ze | Adoption, the rules stay, the doctor reports them with both ways out | `test/vpp/vpp-ipsec-takeover-unwanted.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestTakeoverUsesZesOwnSPD` (`dataplane`) | AC-1, AC-2: one SPD, no bind, no unbind, the order of the messages. Also an SPD that is bound to nothing, and SAs without an SPD. Red today: the bind of a second SPD | |
| `TestTakeoverRefusesBesideAnotherSPD` (`dataplane`) | AC-5: another number on the WAN interface, and a second SPD beside Ze's. VPP gets no message that changes anything, and the retry after the other SPD is gone takes over | |
| `TestZesNumbersInVPP` (`dataplane`) | AC-10, AC-12: the numbers at a start with a new VPP, the next SA number beside old ones and beside an SA outside the range, the end of the range, and what a person made with a number of Ze | |
| `TestTakeoverOfAReusedInterfaceNumber` (`dataplane`) | AC-15: a binding that is listed while the features are off | |
| `TestDeadBindingIsMadeAgain` (`dataplane`) | AC-16: `PolicyInterfaceBound` answers no for a binding whose features are off, and the next bind takes it away and makes it again, with every entry kept. No answer of VPP is a refusal, and unbinds nothing. Red today: the number is the same, so nothing is sent | |
| `TestRemadeWANInterfaceIsBoundAgain` (`engine`) | AC-16, A-10: the event of the new interface reaches the bind, and a refused one is tried again after 10 seconds | |
| `TestTakeoverRemovesTheOldSAs` (`dataplane`) | AC-4: every SA of Ze's range, also one that no entry names. One that an entry of another SPD names gets no delete. A refused delete is reported, and the settlement ends all the same | |
| `TestHoldReplacesATunnelEntry` (`dataplane`) | AC-3: the hold is in before the entry goes. A refused hold stops the takeover with every old rule in force. An entry that overlaps no configured peer goes without a hold | |
| `TestHoldCoversWhatTunnelAndPeerShare` (`dataplane`) | The addresses, the protocol and the ports of a hold: an old entry equal to, narrower than and wider than a configured selector, a peer without selectors, and two selectors | |
| `TestHoldFindsItsPeer` (`dataplane`) | The rules for the candidates: the far end of the SA, the rank of an old hold, and every candidate when neither tells, as for a DNS name. An old final entry never becomes a hold. Two holds with the same content are one entry, which goes with the last | |
| `TestLoweredPolicyPriorityUnderABypass` (`dataplane`) | AC-18: old tunnel entry at 2000, operator `bypass` of order 1000, peer now at 500. The hold is at 500 and is sent before the `bypass`. A stand-in that judges as VPP does drops the packet after each message. Red with the rank of the old entry | |
| `TestOverlappingPeersEachKeepTheirHold` (`engine`) | AC-17: the peers `0.0.0.0/0` and `10.5.0.0/16`, in both orders of return. The tunnel of one ends no hold of the other, in either direction | |
| `TestHoldEndsWithItsTunnelOrPeer` (`engine`) | AC-11, A-3: the last entry of the Child SA is in before the hold goes. A Child SA that VPP refuses half way ends no hold. A peer that comes back with another address. A commit that deletes the peer, one that changes its secret, its rank and its selectors, and one that is refused | |
| `TestCommitCheckCoversEveryHold` (`engine`) | A-4: for each form of a peer, an operator entry that overlaps its hold at the same rank is refused by the check of today | |
| `TestTakeoverAfterAChangedConfiguration` (`dataplane`) | AC-6, and the order of the settlement: an old `bypass` behind an old tunnel entry goes first. An operator entry with the selector of an old tunnel entry does not remove it | |
| `TestUnreadableEntryStopsNoTakeover` (`dataplane`) | AC-10: an entry that mixes the address families, one with an unknown action, and one of either family stay and are reported. The others are taken over | |
| `TestKilledTakeoverIsRepeated` (`dataplane`) | AC-8: stops after each message in turn, and starts again | |
| `TestRefusedFinalKeepsTheOldOne` (`dataplane`) | AC-9 | |
| `TestOldRulesAreSettledBeforeThePeers` (`engine`) | AC-4: no peer before the settlement, also when the WAN interface appears later and the 10 second retry does the takeover. The peers start when VPP refuses to remove an old entry or SA | |
| `TestDoctorReportsRulesThatNobodyUses` (`dataplane`) | AC-7: a deleted block, a switch that VPP did not follow, and a VPP that came late. Nothing in VPP changes, and the fix has both ways out | |
| `TestDoctorReportsNoRulesInUse` (`dataplane`) | AC-7: no SPD, an SPD of another number, and a backend that is loaded while the doctor asks | |
| `TestSilentVPPDoesNotHoldTheDoctorUp` (`dataplane`) | AC-7: no finding, and 2 seconds at most | |
| `TestDeletedIPsecLeavesNothing` (`engine`) | A-6, AC-13: a deleted block and a switch, each after the settlement and before it. The end of the backend is `TestCloseRemovesTheOldRules` (`dataplane`) | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| SA id of Ze | 1000000000 to 1999999999 | 1999999999 | 999999999: not Ze's, left alone | 2000000000: not Ze's, left alone. When 1999999999 is in use, Ze refuses a new SA |
| SPD id of Ze | 1000000000 | 1000000000 | 999999999: not Ze's | 1000000001: not Ze's |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `vpp-ipsec-takeover` | `test/vpp/vpp-ipsec-takeover.ci` | The stand-in for VPP outlives a killed ze and refuses a second SPD, as VPP does. The next ze reports no conflict, and the stand-in holds one SPD | |
| `vpp-ipsec-takeover-unwanted` | `test/vpp/vpp-ipsec-takeover-unwanted.ci` | The next ze has no `vpn ipsec`. The stand-in keeps its SPD and its binding, and `show doctor` reports them | |

The stand-in does not behave as VPP does yet. It learns five things first: to refuse an SPD or SA number in use with -116, to refuse a second SPD on an interface with -12, to keep entries apart by their whole content, to answer `ipsec_spd_interface_dump`, and to answer `feature_is_enabled` for the IPsec features.

### Interop Tests (Scope: protocol)

No message on the wire changes, so no run against another implementation is owed. The proof is on real VPP v26.06. The peer there is a second ze on the Linux kernel.

| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `ipsec-wireguard-vpp-memory`, at its place `zeComesBack` | `internal/le/test/deployment/` | ze with the kernel backend | Check `ipsec-after-ze-killed`: a long ping runs, ze starts beside its VPP, and the capture of the WAN holds no clear packet. VPP has the same PID and one SPD, no old SA, and both tunnels carry packets. Once more with `unmatched bypass` and an operator entry for one protocol ahead of the tunnel, which is the run of R-9. Once more with the change of AC-18 while no ze runs. Red today: the conflict, and no tunnel | |
| The same | `internal/le/test/deployment/` | ze with the kernel backend | Check `ipsec-hold-shows-cleartext`, the negative control: when the lab deletes the holds with `vppctl`, the same capture shows clear packets with `unmatched bypass` | |
| `ipsec` of `./le test deployment vpp`, step `realVPPIPsecNumbers` | `internal/component/ike/dataplane/` | None | The five new Facts rows on real VPP: Ze's numbers are accepted, a number in use is refused, the SPD number is free at once after its delete, an SA that an entry names stays after its delete, and a deleted interface leaves a dead binding, which `feature_is_enabled` shows and which can be taken away and made again (A-8, AC-15, AC-16) | |
| `./le test qemu vpp-unit`, the guest with systemd | `internal/le/test/qemu/` | A peer in a network namespace of the guest | Check `ipsec-after-ze-killed-systemd`: AC-1 with systemd. ze is killed, systemd starts it again, VPP keeps its PID, and the tunnel is back | |

## Subsystems changed
- `internal/component/ike/dataplane` - Ze's numbers, the takeover, the holds and their role, the question about a dead binding, and the doctor check for rules that nobody asks for
- `internal/component/ike/engine` - the holds before the operator entries, the settlement before the peers, the end of a hold, the doctor codes
- `internal/component/ike/yang` - the description that names the roles
- `internal/component/vpp` - the question to each registered owner at an adoption

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No setting: the operator has nothing to choose. One description in `internal/component/ike/yang/ze-ipsec-cmd.yang` names the new role |
| YANG validation constraints | N-A | No leaf |
| YANG custom validators | N-A | No leaf |
| CLI commands/flags | No | Existing views show the holds |
| CLI grammar (keyword before value) | N-A | No new word is typed |
| Editor autocomplete | N-A | No leaf |
| Functional test for new RPC/API | Yes | The two `test/vpp/vpp-ipsec-*.ci` files above |
| Pipe completeness | No | The views keep their path |
| Env var registration | No | None |
| Doctor check for runtime dependencies | Yes | `internal/component/ike/engine`: a runtime check for the holds, in `engineDoctorChecks` |
| Doctor code per problem class | Yes | New: `doctor-ipsec-tunnel-hold` (traffic of a tunnel is dropped until it is back). Changed fix: `doctor-ipsec-spd-interface-conflict`. Changed text: `doctor-ipsec-spd-undo-incomplete` also covers an old entry or SA that VPP does not remove or Ze cannot read. Its description names the restart of ze as the fix, and here the fix is the restart of VPP |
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
| 9 | RFC behavior implemented, changed, or newly proven? | No | `standards/rfc/short/rfc4301.md` stays as it is. No row of it names a killed ze, and the gaps of `RFC4301-5-1`, `RFC4301-5.2-1` and `RFC4301-5.2-9` stay |
| 10 | Test infrastructure changed? | No | New checks in two existing runs, and a stand-in that is closer to VPP |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | See "Public Pages" |
| 12 | Internal architecture changed? | Yes | `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` ("SPD dispositions": the takeover, beside "VPP recovery"), `docs/architecture/ike/ipsec-7-ikev2-engine.md` (the settlement between the first apply and the peers) |
| 13 | Route metadata keys added/changed? | No | - |
| 14 | Prometheus counters added/changed? | No | - |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | - |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | The three architecture pages above, and `docs/architecture/ike/ipsec-dataplane-inspection.md` for the role. Run `./le spec citation anchors` at each phase for the others |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | The roles that `docs/guide/ipsec.md` names |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/ikev2-engine.md` | That tunnels on VPP come back after a crash of ze | 3 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/vpp.md`, `docs/guide/ipsec.md` | The "Known problem" of the VPP guide ends. The IPsec guide does not say what happens after a ze that was killed, what a hold drops, and the two ways out: the console command, and a `bypass` for the management network or the DNS server | 3 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none: grep -rln "engine stops" website/use-cases website/faq` | No page says what stays after a stop | - |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `none: grep -il "ipsec" docs/comparison.md website/compare/nos.md` | Neither page names IPsec | - |
| Wiki (`grep -il "ipsec" ../wiki/*.md`) | `../wiki/ipsec.md`, `../wiki/vpp.md` | They follow the two guides | wiki sync |

## Design presentation

### What changes

When ze dies and VPP does not, the next ze takes its own IPsec rules over. The rules never leave the WAN interface. Traffic for a tunnel is dropped for the moment that the tunnel needs to come back, and it never leaves in the clear.

How the pieces fit:

```text
ze (killed)                 VPP (runs on)                  the next ze
  rules, SAs -------------> SPD 1000000000, on the WAN
  with Ze's numbers         SAs 1000000000 and up
                                 |
                                 +-- VPP's own lists ----> finds Ze's numbers, no unbind
                                 |<-- new rules, holds --- configuration
                                 |<-- old rules, SAs go -- settlement
                                 |<-- new tunnels -------- peers start, holds end
```

| Part of Ze | Role |
|------------|------|
| VPP backend of IPsec | Gives the rules Ze's numbers, takes the old ones over, puts holds in. Its doctor check reports rules that no IPsec of this ze uses |
| IPsec engine | Says when the first apply is done, and when a tunnel is up |

### Before and after

The texts of "after" are the intended ones.

1. The log after a crash.

| Before | After |
|--------|-------|
| `ERROR ike: vpp: cannot bind IPsec SPD to interface "wan": the interface already holds another VPP SPD code=doctor-ipsec-spd-interface-conflict`. No tunnel until VPP restarts | `INFO ike: took over the IPsec rules that an earlier ze left in VPP interface=wan`, then `INFO ike: removed what the earlier ze left entries=9 sas=2 holds=2`, then `ike peers started`, as at any start |

2. `ze show doctor` after a crash.

| Before | After |
|--------|-------|
| `doctor-ipsec-spd-interface-conflict`, for as long as VPP runs | For the seconds until the tunnel is up: `doctor-ipsec-tunnel-hold`, "Traffic between 10.1.0.0/24 and 10.2.0.0/24 is dropped, because the tunnel of peer `branch` is not back yet. An earlier ze had it, and Ze lets nothing of it out in the clear. Look at the peer with `ze show vpn ipsec`. To end the hold, use `delete vpn ipsec site-to-site peer branch` and `commit`: the traffic then follows your `policy` entries and `unmatched`. If the hold keeps you out of this router, do it on its console." Then nothing |

`ze doctor` runs in a process of its own and cannot see the engine. It reports neither.

3. `ze show vpn ipsec` after a crash.

| Before | After |
|--------|-------|
| Peers without a working Child SA | Each peer with its Child SA, as before the crash, with new SPIs |

4. `ze show vpn ipsec dataplane policy` while a tunnel is away.

| Before | After |
|--------|-------|
| The tunnel has no entry | Two entries for the tunnel, `in` and `out`, action `discard`, role `tunnel-hold` |

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Unbind the old SPD and bind a new one | Between the two, VPP judges no packet, and protected traffic leaves in the clear |
| Fill a second SPD and change the binding at once | VPP has no message for that. It refuses a second SPD while one is bound, and the unbind opens the window |
| Restart VPP when old rules are found | All traffic of the router stops, for a VPP that works. The decisions on VPP recovery forbid it. The links of the new VPP also come up before IPsec binds its rules, until `spec-ipsec-links-wait-for-the-spd` is done |
| A file beside VPP that names the SPD, the ranges of SA ids and the VPP process | It needs a format, an order of writes before each change in VPP, and a rule for a file that cannot be written. VPP's own lists say the same once the numbers are fixed, and they cannot disagree with VPP. What the file did better: it also recognised an SPD that a person made with Ze's number |
| The lowest free number, as today | The next ze cannot tell Ze's SPD from another one |
| Know the SPD of the WAN interface from `ipsec_spd_interface_dump` while two SPDs are there | That dump answers the place of the SPD in VPP's memory and not its id. `show ipsec spd bindings` gives the id, but as text for a person. Only a person makes a second SPD, so Ze says what it found and leaves the choice to that person |
| Take every SPD in Ze's own VPP as Ze's | An operator can make one with `vppctl`, and Ze would delete it |
| Keep each old tunnel entry and its SA until the new one is in | The reviewer's proposal for `unmatched bypass`. The SA has no lifetime any more, which RFC 4301 Section 4.4.2.1 asks for, and nobody can rekey or delete it. With a peer that never comes back it stays for ever. A hold lets as little out, and holds no key. The price: a tunnel whose peer must start the negotiation is down until that peer notices, where the old SA could have carried packets on |
| A hold at the rank of the old tunnel entry, or one below it | After a change of `policy-priority` an operator `bypass` can stand before it (AC-18). It also needs a rule for a tie, and a check of each commit against the holds |
| A hold for every configured selector of the peer, whole | A peer with `0.0.0.0/0` whose tunnel was narrowed to one network would lose all other traffic too, which no tunnel carried |
| A hold that ends when any tunnel entry overlaps it | The tunnel of one peer would open the traffic of another one that is still away (AC-17) |
| A hold that ends at each commit that changes its peer | A wrong secret is corrected by such a commit. The traffic would leave in the clear from the commit until the tunnel is up |
| Holds for `unmatched bypass` only | An operator `bypass` entry of a later rank matches protected traffic with `discard` too |
| Store the keys, so that the next ze goes on with the IKE session | Keys on a disk or in `/run`, and two ends whose message numbers no longer agree |

### Documents departed from

none

### Choices for Thomas

**Nothing in this spec waits for an answer.** One question is open, and it belongs to a later part with a spec of its own. Thomas was asked and has not answered (1 January 2027).

The question: on `ze request restart` with systemd, VPP runs on. Shall the IPsec rules run on in it too?

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | The IPsec rules in VPP during a planned restart with systemd | (a) They stay, without keys. Traffic for the tunnels is dropped until they are back, and none leaves in the clear. The WAN stays restricted as the `policy` entries and `unmatched` say. This narrows the decision of 20 October 2026, by which Ze holds no rule after its exit. (b) ze takes them out, as today. Until the next ze binds its rules, a packet for a protected network can leave in the clear | Open |

With (a), Ze puts the holds in and removes the SAs before the restart, and the next ze takes the rules over as after a kill. The engine must then learn from the stop drain that ze itself ends, as the VPP plugin does. The kernel backend does not change. With (b), nothing changes, and both windows of Known Limitations stay.

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)**. Fill `zeComesBack` with the check `ipsec-after-ze-killed`. Make the stand-in in `internal/test/vppstub` refuse what VPP refuses, and write `vpp-ipsec-takeover.ci`. See both red. Run `realVPPIPsecNumbers`. Then give the SPD and the SAs Ze's numbers, remove `freeSPDID`, and add the one call to the dataplane contract. Unit tests that expect SPD 1 or SA 1 take the numbers from their one declaration, and prove what they proved before.
   - Tests: `ipsec-after-ze-killed`, `vpp-ipsec-takeover`, `realVPPIPsecNumbers`, `TestZesNumbersInVPP`
   - Verify: the first two are red, because VPP refuses the second SPD, and after the numbers because VPP holds the SPD already. This settles A-1 and A-8
2. **Phase: The takeover**. Find the old rules by their numbers, take the SPD over, holds, settlement, the refusals, and the dead binding at a start and while ze runs.
   - Tests: the `dataplane` rows of the unit tests, apart from the three of the doctor check (AC-7), and `TestOldRulesAreSettledBeforeThePeers`, `TestHoldEndsWithItsTunnelOrPeer`, `TestOverlappingPeersEachKeepTheirHold`, `TestCommitCheckCoversEveryHold`, `TestRemadeWANInterfaceIsBoundAgain`
   - Verify: the two tests of phase 1 get green. The run of R-9 is part of `ipsec-after-ze-killed`. When it alone is red, the patch to VPP becomes a phase of its own, before phase 3
3. **Phase: Leftovers that nobody wants, and what the operator reads**. The doctor check for them, the doctor codes, the pages. The known problem leaves `docs/guide/vpp.md`.
   - Tests: `TestDoctorReportsRulesThatNobodyUses`, `TestDoctorReportsNoRulesInUse`, `TestSilentVPPDoesNotHoldTheDoctorUp`, `TestDeletedIPsecLeavesNothing`, `vpp-ipsec-takeover-unwanted`, `ipsec-hold-shows-cleartext`, `ipsec-after-ze-killed-systemd`
   - Verify: the spec is complete. An end of the engine that runs its cleanup takes the rules and the SAs out

### Notes of the design judge, to build in

The judge approved the design on 1 January 2027 and gave these six points, which do not block it. Each belongs to phase 2 unless it says otherwise.

| # | Point |
|---|-------|
| 1 | An old entry that drops, such as an old hold, gives a hold to every configured peer that it can belong to. Its rank chooses none. Otherwise two crashes with swapped priorities in between leave a peer without a hold |
| 2 | The same for the far end of an old SA: when several configured peers can have that address, each gets a hold for its part. When the owner was not certain, the tunnel of another candidate also ends the hold where it covers the hold completely |
| 3 | `deleteSupersededSPDEntries` removes an earlier entry with the same role and selector. Holds of two peers can be such a pair, so a hold is never removed by another hold of another peer. A test uses two ranks |
| 4 | A takeover that waits, because VPP refused a hold or gave no answer, has a doctor finding of its own (phase 3), because no peer starts then |
| 5 | A hold that VPP cannot express, for an ICMP type, covers the whole protocol |
| 6 | The dataplane contract gets the three calls of "Boundaries Crossed", and not one |

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Each row of "The rules for each end" has code and a test |
| Correctness | No operator entry goes in, and no old tunnel entry goes, before every hold is in. No tunnel of one peer ends the hold of another |
| Security | No key in the log or in a finding. No path reports a protection that is not in force, and none trusts a listed binding whose features are off |
| Ownership | No message changes an SPD or an SA that does not have a number of Ze, and no SA gets a delete while an entry names it |
| Locks | The settlement runs under `applyMu`. No call from the backend into the engine while it holds its own lock |
| Operator errors and doctor codes | Each finding gives a command that can be pasted, with the release of this host in the name of the unit |
| Stale comments | The comment of `vppBackend.Close`, which says that nothing can identify what a killed ze leaves, is corrected. So is the comment of `zeComesBack` in the lab |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Tunnels come back after a kill | `./le test deployment vpp scenario ipsec-wireguard-vpp-memory` |
| The rules of the takeover and of each end | `./le test unit pkg path ./internal/component/ike/dataplane path ./internal/component/ike/engine path ./internal/component/vpp` |
| The operator's view | The two `test/vpp/vpp-ipsec-*.ci` files |
| The code is registered | `ze show diagnostic doctor-ipsec-tunnel-hold` prints its description |
| The facts on VPP's numbers | `./le test deployment vpp scenario ipsec` |
| The same with systemd | `./le test qemu vpp-unit` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Fail open | No unbind of an interface whose packets VPP judges, and no time with a tunnel entry gone and no hold in |
| Forged numbers | Who can make an SPD or SA in VPP: whoever reaches its API or CLI socket, and that person can already change every rule. Ze's numbers give no new right |
| Input validation | An entry that VPP lists and Ze cannot read stays as it is, with a finding, and the takeover goes on (AC-10). Ze never guesses what such an entry says |
| Keys | After a settlement, VPP lists no SA of the earlier ze, apart from those that a finding names |

### Failure Routing
| Failure | Route To |
|---------|----------|
| The lab check is green before any change | Back to A-1: read why VPP did not refuse |
| A hold drops the packets of its own tunnel once that is up | Back to A-3 |
| Clear packets in the capture, with the one-protocol entry of R-9 alone | The phase for the patch to VPP (R-9) |
| Clear packets in any other capture during a takeover | STOP. Read the order of the messages before another change |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| None taken over | - | - |

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Fixed numbers for Ze's SPD and SAs in VPP | A file beside VPP, the database of Ze | VPP lets Ze choose them, and Ze runs only its own VPP. Nothing has to be written, read or kept in step |
| Ze's SPD must be the only one in VPP at a takeover | Read which SPD is bound | The dump answers another number than the id |
| Ze asks whether the IPsec features are on before it relies on a binding | Trust the list of bindings | VPP keeps the binding of a deleted interface |
| One mechanism, the hold, for both values of `unmatched` | Old entries kept for `bypass`, removed for `discard` | One rule to test, no key without an owner, and no clear packet through a later `bypass` entry |
| A hold belongs to one peer, has that peer's rank, and ends with that peer alone | The rank of the old entry, or an end with any tunnel that overlaps | The configuration then says what wins, and the commit check of today covers the holds |
| The holds go in before any operator entry | After them, to win a tie | There is no tie to win, and no moment in which a new `bypass` stands alone before an old tunnel entry |
| What cannot be removed holds no peer back | No peer until VPP is clean | A tunnel that stays down repairs nothing |
| The old rules are settled before the peers start | Settle when the new tunnels are up | The order is the same at each start, and no old key meets a new session |

## Known Limitations
- **Rules that no IPsec of this ze uses stay until a person acts** (Thomas, 1 January 2027: "1 A"). The doctor reports them. They can drop traffic that nobody meant to drop, and the old keys stay in VPP.
- **Between a kill and the next ze, VPP encrypts with the old SAs and without a lifetime.** VPP ends no SA by time (Facts of `ipsec-8-ikev2-child-xfrm.md`). If nobody starts ze again, the keys stay until VPP ends.
- **A planned restart with systemd has a clear window.** ze takes the rules out, and VPP forwards until the next ze binds its own. It is the later part of C-1. Read, not run.
- **At a stop, ze takes the rules out before VPP ends.** VPP can forward without them for that moment. Plugins stop in the reverse order of their dependencies (`StopByTier` in `internal/component/plugin/process/manager.go`), and `ike` names `vpp` as an optional one. Read, not run, and how long it lasts was not measured.
- **The first boot has a clear window of its own:** the links come up before IPsec binds its rules. `plan/release/fixes/spec-ipsec-links-wait-for-the-spd.md` owns it. This spec does not close it.
- **VPP's IPv4 outbound lookup can pass over an SPD entry** (fourth Facts row of 2027-01-01). It concerns every entry of Ze, with and without a takeover. It was read on 1 January 2027 and not run. This spec owns the run, and the patch when the run is red (R-9).
- **A hold can keep the router from resolving the name of its peer.** When the peer has a DNS name in `remote-address`, and its tunnel covers every address on both sides, the hold also drops the DNS queries of the router on the WAN. The tunnel then cannot come back by itself. The way out is an operator `bypass` for the DNS server with an `order` below the `policy-priority`, as `unmatched discard` needs one today. The guide says so, and the finding names the peer. Read, not run.
- **A configuration that a commit would refuse can still be started,** when a person edited the file while no ze ran. When an operator `bypass` in it overlaps a peer at the same rank, VPP tries the `bypass` before the hold, and the traffic of both leaves in the clear until the tunnel is up. Ze logs the pair as an error at that start, as today (`warnSPDOrderAtStart`), and `ze config validate` refuses the file.
- **With several candidates, a hold can outlast the return of the tunnel.** An example is a peer with a DNS name that overlaps another peer with a lower `policy-priority`, which had no tunnel when ze died. That other peer gets a hold too, and it ranks first. The finding names it, and the traffic stays dropped until that peer is up or a commit deletes it.
- **Rules of a ze from before this work have other numbers.** The first ze with this work reports the conflict, and VPP restarts once. Ze is not released, so no router in service meets it.
- **A second SPD that `vpp startup-cli-file` makes stops each takeover.** A router with such a file needs a person after each crash of ze. Without a crash nothing changes for it.
- **A WAN interface that is made again while ze runs is open until Ze binds it again.** AC-16 makes the binding work again. `spec-ipsec-links-wait-for-the-spd` owns the moment before it.
- **`ze doctor` in a process of its own does not see a hold.** `ze show doctor` does.

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4301 Section 5 | `unmatched discard`: a packet that no policy matches is discarded after a kill and during a takeover | `unmatched bypass` passes what no tunnel covered | `ipsec-after-ze-killed` | `ipsec-after-ze-killed` with `unmatched bypass` |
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
- [ ] AC-1..AC-13 and AC-15..AC-18 all demonstrated, and the run of R-9 green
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
