# Spec: OSPF, IS-IS, BFD and VRRP one-off defects from the journal

| Field | Value |
|-------|-------|
| Status | design |
| Scope | protocol |
| Priority | P3 |
| Subsystem | ospf |
| Release reason | OSPF, IS-IS, BFD and VRRP ship Experimental in the first release under the owner's scope rule, so this is post-release work. |
| Depends | - |
| Phase | - |
| Handoff | verify |
| Updated | 2026-12-22 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

The 2026-10-23 journal sweep left about 265 open rows that fit none of the
thirteen root-cause specs. This spec owns the 10 in OSPF (mostly OSPFv3 RFC 8362
extended LSAs), IS-IS, BFD and VRRP. Each row is a claim until a red test
reproduces it at HEAD.

Existing specs checked first: `spec-vrrp-owner-arp-rfc-defects` already owns the
`ownerfilter.go` and vpp `verifyMatch` rows (`guard-added-to-one-half-of-a-pair`,
2026-09-27), so they are not repeated here.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` and the OSPF, IS-IS, BFD and VRRP doors in `ai/doors/README.md`
- [ ] `docs/guide/ospf.md`

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/full/rfc8362.txt` Sections 3.4, 3.6, 3.7, 4.2, 4.3, 4.5
- [ ] `standards/rfc/full/rfc8665.txt` Section 5, `standards/rfc/full/rfc8666.txt` Section 6
- [ ] `standards/rfc/full/rfc5880.txt` Section 6.8.6
- [ ] `standards/rfc/full/rfc9568.txt` Section 1.7
- [ ] ISO/IEC 10589 Section 10.4 (not in `standards/rfc/full/`; quote from the standard at design)

## Current Behavior (MANDATORY)

Spot-checked on 2026-10-23: `internal/plugins/vrrp/groups.go` still sets
`spec.IsOwner = ownsAny(spec.VIPs, real)`, so the 2026-10-14 row is present.

- [ ] `internal/plugins/ospf/default.go` - `applyDefaultInformation`
- [ ] `internal/plugins/ospf/sr_install.go` - `srAttachedAdvertisers`
- [ ] `internal/plugins/ospf/bgpls_export.go` - `bgplsArea.extendedV3`
- [ ] `internal/plugins/ospf/state.go` - `initializeState`, and `internal/plugins/ospf/boot_count.go` - `bootCounter` (read 2026-12-19, AC-10)
- [ ] `internal/plugins/ospf/` - `v6PrefixSIDsFromTLV`, `engine.v6ReceivedPrefixSIDs`
- [ ] `internal/plugins/isis/circuit/ish.go` - `receiveISH`
- [ ] `internal/component/bfd/api/events.go` - `StateChange.State`
- [ ] `internal/component/bfd/engine/snapshot.go` - session profile
- [ ] `internal/component/bfd/bfd.go` - `EnsureSession`, `bindV6`
- [ ] `internal/plugins/vrrp/groups.go` - `IsOwner`, `ownedVIPs`
- [ ] `internal/plugins/vrrp/fsm/fsm.go` - `backupAdvert` accepts a non-zero advert when `!i.cfg.Preempt` with no `isOwner` test; `backupConfigUpdated` only re-arms the down-timer; the Initialize case alone honours `isOwner` (read 2026-11-15, AC-18)
- [ ] `internal/plugins/vrrp/transport/announce.go` `runBurst`, `internal/plugins/vrrp/transport/backend_linux.go` `SendAnnounce` and `sendNALocked` - three sends 100 ms apart, each result only reported; an IPv6 send with no link-local returns `ErrNoLinkLocal` and the burst does not retry (read 2026-11-15, AC-19)

## Existing Mechanisms (MANDATORY)

