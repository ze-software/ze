# Spec: cards-wait-for-their-rules

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P1 |
| Subsystem | forwarding |
| Release reason | After a boot, and when a card arrives, a card can be on before any firewall rule is loaded for it |
| RFC gaps | - |
| Depends | plan/release/fixes/spec-firewall-follows-the-interface-name.md, plan/release/fixes/spec-listeners-open-on-a-waiting-card.md |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

On Linux a card stays off until its firewall rules are in, as on VPP. This spec is the second of three. The first, `plan/release/fixes/spec-firewall-follows-the-interface-name.md`, makes a rule find its card, and loads the rules again when a card arrives. The third, `plan/release/fixes/spec-firewall-address-list-never-stored.md`, is about a rule on an address list that was never stored. An independent judge read the three as one spec on 2027-01-01 and refused it: he found the first part sound, and the faults in the part that is here. They are open points of this design, under "Open points".

What Thomas was shown, and his words (`plan/records/ruling-firewall-follows-the-interface-name.md`). He was shown a table of what Ze does in each situation, and examples of it. In the last row, Ze cannot set up the rules of a card: the card stays off, with an alarm, and the other cards work. He was told the price: when that card is the one through which the router is managed, the operator needs the console or another card. Asked whether he approves the plan, with an unprotected card staying off, he answered: "Okay, you can do it." Then the main session proposed to do on Linux what Ze does on VPP, in place of a list for each interface: the cards are set up, but off, then the rules go in, then the cards go on. He answered (voice-transcribed): "Okay, it's actually better."

The outcomes of this spec:

- On Linux each card stays off until its rules are in, as on VPP. With no firewall configured, a card goes on at once.
- A card that cannot be protected stays off with an alarm, and the others work.
- SSH still starts before the firewall, and listens while its card is off.

The defect, by reading: `partitionBootStages` (`internal/component/plugin/server/routing_activate.go`) sets up the interfaces in the first stage of a start and the firewall in a later one. The kernel backend has nothing that holds a card.

## Required Reading

### Architecture Docs
- [ ] `plan/records/ruling-firewall-follows-the-interface-name.md` - what Thomas saw, his words, and the order of the work
  → Constraint: the order of 2026-12-13 stays (interfaces, SSH, routing). When Linux switches a card on before Ze runs, Ze cannot close the gap.
- [ ] `plan/records/ruling-essential-services-hold-boot.md` - the firewall holds the boot; SSH after the interfaces
  → Constraint: a ruleset that the kernel refuses at a start stops the start. "That card stays off and the others work" can only hold for what fails for one card, or for a load after the start.
- [ ] `docs/architecture/firewall/fw-6-firewall-vpp.md` - "Links wait for their ACLs", "After a VPP restart"
  → Decision: the seams exist on both sides. `firewall.LinkHoldBackend` on the firewall, `iface.WaitingLinkBackend` and `iface.FollowDataplaneRestored` on the interfaces.
- [ ] `docs/architecture/iface/management.md` - the worker that places an arriving card, and its waits
  → Constraint: that worker treats a card that is down as unfinished work. A card that waits for its rules must not look so.
- [ ] `docs/architecture/plugin/plugin-system.md` - apply stages, `OnStarted`, `StartAfter`
  → Constraint: a tier ends only after the `OnStarted` of its plugins has returned. That does not say that their tables are loaded (D-2).

**Key insights:**
- Nftables takes the whole ruleset or nothing. So on Linux one card cannot be refused while the rules of another are taken.
- A Linux rule compares names, so one load covers every card. A VPP ACL is bound to a port.
- A table of nftables belongs to no card. So data that is missing in one table concerns every card.

## Current Behavior (MANDATORY)

**Source files read (by reading, nothing run):**
- [ ] `internal/component/firewall/registry.go` - `applyMerged` calls the link hold of the backend after a good pass. `settleConfigRegistrationOnApply` says whether a pass may release links, and answers true for every pass of the firewall's own configuration
- [ ] `internal/component/firewall/backend.go` - `LinkHoldBackend`: six methods. Its comment says that the kernel backend does not implement it
- [ ] `internal/component/firewall/reconcile_pass.go` - a pass that fails while links wait raises `doctor-firewall-reapply`, with the names of the waiting links
- [ ] `internal/component/firewall/engine.go` - `configureAtStart` loads the static tables in the configure step. The tables of sourced groups follow in `OnStarted`
- [ ] `internal/component/firewall/plugins/irr/irr.go` - the IRR plugin starts a worker in `OnStarted`, queues a read and returns
- [ ] `internal/component/iface/restored.go` - `WaitingLinkBackend` (four methods), `openCommitHold`, and `FollowDataplaneRestored`, which signals after an interface pass that left links waiting, the end of a reload included. The first two have nothing in them about VPP
- [ ] `internal/component/iface/config_apply.go` - `ensureDeviceAdminUp` makes no call for a card that is up. A VLAN is set up by the backend when it is created
- [ ] `internal/component/iface/instance_owed.go` - `arrivals` lists a member that is in its instance and down, and `placeArrivals` sets it up
- [ ] `internal/plugins/iface/netlink/manage_linux.go` - `SetAdminUp` reads the link and sets it up. About twenty callers in `internal/component/iface` end here
- [ ] `internal/plugins/iface/netlink/instance_create_linux.go` - `placement.setUp` sets up a device that the backend has just created
- [ ] `internal/plugins/iface/netlink/bond_linux.go` - `BondAddMember` sets a member down before it joins (I-3)
- [ ] `internal/component/vpp/link_hold.go`, `internal/plugins/firewall/vpp/link_hold_linux.go` - the hold of VPP, its tickets and its deny ACL for tunnels
- [ ] `internal/component/plugin/server/startup.go` - three stages: the interfaces, then SSH and the other management services (`runManagementReady`), then the firewall with every other plugin. A plugin that fails in the first or the third stage ends the start
- [ ] `internal/component/ssh/listener_open.go` - `openListeners` opens each listener once, or none: the first failure closes what it opened. In the default instance it does not wait and does not try again
- [ ] `internal/core/vrfnet/vrfnet.go` - `Listen` opens a TCP listener, bound to a device for a named instance, and sets no other option
- [ ] `cmd/ze/hub/service_ssh.go` - `sshBuildImpl`: when SSH cannot open, it is reported (`reportStartBindFailure`) and the start goes on with SSH down
- [ ] `internal/core/dnsserver/freebind_linux.go` - `ListenConfig` sets `IP_FREEBIND`, for IPv4 and IPv6 sockets alike