Each row of this spec is a defect in a producer that already exists, so every
fix extends the producer it names; none adds a parallel path. Rows from the
routing-protocols and system-plugins doors (`ai/doors/routing-protocols.md`,
`ai/doors/system-plugins.md`).

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| BFD client service | `internal/component/bfd/api/service.go` `Service` (`EnsureSession`, `ReleaseSession`), `docs/architecture/bfd.md` | The one in-process service BGP, OSPF and static routes subscribe to; `api.GetService` answers nil in a forked plugin | Extends: AC-1, AC-2 and AC-9 change what the service reports and refuses, never add a second client path |
| OSPFv3 extended-LSA readers | `internal/plugins/ospf/bgpls_export.go` `bgplsArea.extendedV3`, `internal/plugins/ospf/sr_reception_v6.go` `v6PrefixSIDsFromTLV` | Walk RFC 8362 TLVs for BGP-LS export and SR reception | Extends: AC-7 and AC-8 make the existing walkers honour first-instance and LS-type applicability |
| Durable boot count | `internal/plugins/ospf/boot_count.go` `bootCounter`, `internal/plugins/ospf/state.go` `initializeState`, `docs/architecture/ospf/ospf-12-auth.md` | One worker per engine saves the count through the SDK state RPCs, at startup and at a sequence wrap. No start, reload or signer waits for the disk | Extends: AC-10. The save moved out of the start gates, because the plugin start has a 5 s limit of its own that a retry inside it cannot outlast. The proof through the daemon is owed |
| IS-IS ISH handling | `internal/plugins/isis/circuit/ish.go` `receiveISH` | Records the ISH on a P2P circuit; the IIH waits for the next hello tick | Extends: AC-6 sends the IIH from the same handler |
| VRRP group spec build | `internal/plugins/vrrp/groups.go` (`spec.IsOwner = ownsAny(...)`) | Decides owner status once for the whole group | Extends: AC-3 decides it per VIP in the same builder |
| Rows already owned elsewhere | `plan/post-release/features/spec-vrrp-owner-arp-rfc-defects.md` | Owns the `ownerfilter.go` and vpp `verifyMatch` rows | Does not apply: those rows stay with that spec (Task) |
| VRRP FSM owner test | `internal/plugins/vrrp/fsm/fsm.go` `isOwner`, used by the Initialize case | Sends the owner straight to Active at startup | Extends: AC-18 applies the same test in Backup, on an advert and on a config update |
| VRRP announcer | `internal/plugins/vrrp/transport/announce.go` `announcer`, `runBurst` | One worker sends each VIP's announcement three times per Active transition | Extends: AC-19 starts the IPv6 burst only once the virtual link-local is usable. The owner boot row of `spec-vrrp-owner-arp-rfc-defects` (`announced-before-it-is-installed`, 2026-10-30) gates the same announcement on the address install; the two fixes share the gate and are designed together |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
An OSPFv3 E-LSA in the LSDB; an IS-IS ISH on a P2P circuit; a BFD Control
packet; VRRP group config with VIPs.

### Transformation Path
1. LSA parse, TLV walk, SPF and SR install; BGP-LS export.
2. IS-IS adjacency formation on hello.
3. BFD session state machine and its subscribers (BGP, OSPF).
4. VRRP group spec build and owner decision.

### Boundaries Crossed
Wire to plugin engine; engine to FIB and BGP-LS; BFD to subscribing protocols.

### Integration Points
BFD `api.Service`, BGP-LS export, the durable store (boot count).

### Architectural Verification
- [ ] Every TLV reader receives the LS type it is applicable to

## Risks & Assumptions

### Assumptions
- `spec-ospf-ext-0-umbrella` owns absent RFC 8362 features; this spec only fixes reads Ze already does.

### Risks
- Splitting BFD AdminDown from path failure changes subscriber behaviour; BGP and OSPF consumers need review.

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| OSPFv3 Router-LSA with two Attached-Router TLVs | → | `extendedV3` | unit asserting the second is ignored |
| ISH received on a P2P circuit | → | `receiveISH` | unit asserting an IIH is sent at once |

## Acceptance Criteria