**Behavior to preserve:**
- A card that is on stays on. Ze never switches one off because rules are missing.
- A table waits while the owner of one of its sets has not registered yet (`dropTablesMissingAProvidedSet`).
- On VPP, the tickets, the deny ACL of tunnels, the retry after 30 seconds and the recovery conditions.

**Behavior to change:**
- On the kernel backend, a card that Ze switches on waits for its rules.
- A listener can open on an IPv6 address that the router holds and the kernel does not let it use yet. SSH then opens while the cards are off.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Hold of links, firewall side | `internal/component/firewall/backend.go` `LinkHoldBackend`, called in `registry.go` `applyMerged` | After a good pass, the backend releases the links that wait. A bad pass reports them | extends: the kernel backend implements it too. No new call, report or code |
| Hold of links, interface side | `internal/component/iface/restored.go` `WaitingLinkBackend`, `openCommitHold` | Tells the backend when a commit is open, and asks it to release when the hold goes off | extends: the kernel interface backend implements it too |
| Signal that links wait | `internal/component/iface/restored.go` `FollowDataplaneRestored`, `notifyDataplaneRestored` | Wakes the VPP firewall after an interface pass that left links waiting | extends: the kernel firewall backend follows it |
| `vpp.LinkHold` | `internal/component/vpp/link_hold.go` | Holds VPP links by index, process and ticket | does not apply to the kernel: tickets, process numbers, parents, the deny ACL and terminal events answer problems of VPP ("What Linux reuses" below). Its rule `upAtCommitStart` is the answer to D-3 |
| The worker that loads again when a device changes | the follower that the first spec adds to `internal/component/firewall` | Loads the rules when a bound device changes | extends: a waiting card is one more reason to load |
| Arrival of a card | `internal/component/iface/instance_owed.go` `memberKeeper`; `plan/release/fixes/spec-iface-apply-on-device-appear.md` | Sets up a member of a named instance that arrives. That spec extends it to every card | extends at one point: a card that waits for its rules is finished for this worker |
| Boot stage of a plugin | `internal/component/plugin/registry/apply_order.go` `ApplyStage` | `interface` and `iface-dhcp` declare the interface stage. The firewall loads after SSH | does not change: SSH does not wait for the firewall |
| Bind of an address that is not there yet | `internal/core/dnsserver/freebind_linux.go` `ListenConfig` | Sets `IP_FREEBIND` for DNS | extends: the option moves to `internal/core/vrfnet`, and both use the one helper |
| The shared opener of listeners | `internal/core/vrfnet/vrfnet.go` `Listen` | Opens a TCP listener in a network instance. SSH, the web server, the looking glass, gNMI, gRPC, MCP and telemetry use it | extends: see "A listener before its card is on" |
| Wait of BGP for its address | `internal/component/bgp/reactor/reactor_iface.go`, `internal/component/bgp/reactor/listen_wait.go` | Opens the listener when the kernel reports the address usable | does not change |
| Read of another root by a backend | `internal/plugins/iface/vpp/register.go` `registry.AddConfigRead` | The VPP backend adds roots to what the interface component reads | reuses: the kernel firewall backend adds `firewall` |
| Report of a load that failed | `internal/component/firewall/reapply.go`, `doctor-firewall-reapply` | Names the waiting links and the cause | reuses |

## Design documents

The rows here are those that say something about the hold, the start or the listeners. The decision rows of the other derived pages are still owed: they get their verdicts when the open points are settled, and before the judge.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | door | "A plain Go call into another component's package is the classic defect." | agrees | `interface` and `firewall` both declare `RunsInProcessOnly`, so neither can run in another process |
| `ai/doors/system.md` | The core knows nothing, and everything registers | door | "Always-on code MUST NOT import a gated package." | agrees | The kernel backends do not import the VPP packages, and the interface component names no firewall |
| `plan/records/ruling-firewall-follows-the-interface-name.md` | Asked after the approval | owner ruling | "The cards are set up, but off, then the rules go in, then the cards go on." | agrees | It is the goal. It does not hold in a commit until D-1 is answered |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start configured SSH without waiting for VPP firewall programming. Enforce service access rules from the first connection." | agrees | SSH starts before the firewall, on Linux and on VPP. It opens its listener while the cards are off |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start interfaces first, then configured SSH independently of BGP" | agrees | SSH waits for the interfaces, for no rule and for no BGP |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start eligible routing protocols in ascending order of configured" | agrees | The order of routing does not change |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Stagger eligible routing protocol starts by one second" | agrees | The stagger does not change |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "The three ordering decisions of 2026-12-13 govern configuration apply order" | agrees | Interfaces, SSH, routing stay in this order. The firewall loads between SSH and routing, as today |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "Order BGP in the routing configuration apply sequence" | agrees | BGP is not touched |
| `plan/records/ruling-essential-services-hold-boot.md` | SSH while VPP is pending, 2026-12-13 | owner ruling | "Thomas confirmed on 2026-12-14 that SSH has no firewall prerequisite" | agrees | SSH waits for no rule. Over a card that waits, a client reaches it when that card goes on |
| `ai/META-DECISIONS.md` | Goal and scope | owner rule | "interfaces first, then SSH independently of firewall and BGP" | agrees | The same point |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "when one fails at boot, ze does not start in service" | agrees | A ruleset that the kernel refuses ends the start (AC-9). The row also forbids a start with a part of the firewall left out. D-2 names ways to such a start, and the design has to close or state each one |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "A plugin that fails while it starts still stops startup as before." | agrees | AC-9 |
| `docs/architecture/core-design.md` | Design decisions | decision of 2027-01-01 | "Traffic that the configuration sends through a tunnel goes through the tunnel, or Ze drops it" | agrees | A tunnel that waits is off. What its traffic does meanwhile belongs to the arrival spec, which writes the routes that drop it |
| `docs/architecture/config/transaction-protocol.md` | Design decisions | decision of 2027-01-01 | "A commit or a reload that fails leaves everything as it was" | agrees | AC-10 |
| `docs/architecture/config/transaction-protocol.md` | Design decisions | decision of 2026-04-07 | "A plugin starts to apply only after the plugins it depends on have finished" | agrees | It is why the IRR and the WireGuard plugin apply after the firewall, and so why D-1 exists |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | The table of its plugin has to be in before its device goes on (D-1, I-4) |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "are declarative through configuration editing and `commit`; no `request interface` command" | agrees | No command switches a card on. The configuration asks, and the load of the rules answers |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "stay: they change the machine's state directly, in place of the Unix commands" | agrees | The shell command is not held |
| `docs/architecture/dns/server-harness.md` | Freebind | primary design document of `internal/core/dnsserver` | "a probe that must bind as a listener does" | agrees | The probes keep the same option, from its new place |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "answers on every listener the operator configures, HTTP or HTTPS" | agrees | The listeners stay as configured. One on an IPv6 address opens a second earlier |
| `docs/architecture/provisioning/image-server.md` | Design decisions | decision of 2026-12-22 | "An enabled image server names the interfaces it listens on" | agrees | It binds an IPv4 address, which the kernel allows while the card is off |
| `standards/rfc/short/rfc4862.md` | Compliance Checklist | derived standard (`internal/component/iface`) | "[RFC4862-5.4-1] [MUST] Duplicate Address Detection MUST be performed on all unicast addresses prior to assigning them to an interface, regardless of whether they are obtained through stateless autoconfiguration, DHCPv6, or manual configuration (§5.4)" | agrees | The addresses are set while the card is off, and the kernel checks them when it goes on. `TestIntegrationHeldCardKeepsItsAddresses` reads that (`A-1`) |

## Open points

The judge's findings of 2027-01-01. His evidence is from reading the code. The design answers each one before it goes to a judge again.

| # | Finding | Evidence | His fix |
|---|---------|----------|---------|
| D-1 | In a commit, a card goes on with rules missing. Example 1: a commit adds `printer` and an IRR binding on it, and `printer` is on before the binding exists. A new WireGuard device with `allow-from` has the same fault. Example 2: a commit adds a rule on a new IRR list. The whole table is left out of that pass, the pass succeeds, and the card goes on with no table. VPP has the same gap today | `firewall-irr` and `firewall-wireguard` declare `Dependencies: firewall`, so they apply after it. `settleConfigRegistrationOnApply` answers true for any pass of the firewall's configuration. `dropTablesMissingAProvidedSet` leaves a table out without an error | In a commit, release after the last table owner that takes part has applied, and before routing. Never release on a pass that left a table out for a missing set. AC-24 |
| D-2 | The start rests on two statements that the code contradicts. "Routing finds the cards on": the IRR tables load later than `OnStarted`, so routing can start with the cards off. "An owner that fails at a start ends the start": when the kernel refuses an IRR or URL table, Ze starts, and nothing says whether the cards go on. Two more starts leave a part of the firewall out: a sourced table that cannot be lowered, and a list that is too long | `OnStarted` in `internal/component/firewall/plugins/irr/irr.go` starts the worker, queues a read and returns. `OnStarted` in `internal/component/firewall/engine.go` ignores the result of `reconcileInitial`. `storeReader.apply` (`internal/component/firewall/plugins/irr/stored.go`) logs a refusal and tries again after a minute. The `lowerErr` branch of `runPassLocked`, and `refuseOversizedRefs` | Make the first IRR pass synchronous in `OnStarted`. Separate "no data", which counts as loaded, from "refused". For "refused", choose: end the start, or keep the cards off with the alarm. AC-25 |
| D-3 | A card that was released once is not held again. Example: `printer` was on, then disabled. One commit enables it and adds a drop rule: it goes on in the interface step with the old rules. The same when a commit moves a name to another card that was released earlier | Steps 1 and 2 below remember a released index for good. VPP does not: `LinkHold.RequestUp` holds every link that was not up when the commit began (`upAtCommitStart`, `internal/component/vpp/link_hold.go`) | Take over that rule. It keeps "down and up with no wait" for a card that was on. AC-26 |
| I-2 | Two places switch a device on and are in no table here: `ensureAddress` (`internal/plugins/provision/iface_linux.go`), and the `LinkSetUp` of `internal/component/ike/dataplane/espform_tun_linux.go`. Which process runs the first was not followed | Both calls were read | Each one is held, or gets its reason in "Which devices are held" |
| I-3 | A member of a bond goes on past both places of step 1 | `BondAddMember` sets a member down before it joins. Measured by the main session on Linux 7.4.0-ze in a fresh network namespace, 2027-01-01: a card that is down and joins a bond that is down is on (`UP`) when it joins. So it is a fact | The join is a third place that asks the hold, or the member is set down after it. AC-4 has a bond |
| I-4 | WireGuard `allow-from` with no `firewall` block. The hold asks only whether a `firewall` block exists, so that device goes on before its list is enforced | The registration in "Layering" | Cover it, or write it under "Known Limitations" |
| I-5 | The measurement of the listeners stands in a spec alone | "A listener before its card is on" | A row in the `## Facts` section of `docs/architecture/dns/server-harness.md`. The measurement of I-3 gets one in `docs/architecture/iface/management.md` |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The configuration, at a start and at a commit: every interface entry that is not disabled.
- A card that arrives.

### Transformation Path

**A. A card waits.** The hold is a small object of `internal/component/iface`: whether it is on, the devices that wait, in order, and the indexes that were released. It stands there because that component alone knows that a device is `uplink`, and both kernel backends can reach it. It takes the place that `vpp.LinkHold` has between the two VPP backends.