| AC | Rows | Observable |
|----|------|------------|
| AC-1 | BFD `StateDown` | Subscribers can tell a neighbour AdminDown from a path failure (RFC 5880 Section 6.8.6, quote owed at design); BGP does not tear down on neighbour AdminDown where RFC 5882 says so |
| AC-2 | `show bfd sessions` profile | The displayed profile is the one whose auth the session runs after a shared revive |
| AC-3 | VRRP `IsOwner` | Owner status is decided per VIP; a group with one real and one non-real VIP does not force priority 255 for both (RFC 9568 Section 1.7, quote owed at design) |
| AC-4 | OSPFv3 `default-information originate` | The OSPFv3 engine originates an E-AS-External LSA in OSPFv3 format; a unit asserts LS type and body |
| AC-5 | `srAttachedAdvertisers` OSPFv3 | Mapping Server SID PHP reads the LA-bit for OSPFv3. RFC 8666 Section 6: "The Prefix is inter-area type and the downstream neighbor is an ABR, which is advertising prefix reachability and is setting the LA-bit in the Prefix Options as described in [RFC8362]." |
| AC-6 | `receiveISH` | An IIH is sent upon receipt of an ISH, not at the next hello tick (ISO/IEC 10589 Section 10.4, quoted in the row) |
| AC-7 | `extendedV3` repeated TLVs | RFC 8362 Section 4.2: "Instances of the Attached-Router TLV subsequent to the first MUST be ignored." Sections 4.3 and 4.5 likewise for their TLVs |
| AC-8 | `v6PrefixSIDsFromTLV` | RFC 8362 Sections 3.4, 3.6, 3.7: "Inclusion in other Extended LSAs MUST be ignored." A Prefix-SID in a TLV carried by the wrong LS type is ignored |
| AC-9 | BFD IPv6 without `bind-v6` | `EnsureSession` refuses an IPv6 peer when no IPv6 socket is bound, with a message naming `bfd { bind-v6 }`; `ospfv3-bfd-frr` sees the refusal or a working session |
| AC-10 | OSPF boot count, `bootCounter` | A disk that takes longer than any start or reload window to save the boot count fails neither. Only an OSPFv2 engine with an interface that sends packets signed with a cryptographic key chain asks for the count. One worker per engine saves it, with no deadline, and no start, activation, reload or signer waits for it. Nothing is signed with a count that is not saved. `doctor-ospf-boot-count-pending` is raised when the read of the saved count takes more than 1 s, when one save takes more than 5 s, and when a save fails. It is cleared when the count is saved, and when a reload leaves no interface that waits for it. A read that shows an unavailable or unreadable store, or a corrupt or used-up count, still refuses the start and the reload. Unit: `TestPluginStartsAndReloadsWhileNoBootCountIsSaved`. Still owed: a `.ci` that starts the daemon while a test-build hold keeps the runtime-state lock for longer than the stage window |
| AC-11 | VRRP x4 (owner ARP filter requests, shared-sysctl restore retry, unbound selector in `ze doctor`, negative tags on `TestDataplaneRestoreOnLastGroup`) | The owner's parent sends no ARP request with the owned address as sender; a failed restore keeps the original values; a group whose selector names no device shows as not running in `ze doctor` and metrics; the six negative tags are withdrawn or backed |
| AC-12 | OSPF x2 (NSSA translator set, OSPFv3 AH kernel) | The RFC 3101 Section 3.2 translator set is read from translator-equivalent LSAs; the runtime kernel carries the AH transform and an OSPFv3 AH adjacency forms on it |
| AC-13 | RSVP-TE state lifetime | RFC 2205 Section 3.7: the PSB/RSB lifetime is at least (K + 0.5)*1.5*R; a test refreshing at 1.5R keeps the state |
| AC-14 | OSPF AuType 2 sequence | The cryptographic sequence never regresses across a restart after any number of packets; a test restarts after N > 2 sends |
| AC-15 | OSPFv3 extended LSAs x2 | RFC 8362 Sections 4.8 and 4.3: E-Intra-Area-Prefix references 0xA021 or 0xA022 and each E-Inter-Area-Prefix-LSA carries one Inter-Area-Prefix TLV (hex tests) |
| AC-16 | OSPF reload race | `TestOSPFReloadCreatedInstanceInitializesState` and its AF sibling pass under `-race -count=20` |
| AC-17 | `show bfd session address` first map hit (moved from `spec-typed-identity-keys`, 2026-11-14) | With two sessions to one peer address (different local address, interface, VRF or mode), `(*Loop).SessionDetail` and `(*pluginService).SessionDetail` answer every match, or refuse as ambiguous naming the fields that tell them apart; never the first map hit. A unit holds two sessions to one address |
| AC-18 | VRRP owner with `preempt false` in Backup (added 2026-11-15) | RFC 9568 Section 5.1, Preempt_Mode: "The exception is that the router that owns the IPvX address associated with the Virtual Router always preempts, independent of the setting of this flag." A Backup that a reload makes the owner, and an owner in Backup hearing a lower-priority Active, becomes Active whatever Preempt says; a non-owner with `preempt false` still stays Backup (the negative). Tested on the advert and on the config update |
| AC-19 | VRRP v3 IPv6 failover in the production order (added 2026-11-15) | `InstallVIPs` then `AnnounceMaster` with the virtual link-local not yet installed: the unsolicited Neighbor Advertisements still leave, from the virtual link-local, after it lands, and the `no-link-local` count does not stand for a lost burst. The test drives the order production runs, unlike `TestIntegrationNAOnWire`, which waits for the link-local first. The QS-6 scenario of `spec-vrrp-deferred-keepalived-interop-scenarios` is the wire proof against keepalived |
| AC-20 | BFD Meticulous sequence persistence in a forked bfd plugin (added 2026-11-15 by `spec-dropped-error-6-routing-protocols` closure) | `internal/component/bfd/auth/persist.go` `writeSeq` saves through `statestore.Put`, which answers `false, nil` and saves nothing in a forked process (`ai/doors/system.md`, "Persist runtime state"), and treats that answer as success, so a forked bfd never persists the TX sequence and never reports it. The persister saves through the SDK's `StatePut` when forked, or refuses with `doctor-bfd-auth-seq-unsaved`; a unit drives the forked path and sees either the saved value or the report, never a silent success |
| AC-21 | OSPF IPsec teardown with no dataplane (added 2026-11-15 by the same closure) | `internal/plugins/ospf/ipsec_install.go` `ipsecInstaller.removeLocked` skips every policy and SA delete when `i.dpSource()` fails or answers nil, then forgets the record and logs only Info, so Ze-installed XFRM state stays in the kernel with no WARN and no `doctor-ospfv3-ipsec-entry-left` event. The lookup failure is reported under that code naming each forgotten entry and its delete command; a unit with a failing `dpSource` sees one report per installed entry |
| AC-22 | Two OSPF `.ci` refusal expectations (added 2026-11-15 by the same closure) | `test/ospf/ospf-stub.ci` line 58 and `test/ospf/ospf-redist-bgp.ci` line 141 expect `range 0..16777215`, the validator wording before `b9c22dfb7d`/`833c08af3f`; the refusal now reads `accepts a value in 0..16777215`, so both fail on wording alone. Each expectation is re-validated against the producing validator's text, with the test judge's approval, and both suites pass |
| AC-23 | OSPF external LSAs after a graceful restart (added 2026-12-18) | RFC 3623 Section 2.3: "Any received self-originated LSAs that are no longer valid should be flushed." A Type 5 (OSPFv3 0x4005) that a neighbor returned during the restart, and that nothing redistributes any more, is flushed after the exit. No external, OSPFv3 Type 7 included, is flushed while its source can still announce it again. The design decides how the engine knows that a source has finished |
| AC-24 | Adj-SID labels with both families on one SRLB (added 2026-12-18) | With an OSPFv2 and an OSPFv3 neighbor Full, the two Adj-SIDs carry different labels of the SRLB and both label entries are installed. An engine that stops frees its own labels alone |
| AC-25 | OSPF forwarding entries after a graceful restart (added 2026-12-18) | RFC 3623 Section 2.3: "Any remnant entries in the system forwarding table that were installed before the restart, but that are no longer valid, should be removed." After a restart of the OSPF plugin alone, an IP route, one next hop of an ECMP route, and a Segment Routing label entry that the previous engine installed and no engine wants are gone once the restart ends. An entry another engine of the router still wants, or still keeps for its own restart, stays |
| AC-26 | IS-IS parallel links (added 2026-12-18) | With two circuits to one neighbor, the next hop of a route is the adjacency on the circuit whose metric the shortest path used, and two circuits of equal metric give two next hops, for IPv4 and for IPv6 |
| AC-27 | OSPFv3 reverse cost of parallel links (added 2026-12-18) | RFC 5286 Section 3.5: "a router MUST NOT use an alternate next-hop that is along a link whose cost or reverse cost is LSInfinity". With two OSPFv3 links to one neighbor, the one whose far end costs 0xffff carries no alternate, although the other link back is finite |
| AC-28 | OSPF neighbor with two interfaces on one LAN (added 2026-12-18) | RFC 2328 Section 16.1.1: "For each link in the router-LSA that points back to the parent network, the link's Link Data field provides the IP address of a next hop router." Both addresses are next hops of the routes through that neighbor, for OSPFv2 and OSPFv3 |
| AC-29 | OSPF graceful restart help over a change Ze does not receive (added 2026-12-18) | RFC 3623 Section 3.2 counts "the flushing of LSAs from the database" and any new LSA "router Y installs". The help ends when Ze originates a changed LSA of its own after losing another neighbor, and when another router's LSA ages out of Ze's database. The LSAs the helper entry itself causes do not end it |
| AC-30 | TI-LFA over a costed-out link (added 2026-12-18) | RFC 5286 Section 3.5, as quoted in AC-27: when the only link to the P-node costs 0xffff, or its far end does, the route has no TI-LFA backup |
| AC-31 | OSPF Router ID change that loses an update of the flush (added 2026-12-21) | RFC 2328 Appendix C.1: "the router should flush its self-originated LSAs from the routing domain (see Section 14.1), or they will persist for up to MaxAge minutes." When a Full neighbor does not acknowledge an LSA of the flush, `reconcile` (`internal/plugins/ospf/instance.go`) sends it again under the old Router ID before it restarts the interfaces. The wait ends when every Full neighbor has acknowledged the flush, or when its budget ends. The budget allows one retransmission and fits the apply budget OSPF declares. A WARN then names each neighbor that did not acknowledge, and the LSAs it can keep until MaxAge. Unit: `TestRouterIDChangeResendsALostFlush`, for OSPFv2 and OSPFv3 |
| AC-32 | IS-IS attached bit (added 2026-12-21) | RFC 1195 Section 3.10.1, for a level 1 only router: "if a given destination is not reachable within an area, level 1 routing will always route to a level 2 router". A level 1 only Ze installs a default route for IPv4 and for IPv6 toward the nearest router of its area whose level 1 LSP carries the ATT bit, and withdraws it when no such router is left. An L1L2 Ze sets the bit in its level 1 LSP while its level 2 reaches another area. Interop: a level 1 only Ze behind an L1L2 FRR reaches a prefix of another area, and the reverse |
| AC-33 | IS-IS frame that arrived with a VLAN tag (added 2026-12-22) | A circuit on an untagged interface forms no adjacency from a Hello that arrived with a VLAN tag, also when the parent and its VLAN device share a MAC address. The circuit on that VLAN device forms it. `OpenCircuit` and `readLoop` (`internal/plugins/isis/transport/backend_linux.go`) never read the tag; the false adjacency is inferred, so a red test on a Linux kernel comes first. This feature needs the received tag, which A-4 of `plan/post-release/engineering/spec-dataplane-seams-4-control-packet-rx.md` says no feature does |
| AC-34 | OSPF ABR with a configured area range (added 2026-12-29) | RFC 2328 Section 16.2 (3) ignores a Type 3 summary when it "equals one of the router's configured area address ranges (see Section 3.5), and the particular area address range is active". With range 10.0.0.0/16 on area 0, an ABR installs the route to a backbone summary for 10.0.5.0/24. It ignores a summary equal to an active range of any of its areas, and uses one equal to a range with no reachable network. `isConfiguredAreaRange` (`internal/plugins/ospf/spf/interarea.go`) today ignores every summary inside a range of the backbone, active or not, and reads no range of another area. OSPFv3 uses the same function. `TestOSPFConfiguredAreaRangeCoverage` asserts today's behaviour, so its change needs `ze-test-judge` |
| AC-35 | OSPF Prefix-SID of another topology (added 2026-12-29) | A Prefix-SID whose MT-ID (RFC 8665 Section 5) is not 0 installs no label and is counted, when it is the only one received for its prefix. Ze computes the default topology alone |
| AC-36 | TI-LFA repair over a Prefix-SID Ze must ignore (added 2026-12-29) | RFC 8665 Section 5: "A router receiving a Prefix-SID from a remote node and with an algorithm value that the remote node has not advertised in the SR-Algorithm TLV (Section 3.1) MUST ignore the Prefix-SID Sub-TLV." The repair lookup applies the tests of the primary install: topology 0, algorithm 0, and algorithm 0 advertised by the originator. With no other SID the route has no TI-LFA backup |
| AC-37 | TI-LFA repair label toward an ABR (added 2026-12-29) | The label Ze pushes to reach a P-node belongs to a prefix that is the P-node's own. An ABR that also advertises a lower /32 of another area is still reached through its own /32. When Ze cannot tell that a prefix is the router's own, the route has no TI-LFA backup |
| AC-38 | OSPF LDP synchronization with several LDP peers on a LAN (added 2026-12-29) | RFC 6138 Section 4: the Router-LSA carries no link to the transit network for the subnet "until LDP is operational with all neighboring routers on that subnet." With two neighbors on a segment that is not a cut-edge, the transit link is absent until both sessions are operational and the hold-down has passed |
| AC-39 | BFD Echo on an IPv6 single-hop session (added 2026-12-29) | With an `echo` profile and IPv6 enabled, a session to an IPv6 peer sends its Echo packets, receives them back, and goes Down with Echo Function Failed when they stop. Until Ze can do that, the session keeps its configured Control intervals and the commit names the limit. A slower Control interval with no Echo behind it is never the result |
| AC-40 | IS-IS router replaced on a point-to-point link (added 2026-12-29) | With the record of the old neighbor still inside its hold time, every IIH Ze sends reports the state, the System ID and the Extended Local Circuit ID of the neighbor heard last, and is signed for its level (RFC 5303 Section 3.2). The choice never depends on map order. The new adjacency comes Up without waiting for the old record to expire |