1. The kernel interface backend (`internal/plugins/iface/netlink`) switches a device on at two places: `SetAdminUp`, and `placement.setUp` for a device it has just created, such as a VLAN. Both ask the hold. While the hold is on, a device that is off and was not released before is noted, with its kernel index, and the call succeeds. Everything else about it is set up as today. D-3 changes "was not released before", and I-3 adds a place.
2. After a good pass the kernel firewall backend (`CompleteLinkHoldApply`) tells the hold to release, and the hold switches the noted devices on, in the order in which they were asked for, so a card comes before the VLANs on it. A released index is remembered, so a later commit can take the card down and up with no wait.
3. While a commit is open, only the pass of the firewall's own configuration releases what that commit noted. A pass of another owner in the middle of the commit would switch the card on with the old rules. VPP has the same rule. D-1 replaces this step.
4. A device that is set down, or is deleted, leaves the note. So the undo of a refused commit needs nothing new: the interface step already records the way back to "down", and that covers a card that the firewall released in the meantime.

**B. Who starts a load:**

| Moment | What happens |
|---|---|
| Start | Interfaces (cards noted), then SSH, which listens and is not reached yet. Then the firewall, and after it its IRR and WireGuard plugins. When the last of them that the configuration asks for has loaded its tables, the cards go on. Routing starts after all plugins of that stage (D-2) |
| Commit | Interfaces first, then the firewall section and the other table owners (D-1). What still waits at the end of the reload is signalled, as on VPP |
| A card arrives | The worker of the interface component sets the card up. The card is noted, the signal of the interface component wakes the firewall, which binds, loads and releases |
| Firewall removed by a commit | The hold goes off, and a card that still waits goes on |

### Which devices are held

| Device | Held? | Reason |
|---|---|---|
| A card, a bond, a bridge, a VLAN unit, a tunnel, WireGuard, `xfrm`, `veth`, `dummy` that the interface configuration sets up | Yes, until the first good load after the device appeared | All of them pass the two places of step 1, a member of a bond excepted (I-3) |
| Loopback, and the device of a network instance (kind `vrf`) | No | Neither brings a packet in from outside, and the routes of an instance need its device |
| A PPPoE client, a subscriber session of PPPoE or L2TP | No | It comes up through its own PPP path, over a card that was held. Its name is in the rules before it exists |
| A macvlan of VRRP, an owned bridge, an owned `veth` | No | Their own creation sets them up, under a name that the rules already hold. VRRP and the containers declare that they start after the firewall (`A-12`) |
| A device that was on when Ze started, or when the first firewall was committed | No | Ze takes no running card off. Its rules are in from the first load on |
| A card that an operator sets up in a shell | No | `ze interface up` runs in a process of its own, as `ip link` does |

**A restart of Ze.** With no `flush-on-shutdown`, the kernel keeps the tables while Ze is away. The cards are on, so none is held, and the first load replaces the tables of the firewall block in one step. A table on a list from a URL, DNS or IRR follows in the second one (AC-11).

**The first `firewall` block.** The cards stay on. A card that the same commit adds waits for the load. How the firewall plugin starts inside a commit belongs to `plan/release/fixes/spec-refused-commit-changes-nothing-3-start-on-the-running-config.md`. Both forms work here: when the plugin starts with the new configuration, its load at the start releases the card, and when it starts with the running one, the apply does.

**SSH after a failed load of the rules:**

| When | SSH | Cards | What the operator sees |
|---|---|---|---|
| At a start, when the kernel refuses a rule | Starts, and ends with Ze: the failed firewall ends the start with exit code 1 (`cmd/ze/hub/main.go`, the error of `eng.Start`), as today. So also over a card that was on already, SSH answers only until then | Each card that was off stays off | The error of the firewall on the console (`printPluginStartupFailure`), and a log line |
| At a commit | Goes on | No running card changes | The refusal of the commit |
| A card arrives | Goes on over the other cards | The new card stays off | `doctor-firewall-reapply`, and a log line |

So when the only card of the router is the one that waits, the operator needs the console. Thomas was told so (the same record).

### A listener before its card is on

Measured by the main session on Linux 7.4.0-ze, 2027-01-01, in a new network namespace with a `veth` pair: an address on the card, then bind and listen on TCP.

| Card | IPv4 | IPv6 | IPv6 with `IPV6_FREEBIND` | IPv6, address added with `nodad` | `::` |
|---|---|---|---|---|---|
| Off | works | refused (`EADDRNOTAVAIL`) | works | works | works |
| Just switched on | works | refused | works | works | not tried |

The bind of IPv6 works 1.09 seconds after the card goes on, when the kernel has looked for a duplicate of the address. Not covered: a real card, VPP, UDP, a socket bound to a device (`SO_BINDTODEVICE`), and the option `IP_FREEBIND`, which the DNS helper of Ze sets for both families.

**So SSH has this fault today.** By reading, SSH opens once, and the start goes on with SSH down when that fails. With an IPv6 address on a card that Ze has just switched on, that is the case for a second. One failed address closes the other listeners of SSH too. The report names it. SSH stays down until the next start or a commit that opens it again.

**The rule, in `vrfnet.Listen`:** it opens the listener as today. When the kernel says that the address cannot be used, and an interface of that network instance holds the address, it opens it again with the option. When no interface holds the address, the refusal stays as it is, so a wrong address in the configuration is still found at the commit. The option alone, with no question, would accept every wrong address in silence. When the duplicate check then finds a duplicate, the listener stays open and nobody reaches it, as with any address that is lost later.

| Listener | Opens | Needs the rule? |
|---|---|---|
| SSH | Before the cards go on | Yes. It uses `vrfnet.Listen`, so its own code does not change |
| Web, looking glass, gNMI, gRPC, MCP, telemetry | After all plugins have started | Yes, for the second after the cards go on. They use `vrfnet.Listen` too |
| REST (`internal/component/api/rest/server.go`) | The same | Yes, and it opens a socket of its own |
| The hub for managed routers, and the acceptor of external plugins | After all plugins have started, and at the start of the plugins | Yes, for an IPv6 address of a card. Both open their socket through `StartListeners` (`internal/component/plugin/ipc/tls.go`), which does not use `vrfnet.Listen` |
| The BMP receiver (`internal/component/bgp/plugins/bmp/receiver.go`), GeoDNS (`internal/plugins/geodns/server.go`, through `internal/core/dnsserver` with the option off), BFD (`internal/component/bfd/transport/udp.go`) | In the same stage as the firewall, so perhaps before the cards go on | Yes, and none of them uses `vrfnet.Listen`. BFD and the UDP side of GeoDNS are not covered by the measurement |
| L2TP (`internal/component/l2tp/listener.go`) | After the plugins | Yes, UDP, a socket of its own |
| The DNS resolver, AS112 | In the same stage | They have the option already |
| DHCP, TFTP and image servers, IKE, LDP, the RADIUS change listener | In the same stage, or after | No: they bind IPv4 or every address. DHCP and TFTP also bind a device that is off, which was not measured |
| BGP, RSVP-TE | After the cards go on | No: both wait for the address and open then |
| OSPF, IS-IS, VRRP, Router Advertisement | By interface | Not followed. They do not listen on an address from the configuration |

The listeners that do not use `vrfnet.Listen` get the same rule in `plan/release/fixes/spec-listeners-open-on-a-waiting-card.md`, because they fail in that second today and have nothing to do with rules. It lands before the cards wait: with a card that waits, GeoDNS, BFD and the BMP receiver would fail for certain on an IPv6 address, and not for a second alone. The helper in `internal/core/vrfnet` is written by the spec that lands first.

### What Linux reuses from VPP, and what it does not need

| Of VPP | On Linux |
|---|---|
| `firewall.LinkHoldBackend`, and its call after each pass | Used as it is. Three methods have work: release, the names of the waiting links, and the outcome that starts a retry. The other three answer "nothing" |
| `FollowDataplaneRestored`, `ReapplyBackend`, `doctor-firewall-reapply` | Used as they are. The alarm gets the names of the configuration, because the hold knows them |
| `iface.WaitingLinkBackend` | Used for the open commit and for the end of the hold. It has no call that says "the rules are in". On VPP that call goes to `vpp.LinkHold`, and on Linux to the hold of the interface component |
| A mark for each link that got its ACL | Not needed. A VPP ACL is bound to a port, so a port can be left out. A Linux rule compares names, so one load covers every card |
| Tickets against an index that is used again in the middle of a pass | Not needed in that form. A card that is noted while a pass runs waits for the next one, because the release takes the cards that were noted when the pass began |
| Deny ACL for tunnels | Not needed: a Linux tunnel that is down receives nothing (`A-5`) |
| "Not connected", VPP restarts, recovery conditions | Not needed: the kernel is always there |
| Retry after 30 seconds without an answer | Needed: `ErrKernelTimeout` exists on this backend too |

### Layering

| Package | Imports | Registers |
|---|---|---|
| `internal/component/firewall` | as the first spec leaves it | which of its owners have to load before the cards go on at a start: the IRR and the WireGuard plugin register a name and the question "does this configuration ask for you" |
| `internal/plugins/firewall/nft` | `internal/component/iface`, as the VPP backend does today | with the interface component, from `init()`: for backend `kernel`, the question "does this configuration have a `firewall` block" (I-4), and `registry.AddConfigRead` of `firewall` for `interface` |
| `internal/plugins/iface/netlink` | as today | nothing new. It asks the hold before it switches a device on |
| `internal/component/iface` | no firewall package | it owns the hold, with three calls for a firewall backend: release what waits, name what waits, and "no card may be released now". It is also the place where that question is registered. It names no feature. With no registration, and so in a build without the firewall, no card waits |

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Firewall to interface component | In-process call and signal. Both plugins are `RunsInProcessOnly` | No |
| Service to kernel | A socket option before the bind | No |

### Changed-Wire Census

**Search evidence:** no message between processes, file format or packet changes. The seams of this spec are Go interfaces inside the daemon: `LinkHoldBackend`, `WaitingLinkBackend` and `FollowDataplaneRestored`, searched in the Go files of `internal/` on 2027-01-01. Positive control: the search finds the VPP backends, which implement and follow them today.

### Integration Points
- `settleConfigRegistrationOnApply` gains one condition at a start: no owner that the configuration asks for is still missing, the sourced tables of the firewall itself included. The reason: Thomas approved that a card is off until its rules are in, and a table that waits for data which Ze has on disk is a rule that is not in. D-1 and D-2 extend it to a commit, and define "has loaded".
  - When a list has no stored data, the cards do not wait for it: its data comes over the network, and so needs the cards. What the rule does until then is the subject of `plan/release/fixes/spec-firewall-address-list-never-stored.md`. Until that one lands, the table of such a list is out, as today.
  - The condition is in the part that both backends share, so VPP gets it with no code of its own, and needs one test here. To keep VPP as it is would need a switch, which is more.

## Risks & Assumptions