## 🧪 TDD Test Plan

### Unit Tests

| Test | File | AC |
|------|------|----|
| one red-first unit per AC | package of the producer | AC-1 to AC-10, AC-26 to AC-30 |
| `TestRouterIDChangeResendsALostFlush` | `internal/plugins/ospf/rfc2328_router_id_change_test.go` | AC-31 |

### Interop Tests (Scope: protocol)

| Scenario | AC |
|----------|----|
| `ospfv3-bfd-frr` | AC-9 |
| `isis-attached-bit-frr` | AC-32 |

## Files to Modify
- The producer files under Current Behavior.

### Integration Checklist
- [ ] Each fix reached through a received packet or config

### Documentation Update Checklist (BLOCKING)
- [ ] `docs/guide/ospf.md` (AC-5 removes the stated SHOULD gap)

## Implementation Steps
1. Read each producer at HEAD; move a fixed row to "Rows found already fixed".
2. Red test, fix, green, page edit, journal cell closed with the commit.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `validated-value-discarded-by-its-caller` | 2026-12-29 | AC-35: OSPF installs a Prefix-SID of another topology |
| `validated-value-discarded-by-its-caller` | 2026-12-29 | AC-36: TI-LFA repair ignores the SID's algorithm |
| `retained-entry-still-answers-lookups` | 2026-12-29 | AC-40: IS-IS point-to-point Hello can answer the replaced neighbor |
| `guard-added-to-one-half-of-a-pair` | 2026-12-29 | AC-39: BFD opens no IPv6 Echo socket |
| `field-carries-two-meanings` | 2026-12-29 | AC-37: TI-LFA repair label toward an ABR can lead to another router |
| `view-reads-one-instance-of-several` | 2026-12-29 | AC-38: OSPF LDP synchronization keeps one state for all LDP peers of a LAN |
| `requirement-applied-outside-the-case-it-names` | 2026-12-29 | AC-34: OSPF ABR ignores a summary inside an area range, not only one equal to it |
| `silent-fall-through` | 2026-12-22 | AC-33: IS-IS receive socket does not tell a tagged frame from an untagged one |
| `mandatory-algorithm-absent` | 2026-12-21 | AC-32: IS-IS level 1 router ignores the attached bit, and Ze never sets it |
| `key-omits-a-fact-the-builder-uses` | 2026-12-18 | AC-26: IS-IS next hop ignores the circuit of the first hop |
| `key-omits-a-fact-the-builder-uses` | 2026-12-18 | AC-27: OSPFv3 reverse cost of parallel links |
| `key-omits-a-fact-the-builder-uses` | 2026-12-18 | AC-28: OSPF neighbor with two interfaces on one LAN |
| `guard-added-to-one-half-of-a-pair` | 2026-12-18 | AC-29: OSPF helper misses own and aged-out changes |
| `guard-added-to-one-half-of-a-pair` | 2026-12-18 | AC-30: TI-LFA repair over a costed-out link |
| `session-never-establishes-with-the-peer` | 2026-10-27 | bgp-bfd-shared-session-widens |
| `field-carries-two-meanings` | 2026-09-08 | `api.StateChange.State` |
| `field-carries-two-meanings` | 2026-10-11 | `show bfd sessions` profile |
| `field-carries-two-meanings` | 2026-10-14 | `GroupSpec.IsOwner` |
| `guard-added-to-one-half-of-a-pair` | 2026-08-29 | OSPFv3 `default-information originate` |
| `declared-default-applied-by-each-consumer` | 2026-11-14 | OSPF SPF timer defaults declared in YANG, `config.go` and `spf/computer.go` |
| `guard-added-to-one-half-of-a-pair` | 2026-10-02 | `srAttachedAdvertisers` |
| `queued-request-waits-for-an-unrelated-trigger` | 2026-09-30 | IS-IS `receiveISH` |
| `repeated-instance-read-past-the-first` | 2026-10-20 | `bgplsArea.extendedV3` |
| `requirement-applied-outside-the-case-it-names` | 2026-10-20 | `v6PrefixSIDsFromTLV` |
| `silent-fall-through` | 2026-09-30 | BFD `EnsureSession` IPv6 |
| `guard-added-to-one-half-of-a-pair` | 2026-09-27 | vrrp `ownerfilter.go` ARP request |
| `rollback-forgets-partial-apply` | 2026-09-23 | vrrp shared-sysctl restore |
| `unwired-feature` | 2026-08-23 | vrrp unbound selector, `ze doctor`, metrics |
| `reference-checked-claim-unchecked` | 2026-10-13 | VRRP negatives on `TestDataplaneRestoreOnLastGroup` |
| `key-omits-a-fact-the-builder-uses` | 2026-09-27 | ospf NSSA translator set |
| `unwired-feature` | 2026-09-14 | runtime kernel without AH for OSPFv3 |
| `bound-too-small-for-its-own-burst` | 2026-08-29 | RSVP-TE `expiredPSBs` lifetime K*R below RFC 2205 floor |
| `claim-outlives-the-evidence-it-cites` | 2026-09-30 | OSPF `authStore.signKey` AuType 2 sequence regresses across restart |
| `declared-format-contradicts-payload` | 2026-10-20 | `v6EIntraAreaPrefixBody` references LS Type 0x2001 |
| `declared-format-contradicts-payload` | 2026-10-20 | `v6EInterAreaPrefixBody` has no Inter-Area-Prefix TLV |
| `gate-red-where-nothing-blocks-on-it` | 2026-09-17 | OSPF reload-created instance tests race in `reconcile` |
| `field-derived-from-the-message-not-the-sender` | 2026-10-31 | IS-IS `lspTypeBlock` L1L2 IS Type in L1 LSPs |
| `key-omits-a-fact-the-builder-uses` | 2026-10-13 | AC-17: `show bfd session address` answers the first map hit of two sessions to one address |
| `requirement-proven-in-one-state-of-many` | 2026-11-15 | AC-18: VRRP owner in Backup never preempts with `preempt false` |
| `announced-before-it-is-installed` | 2026-11-15 | AC-19: VRRP IPv6 NA burst lost before the virtual link-local is installed |
| `guard-added-to-one-half-of-a-pair` | 2026-12-18 | AC-23: OSPF graceful restart exit leaves a stale external LSA in place |
| `two-owners-share-one-name` | 2026-12-18 | AC-24: the OSPFv2 and OSPFv3 engines give the same SRLB label to two neighbors |
| `guard-added-to-one-half-of-a-pair` | 2026-12-18 | AC-25: OSPF graceful restart exit, kept routes, next hops and labels nothing wants |
| `component-rebuilt-during-reload` | 2026-12-21 | AC-31: an OSPF Router ID change sends its flush once |

## Rows found already fixed

| Class file | Date | Surface | Evidence |
|------------|------|---------|----------|
| `scenario-checker-waits-on-an-absent-peer.md` | 2026-10-31 | `ospf-multiaf-v4-frr` checker waits on an FRR the scenario never starts | 2026-11-02: fixed by 5ce5a9e38c (a second Ze from `ze-peer.conf`, since FRR ospf6d has no IPv4-unicast AF), 1c7c181359 (checker and config), bc9f7c9bea (IPv6 lab network), b5fdf9a87f (OSPFv3 Instance ID) and 8c9423c5d0 (RFC 5838 IPv4 next hop); the row is marked fixed by bfc162dd08 |

## Checklist

### TDD
- [ ] Tests written
- [ ] Tests FAIL (red recorded per AC)
- [ ] Tests PASS
- [ ] Scoped runs: `./le job run go test ./internal/plugins/ospf/... ./internal/plugins/isis/... ./internal/component/bfd/... ./internal/plugins/vrrp/...`, `./le test ospf`