The numbers are those of the spec before the split. Those of the other two specs are not used here.

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Linux keeps the addresses that are set on a card that is off, IPv6 too, and they work once it is on | Knowledge of the kernel, not run | The cards need their IPv6 addresses after the release | `TestIntegrationHeldCardKeepsItsAddresses`, which also sees the duplicate address check run when the card goes on | unvalidated |
| A-2 | A service that binds an IPv6 address of a card that is off is refused by the kernel, and accepted with the freebind option | The measurement in "A listener before its card is on" | SSH cannot open before the firewall loads | Measured, 2027-01-01, TCP on a `veth` | confirmed |
| A-4 | The DHCP client of a card that is off waits and then works. SSH and routing do not wait for its lease | `acquireV4` tries again after 5 seconds, by the reading in `spec-iface-apply-on-device-appear.md`. The card is off for the time of one load | A start with DHCP is 5 seconds slower | The test of `AC-4`, with DHCP | unvalidated |
| A-5 | A Linux tunnel that is down hands on no packet | Knowledge of the kernel, not run | Tunnels need a drop rule while they wait | `TestIntegrationHeldTunnelReceivesNothing` | unvalidated |
| A-6 | No step of the interface apply reads back that a card is up, or needs it up, before the release | Reading of `ensureDeviceAdminUp` and `setAdmin`. The other callers of `SetAdminUp` were only listed | That step fails at a start with a firewall | Each of the callers read in phase 1, and the start test with a bond, a bridge, a VLAN, a tunnel and an instance | unvalidated |
| A-9 | A commit applies the firewall section after every interface operation, and before the static routes | `docs/architecture/config/apply-ordering.md`: sections run after the addressing zone, and routing last | A static route through the new card is refused, or the card waits until the end of the commit | The test of `AC-5` | unvalidated |
| A-11 | SSH can bind an IPv6 address right after its card goes on | The same measurement | It is broken: the bind is refused for 1.09 seconds. SSH has no wait and no second try, so the rule in `vrfnet.Listen` covers that second too | Measured, 2027-01-01 | broken, and the design follows the result |
| A-12 | The devices that other code creates (macvlan, owned bridge, owned `veth`) appear after the first load | `StartAfter` of VRRP and of the containers names the firewall. The files that create the devices were not read | They have to ask the hold too | Phase 1 reads `internal/plugins/iface/netlink/macvlan_linux.go`, `internal/plugins/iface/netlink/owned_link_linux.go` and `internal/plugins/iface/netlink/owned_bridge_linux.go` | unvalidated |
| A-14 | No plugin that starts before or beside the firewall fails for good because its card is off | Routing starts after that stage. Policy routing writes a route again when its interface comes up. The others were not followed | That plugin starts after the firewall | Phase 1 reads what each plugin of that stage does with a card at its start | unvalidated |
| A-15 | `IP_FREEBIND` does for an IPv6 socket what `IPV6_FREEBIND` did in the measurement, and the list of addresses of an interface holds one that the kernel still checks | AS112 uses the first for IPv6 today. The second is knowledge of the kernel | The helper sets the IPv6 option for IPv6 | `TestListenOnAnAddressNotUsableYet` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-2 | A card waits and nobody loads | A card is off with no alarm | The worker looks at the end of every reload, and after every interface pass. A pass that succeeds releases all that waits |
| R-3 | The arrival worker sees a held card as "down, not finished" and applies again each second | The log repeats the apply | A held card counts as placed. Today the interface component can ask only whether any card waits, so the kernel backend also answers for one card |
| R-6 | The firewall pass and the interface worker wait for each other | A start or a commit that stops | The pass asks the resolver only, which takes no lock of the worker. The release makes one kernel call for each card under the lock of the hold alone. The interface worker never calls the firewall: it signals |
| R-7 | The cards stay off for as long as the plugins of the firewall stage need, and a remote operator waits for SSH | The start takes longer than today | The cards wait for the firewall and its owners alone, and not for the end of the stage. One load is limited by `ze.firewall.nft.netlink-timeout` |
| R-9 | A release that fails for one card (the kernel answers an error) stops the others | One bad card, and the cards after it stay off | Each card is tried. The one that failed keeps waiting and is named in the alarm |
| R-10 | One commit adds a card and an SSH listener on its IPv6 address. In a commit, SSH changes before the firewall section, so the card is still off | The commit is refused | Closed by the rule in `vrfnet.Listen`: the card holds the address, so the listener opens. By the measurement, that commit is refused today for the same second. AC-5 covers it |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A card stays off, and the router is reached by its console only. Or a card is on before its rules, as today |
| How is it reverted? | The commits are reverted. No configuration changes |
| Who else touches this path? | `spec-iface-apply-on-device-appear.md` (the worker), `spec-refused-commit-changes-nothing-1-apply-order.md` (the order of sections, and the follower in `restored.go`), `-3-` (the start inside a commit) |

**Who owns which step when a card arrives:**

| Step | Owner |
|---|---|
| Notice the card, decide which entry it belongs to | `spec-iface-apply-on-device-appear.md` |
| Set up addresses, MTU, VLANs, mirrors, memberships and tunnels, and ask for the card to go on | the same |
| Bind the rules to the card and load them | `spec-firewall-follows-the-interface-name.md` |
| Hold the request, switch the card on after the load, and the alarm when the load fails | this spec |
| Start DHCP, Router Advertisement and the other services of the card | `spec-iface-apply-on-device-appear.md`. They find the card on, or try again |

Until the arrival spec lands, only a card of a named network instance is set up by itself when it arrives. Any other card waits for a commit, as today, and then takes the path of a commit. That spec is `ready` and does not name the hold: it has to say that a held card counts as placed.

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A start with a card that is off and a rule on it | → | `SetAdminUp`, `CompleteLinkHoldApply` of the kernel backend | `test/firewall/firewall-cards-wait-for-rules.ci` |
| A card that arrives | → | `FollowDataplaneRestored`, the release | `test/firewall/firewall-arriving-card-waits.ci` |

## Acceptance Criteria

The numbers are shared with the other two specs, so a number has one owner. Each test of a card that waits uses a chain that accepts by default and a rule that drops on the interface. With a rule that accepts, a card that is on too early would look right.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-4 | A start with a firewall, and with a card, a VLAN, a bond, a bridge, a tunnel and a network instance that are all off. The configuration also has a table of a sourced group and one of the IRR plugin, both with stored data | In the order of the kernel events, every one of these devices, the members of the bond included, goes on after all the tables are in. SSH listens before that, on an IPv4 and on an IPv6 address of the card, and answers on both when the card is on | Loopback and the device of the network instance can be on earlier: no packet from outside comes in there |
| AC-5 | A running router with a firewall. One commit adds `ethernet printer`, a rule on it, and an SSH listener on its IPv6 address | The card goes on after the table that holds the new rule. The commit succeeds, SSH answers on the new address, and a static route through `printer` of the same commit works | Cards that were on stay on through the whole commit |
| AC-6 | A router with no `firewall` block starts. Then a commit adds the first block | At the start each card goes on at once. At the commit no card goes off, and the rules act from the load on | Packets before the load pass, because no firewall was configured |
| AC-8 | A card of a declared interface arrives, and the kernel refuses the load, or does not answer | The arriving card stays off. All other cards stay on, with the rules they had. `ze show warnings` has `doctor-firewall-reapply`, which names `uplink`, the cause and the fix. When a later load succeeds, the card goes on and the warning goes | An unanswered load is tried again after 30 seconds. A refused one waits for a commit or for the next card |
| AC-9 | A start whose rules the kernel refuses | Ze does not go in service. The console shows the error of the firewall with its reason. Each card that was off is still off | A card that was on before Ze started stays on, with the tables that the kernel still has |
| AC-10 | A commit that the firewall refuses, or that fails after the firewall applied, and that also adds a card | The commit fails. The new card is off and has no configuration. Every other card stays on, and its rules are those from before | none: each thing that the commit changed goes back |
| AC-11 | Ze restarts while the kernel keeps its tables and the cards are on | Every card stays on. The tables of the firewall block change in one step, and the dropped port stays closed for the whole time | A table on a list from a URL, DNS or IRR is out of the kernel until its owner has loaded, as today: the firewall loads its tables in two steps, and no card that is on is taken off for it |
| AC-15 | A commit, and a start, with an SSH listener on an IPv6 address that no interface holds | It is refused at the commit, and reported at the start, with the message of today. An address of a card that is off, or that has just gone on, is accepted | The DNS resolver and AS112, which accept an address that comes later, as today |
| AC-22 | A card of a declared interface arrives, under another Linux name than before, and the load succeeds | The rules name the card before the card is on, with no commit | The counters of the tables that are written again start at 0 |
| AC-23 | A card waits, and the interfaces cannot be read while a pass runs | The card stays off until a pass can read them | none: a pass that cannot find the card protects nothing |
| AC-24 | One commit adds `printer` with an IRR binding. Another adds a WireGuard device with `allow-from`. A third adds a card, and a rule on an IRR list that is new in that table | In each, the device goes on after the last of these tables is in, and before routing uses it. On VPP too | Devices that were on stay on |
| AC-25 | A start in which the kernel refuses the table of an IRR list or of a URL list, one in which such a table cannot be built, and one in which a list is too long | The outcome that D-2 chooses, the same for all, and never a card that is on with a part of the firewall left out in silence | A list with no stored data: its cards go on, because its data needs them |
| AC-26 | `printer` was on, and is disabled. One commit enables it and adds a rule that drops on it. Then the same with a commit that gives the name `printer` to another card that was on before | The card goes on after the table with the new rule | A card that was on when the commit began goes down and up with no wait, for example for a new MTU |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Restarts the router, and logs in over SSH | interfaces, hold, SSH listens, load, release | `test/firewall/firewall-cards-wait-for-rules.ci` |
| 2 | Plugs the card in again | created event, worker, hold, signal, load, release | `test/firewall/firewall-arriving-card-waits.ci` |
| 3 | Reads why a card is off | failed pass, `doctor-firewall-reapply`, `ze show warnings` | `test/firewall/firewall-card-stays-off.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestReleaseWaitsForTheOwnersOfAStart` (`internal/component/firewall`) | No release before the sourced tables, the IRR and the WireGuard plugin have loaded, when the configuration asks for them. Release at once when it does not | |
| `TestReleaseWaitsForTheOwnersOfACommit` (`internal/component/firewall`) | AC-24 | |
| `TestCardsGoOnWithoutAListNeverStored` (`internal/component/firewall`) | The pass of an owner that found no data counts as loaded, so the cards are released | |
| `TestVPPReleaseWaitsForTheOwnersOfAStart` (`internal/plugins/firewall/vpp`) | The same condition on VPP, with the hold of VPP | |
| `TestHeldLink` (`internal/plugins/iface/netlink`, Linux) | Steps 1 to 4: noted at both places, released in order, the open commit, dropped on down and on delete, exempt kinds, a card noted during a pass, one card that fails, and AC-26 | |
| `TestHeldCardIsNotPlacedAgain` (`internal/component/iface`) | `R-3` | |
| `TestListenOnAnAddressNotUsableYet` (`internal/core/vrfnet`, Linux) | AC-15: a card that is off, one that has just gone on, an address that nobody holds, and the same in a network instance | |

### Boundary Tests (numeric inputs)
N-A: the change takes no number.

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `firewall-cards-wait-for-rules` | `test/firewall/firewall-cards-wait-for-rules.ci` (`needs-linux`, QEMU) | AC-4, AC-6, AC-11: reads the kernel events in their order | |
| `firewall-commit-adds-card` | `test/firewall/firewall-commit-adds-card.ci` (`needs-linux`) | AC-5, AC-10, AC-24 | |
| `firewall-arriving-card-waits` | `test/firewall/firewall-arriving-card-waits.ci` (`needs-linux`) | AC-22, AC-23, with a member of a named instance until the arrival spec lands | |
| `firewall-card-stays-off` | `test/firewall/firewall-card-stays-off.ci` (`needs-linux`) | AC-8, AC-9, AC-25: a ruleset that the kernel refuses | |
| `TestIntegrationHeldCardKeepsItsAddresses`, `TestIntegrationHeldTunnelReceivesNothing` | `./le test integration iface` | `A-1`, `A-5`. They run first, before the phase that rests on them | |

### Interop Tests (Scope: protocol)
N-A: no protocol with a peer changes.

## Subsystems changed
- `internal/component/firewall` - the condition of a release at a start and in a commit, the owners of a start, and the first pass of its IRR plugin
- `internal/plugins/firewall/nft` - `LinkHoldBackend`, and the question whether the configuration has a firewall
- `internal/component/iface` - the hold, the registration that turns it on, its state at each apply, and the arrival worker for a card that waits
- `internal/plugins/iface/netlink` - the hold in `SetAdminUp`, at the creation of a device and at the join of a bond, and `WaitingLinkBackend`
- `internal/core/vrfnet` - the shared opener of a listener, for an address that the router holds and cannot use yet
- `internal/core/dnsserver` - its socket option moves to `internal/core/vrfnet`, and it uses it from there

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No new setting |
| CLI commands/flags | No | None |
| Functional test for new RPC/API | Yes | `test/firewall/*.ci`, above |
| Env var registration | No | None |
| Doctor check for runtime dependencies | No | No new dependency |
| Doctor code per problem class | Yes | A load that fails while a card waits: `doctor-firewall-reapply`, at run time, raised today with the names of the waiting links. Its text is checked for the kernel, because it was written for VPP. A refused start: the code that a failed start of a plugin gives today |
| Prometheus counters/metrics | No | `ze_firewall_apply_*` count the extra passes |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 2 | Config syntax changed? | No | No setting changes |
| 3 | CLI command added/changed? | No | No command changes |
| 6 | Has a user guide page? | Yes | `docs/guide/firewall.md` |
| 12 | Internal architecture changed? | Yes | `docs/architecture/firewall/README.md` (hold), `docs/architecture/firewall/fw-6-firewall-vpp.md` (the hold is not VPP's alone), `docs/architecture/iface/management.md` (a card that waits), `docs/architecture/hub-architecture.md` (SSH listens while the cards wait, on Linux too), `docs/architecture/dns/server-harness.md` (where the freebind option stands) |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Run `./le spec citation anchors spec` for this spec at each phase |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | none: a search for `firewall` in `features/` found no page. To be confirmed with `./le doc pages list` | nothing | 2 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/firewall.md`, `docs/features/interfaces.md` | That a card is off until the rules are in, and what an operator sees when a load fails | 2, 3 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/faq/faq.md` names the firewall. Its text was not read | To be read in the phase | 3 |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: no `firewall` in `docs/comparison.md`. `website/compare/nos.md` was not read | To be read in the phase | 3 |
| Wiki (`grep -il "firewall" ../wiki/*.md`) | the pages that follow `docs/guide/firewall.md` | the same as the guide | wiki sync |

## Design presentation

### What changes

How a start works:

    interfaces          SSH          firewall                    cards           routing
    set up, but off --> listens  --> find the card of uplink, --> on, and    --> starts
                                     load all rules at once       SSH answers

A card that is plugged in later takes the same way: set up and off, load, on. Two connections that VPP already uses join the two parts: one holds the cards, the other says that cards wait. Linux then uses both.

### Before and after

1. A start of a router with a firewall:

       before   cards on > SSH answers > firewall loaded
       after    SSH listens > firewall loaded > cards on, and SSH answers

2. `uplink` comes back, and the rules cannot be loaded:

       before   the card is on, and the rule does not protect it
       after    uplink stays off, and the other cards work. ze show warnings names uplink, the cause and the fix

3. A start with SSH on an IPv6 address of `uplink`:

       before   SSH can stay down: Linux does not let it use the address in the first second, and SSH tries once
       after    SSH listens, and answers when the card is on

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Make `vpp.LinkHold` general and use it for Linux | Most of it answers problems of VPP. The Linux hold is a list of waiting cards and a list of those that were on |
| A rule that drops everything until the real rules are in | It closes the gap as well, but the card looks on and passes nothing. Thomas approved that the card is off |
| Hold the cards in each of the twenty places that switch one on | The next new place would be forgotten |
| Load the firewall before SSH starts | Thomas confirmed on 2026-12-14 that SSH has no firewall prerequisite. It gains nothing: nobody reaches SSH over a card that is off |
| SSH waits for its address, or tries again | It needs a worker in SSH, and the same in each other service. One rule in the shared opener does it for all |
| Release the cards after the tables of the firewall block alone, as on VPP today | The tables of the address lists, of IRR and of WireGuard follow in the same stage, and a card would be on without them |
| Release the cards when every plugin has started | Routing starts before that moment, and needs the cards |

### Documents departed from
none so far. The open points can change that.

### Choices for Thomas
None yet. D-2 can become one: what Ze does at a start when the kernel refuses a table that is loaded after the static ones.

Settled by the main session from his rulings and from the measurement, and not by words of his: SSH stays before the firewall (`C-1`, "A listener before its card is on"), and the cards wait for every rule whose data is stored (`C-3`, "Integration Points").

## Implementation Steps

To be written again when the open points are answered. Today's cut:

1. **Phase: Wiring and the facts of the kernel (MANDATORY FIRST)** -- the two wiring tests, red. The integration tests of `A-1` and `A-5`, and the one of `A-15`. Read the callers of `A-6`, the files of `A-12` and the plugins of `A-14`
   - Verify: each assumption is settled, and a broken one goes back to the design before phase 2
2. **Phase: Cards wait** -- the hold, its registration, the owners of a start and of a commit, and the rule in `vrfnet.Listen`. It starts after `plan/release/fixes/spec-listeners-open-on-a-waiting-card.md` has landed
   - Verify: AC-4, AC-5, AC-6, AC-9, AC-10, AC-11, AC-15, AC-24, AC-25, AC-26
3. **Phase: A card that arrives waits** -- the signal, the alarm, the arrival worker of the interface component
   - Verify: AC-8, AC-22, AC-23. The guide pages are complete

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Operator errors and doctor codes | The text of `doctor-firewall-reapply` is right for Linux |
| Rule: `ai/rules/goroutine-lifecycle.md` | No second worker beside the follower of the first spec |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Fail open | Each path on which a card goes on without a good pass: the hold off by mistake, an exempt kind that is a real card, a start that ends early, a member of a bond |
| A card that stays off for ever | R-2, R-6 |

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

None. The one open row of the spec before the split belongs to `plan/release/fixes/spec-firewall-follows-the-interface-name.md`.

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The kernel interface backend asks the hold, and the hold stands in the interface component | A hold in each caller, or inside the backend | The backend is the one place that no caller can go around. The component knows the names, and the firewall backend can reach it |
| The firewall hears that cards wait, and loads | The interface worker calls the firewall and waits for the answer | No lock of one part is held while the other works |
| SSH listens while its card is off | The firewall loads before SSH, or SSH waits for its address | Thomas's ruling on SSH stays, and the same rule ends the fault of the first second |

## Known Limitations
- A card that Linux switches on before Ze runs is open until the first load. The record says so, and Ze cannot change it.
- The rules of policy routing do not hold a card. They steer traffic, and their page explains why they do not wait at a start.
- When Ze restarts while the cards are on, a table on a list from a URL, DNS or IRR is out of the kernel for the moment between the two loads of the firewall, as today.
- Linux takes all the rules or none. So at a start, one rule that the kernel refuses keeps every card off that Ze would have switched on, and not one card alone. The start ends, and the operator needs the console, or a card that was on before Ze started.

## Checklist

### Goal Gates (MUST pass)
- [ ] Every open point is answered in the design, and a judge approved it
- [ ] AC-4, AC-5, AC-6, AC-8 to AC-11, AC-15, AC-22 to AC-26 demonstrated
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path <dir>/` for each package under "Subsystems changed", `./le test functional firewall` and `./le test integration iface`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
