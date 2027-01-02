# Spec: vpp-link-follows-the-cable

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P1 |
| Subsystem | vpp |
| Release reason | VPP is a supported data plane of the first release. On it, a pulled cable reads as up, and the routing protocols are never told that the cable is back |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-02 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

A router with `interface backend vpp` runs OSPF, RSVP-TE and a DHCPv6 client on `uplink`. The cable is pulled and put back.

Today:

1. The cable goes out. Ze announces `down` for `uplink`, and nothing for the VLAN `uplink.100`. `show interface` says `up` for both.
2. The cable comes back. Ze announces `down` for `uplink` again. It never announces `up`.

So OSPF and IS-IS open the interface again only with their rescan, up to 30 seconds later. RSVP-TE handles a second failure at the moment the link works again. The DHCPv6 client never hears that the link is back, so it does not check its lease. `show interface`, the metric `ze_interface_state` and the web page say `up` for a dead link. With `interface backend kernel` all of this works.

There are two causes, both in `internal/plugins/iface/vpp`:

- `detailsToInfo` takes the admin-up flag alone as the state. It does not read the link-up flag.
- `handleEvent` reads the flags of an event as the state. VPP sends what changed: a lost link gives flags 0, and a link that is back gives link-up without admin-up. Both read as down.

Two more faults exist today on the path that the repair uses, so this spec repairs them too:

- After repeated crashes, Ze says `down` and waits before it trusts VPP again. But each restart of VPP gives a new monitor, which does not know that Ze waits. It announces `up` in the middle of the wait.
- A reload of the backend holds the lock `backendsMu` and waits for the monitor to end. The monitor can wait for the same lock while it announces a link (`resolver.onLinkEvent`). Then both wait for ever. The worker that announces a late port can do the same.

The goal: on VPP, `up` means what it means on Linux. An interface is up when it is turned on and its link works. Ze says `down` once when the cable goes out and `up` once when it is back, for the port and for each VLAN on it.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/iface/README.md` - index of the interface pages
  → Constraint: settings of VPP alone live in the `ze_vpp` YANG module. This spec adds no setting
- [ ] `docs/architecture/iface/management.md` - carrier events, the resolver fan-out
  → Constraint: the event bus runs each subscriber on the goroutine of the emitter, and no subscriber does I/O there
  → Decision: pending work is one entry per subject and never a queue that drops. The state a link ended in is the one that arrives
- [ ] `docs/research/vpp-deployment-reference.md` - facts about VPP, and the decisions about a failure of VPP
  → Constraint: no interface of VPP goes down in Ze's model while a restart of VPP recovers (rows of 2026-11-23)
  → Constraint: after a withdrawal for repeated crashes the interfaces come up only when VPP stayed up for a wait (row of 2026-12-24)
- [ ] `docs/architecture/testing/runner-architecture.md` - the functional runner
  → Constraint: a fixture takes its waits from `WaitBudget` and `WaitAttempts`, never from a constant

**Key insights:**
- The flags of `sw_interface_event` are never a state. A fresh `sw_interface_details` is.
- One dump of all interfaces holds both flags of every port, VLAN and pipe end. A comparison of that list with what Ze announced finds the VLANs with no map of parents.
- GoVPP drops a notification when the channel of 64 is full (`vendor/go.fd.io/govpp/core/request_handler.go` `sendNotifications`). A comparison of the whole list also heals a dropped event about a link. It does not heal a dropped deletion.
- VRRP on VPP runs inside VPP, and router advertisements and DHCPv4 are refused on VPP. So none of the three shows this defect.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/iface/vpp/monitor.go` - one goroutine, `run`, takes link events, IPv6 duplicate events, the replay of addresses and the events of a VPP failure. `handleEvent` emits `up` for each event with admin-up, also when nothing changed, and `down` for each one without it. It reads VPP only for a deletion
- [ ] `internal/plugins/iface/vpp/query.go` - `detailsToInfo` fills `State` and `AdminState` from the admin-up flag. `dumpAllRaw` reads every interface with one request
- [ ] `internal/plugins/iface/vpp/link_hold.go` - which links waited while no monitor ran (`drainWaitedBeforeMonitorLocked`)
- [ ] `internal/plugins/iface/vpp/channels.go` - each request has a channel of its own. A reply limit gives `iface.ErrBackendTimeout`, and a lost connection gives `iface.ErrBackendNotConnected`
- [ ] `internal/plugins/iface/vpp/kept.go` - a deletion by Ze clears the records of the index before the call returns (`forgetDeleted`)
- [ ] `internal/plugins/iface/vpp/delete.go` - `deleteAtIndexLocked` calls it, and then clears the addresses of the index
- [ ] `internal/plugins/iface/vpp/host_side.go` - `waitVLANAdminDown` waits for admin-up to go. It stays as it is
- [ ] `internal/plugins/iface/vpp/mtu.go` - `raiseStoppedLinkLocked` turns a port off and on for a larger MTU, and reads admin-up. It stays as it is
- [ ] `internal/plugins/iface/vpp/pipe_bvi.go` - carries admin-up of a pipe end over to its bridge interface. It stays as it is
- [ ] `internal/plugins/iface/vpp/pipe.go` - the parent of a pipe goes admin up when the pipe is made, and Ze never turns it off
- [ ] `internal/plugins/iface/vpp/bond.go` - does not read the state of the bond
- [ ] `internal/plugins/iface/netlink/monitor_linux.go` - `handleLinkUpdate` sends `up` or `down` for the port and for each VLAN, because Linux reports each
- [ ] `internal/test/vppstub/vppstub_interfaces.go` - `sw_interface_set_flags` sets both flags and sends both, also when nothing changed. There is no cable. A VLAN copies nothing from its port. A creation sends no event
- [ ] `internal/component/vpp/lifecycle.go` - `restartLoop` announces `vpp/withdrawn` after repeated crashes. The VPP that starts next gives `vpp/reconnected` at once, and `vpp/recovered` only after the wait (`waitActiveOrStability`). The first restart after a crash has no pause before it (`backoff`)
- [ ] `internal/component/iface/config_apply.go` - `reconcileOnVPPEvent` answers `vpp/reconnected` with a new backend, a new monitor and a full apply
- [ ] `internal/component/iface/backend.go` - `LoadBackend` and `CloseBackend` hold `backendsMu` while the old backend closes, and its close joins the monitor
- [ ] `internal/component/iface/resolve.go` - `onLinkEvent` runs on the goroutine that announces a link, and takes `backendsMu` for the name and the generation of the active backend

**Behavior to preserve:**
- The names of the events and their JSON (`name`, `unit`, `index`)
- `AdminState`, and every read of admin-up in the apply path
- When `LinkHold` keeps a link down, and when it raises it
- A new link that waits for the firewall is silent, and one that Ze cannot raise is announced down once
- The deletion of an interface: its addresses go first, then one `down`. A deletion by Ze itself announces nothing
- `vpp/withdrawn` announces every address removed and every interface down. `vpp/recovered` announces every interface that is up, and its addresses

**Behavior to change:**
- `State` of an interface on VPP
- When `up` and `down` are announced: once for each change of the real state, for VLANs too
- An interface that was never up is no longer announced down. Today a new interface is announced down at its creation, but only when no firewall runs on VPP
- After repeated crashes, no `up` comes before the wait is over
- A link that was announced up, and now waits for its firewall rules again, is announced down when its link goes. Today nothing is announced. A refusal after that announces nothing more. Today it always announces `down`
- A link that waits again for its rules, and is still up in VPP, gets no `down` when the rules are refused, because it still carries traffic. `docs/guide/vpp.md` says that a refusal publishes `interface/down` for the waiting links
- A recovery that VPP does not answer at first is read again, with its addresses

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| VPP interface monitor | `internal/plugins/iface/vpp/monitor.go` `monitor` | turns VPP events into `up` and `down` | extends: an event asks for a look, and the look announces |
| Worker for duplicate addresses | `internal/plugins/iface/vpp/dad.go` `runDuplicateRemoval` | does slow VPP requests away from the event goroutine, and is joined by `stop` | extends the pattern: the look gets one worker of the same kind |
| Record of raised interfaces | `internal/plugins/iface/vpp/monitor.go` `seenUp`, `seenUpMu`, `shouldSuppressDown` | remembers what was admin up, so that a new interface is not announced down | replaces: the record of what Ze announced up answers the same question for every interface |
| One pending wake | `internal/plugins/iface/vpp/monitor.go` `signalWake` | a slot of one, so many requests become one pass | extends: the look gets a slot of its own, of the same kind |
| Carrier queue | `docs/architecture/iface/management.md`, "Carrier events are queued per interface, never dropped" | the consumers act on the state a link ended in | does not apply: it is on the side of the consumers. The look gives the same guarantee on the side of VPP |
| Listing each second | `internal/component/iface/rate.go` with `ListInterfaces` | reads all interfaces and their addresses for rates and metrics | does not apply: it emits no event, and the monitor must not wait for it |
| Parents of VLANs | `internal/plugins/iface/vpp/link_hold.go` `recordVLANParent` | says which port a waiting VLAN needs | does not apply: the list of VPP already gives each VLAN its link state |
| Link hold | `internal/component/vpp/link_hold.go` `LinkHold` | keeps a link down until its rules are there, and tells the monitor which `down` to keep back (`ShouldSuppressDown`) | extends the first part: nothing changes there. Replaces the second: a new link that waits was never announced up, so the record alone keeps its `down` back. `ShouldSuppressDown` has no other caller and goes |
| Published state of the recovery | `internal/component/vpp/doctor_recovery.go` `recoveryDoctorStatus`, `setRecoveryDoctorStatus`, `clearRecoveryDoctorStatus` | says for the whole process if VPP is withdrawn. `ze doctor` reads it. It is written before `vpp/withdrawn` is announced, and cleared when the manager of VPP ends | extends: one exported function answers if VPP is withdrawn, from this state. The monitor asks it and keeps no copy |
| Indexes that changed during a read | `internal/component/vpp/link_hold.go` `LinkHold.TakeTicket`, `mutSeq` | the firewall skips an index that was created or deleted after it took its list | does not apply: where the interface backend creates or deletes an interface, it also clears the record of the monitor, under the lock that the look takes to announce. PPPoE tells `LinkHold` alone (`internal/component/l2tp/pppoe/dataplane/vpp/factory.go`, `session.go`), and its deletions reach the monitor as events, like a deletion from outside |
| Requests tied to one connection | `internal/plugins/iface/vpp/apply_view.go` `commitChannel.allow`, with `channels.go` `channelSet.sendDump` | a commit refuses to send on another connection than its own | extends: the monitor ties its reads to its connection in the same way |
| Active backend of the interface component | `internal/component/iface/backend.go` `activeBackend`, `activeBackendName`, `activeBackendGeneration` | three variables behind `backendsMu` | replaces: one value holds all three, and the subscribers of interface events read it without the lock |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "Blackholing during the restart is accepted." | agrees | After a restart Ze does not announce down for a port whose link is not back yet. It announces down only for an interface that this monitor announced up or found up when it started, and the old monitor cannot read the new VPP (AC-19) |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "The VPP loss itself triggers no withdrawal" | agrees | A read that fails announces nothing |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "the VPP-backed interfaces come up in Ze's model only when VPP has stayed up for a wait" | agrees | Ze announces no `up` for the whole wait, also from a monitor that starts during it. Today that monitor announces `up` as soon as VPP answers, so the code breaks this row now (AC-17, AC-18). Three things stay as they are today, and "Known Limitations" names them: `show interface` and the metric read `up` during the wait, Ze announces an address when it puts it on, and OSPF and IS-IS open an interface every 30 seconds without a look at its link |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "the same pidfd-proven process answering over the API with the data Ze configured is the sign it is alive" | agrees | After an adoption Ze looks once, and announces only what differs |
| docs/research/vpp-deployment-reference.md | Facts | research of 2027-01-02 | "In `sw_interface_details` of VPP v26.06 the admin-up flag is that of the interface itself. The link-up flag is that of the hardware interface under it, for a sub-interface and the end of a pipe too. Setting the hardware interface admin down clears its link-up flag." | agrees | The list alone gives the state of a VLAN, so the design keeps no map of parents |
| docs/research/vpp-deployment-reference.md | Facts | research of 2027-01-02 | "In VPP v26.06 the node `vnet_interface_output_node` drops a packet for an interface whose link-up flag is not set. Tunnels that send through `tunnel-output` were not read, and their link-up flag follows admin up." | agrees | So a port that is on and has no link carries nothing, and up needs both flags. A tunnel has both whenever it is on |
| docs/research/vpp-deployment-reference.md | Facts | research of 2027-01-02 | "In VPP v26.06 the link-up flag of a DPDK port is the state of its PHY, read when the port goes admin up and then every 3 seconds. That of a bond needs admin up and at least one active member. That of a loopback, a tunnel, a WireGuard interface, a pipe, an AF_PACKET port and a TAP follows admin up." | agrees | No kind needs an exception. A cable that is out for less than one poll is not seen by VPP either |
| docs/research/vpp-deployment-reference.md | Facts | research of 2027-01-02 | "When only the link of a port changes, VPP v26.06 sends `sw_interface_event` for the index of the port, and for no sub-interface or pipe end over it. The flags of the event say what changed, and not what the state is: 0 when the link is lost, and link-up without admin-up when it is back." | agrees | Ze takes no state from an event |
| docs/research/vpp-deployment-reference.md | Facts | research of 2027-01-02 | "VPP v26.06 joins the changes of one interface that fall in one batch into one event, so a link that goes up and down at once can give an event that reads as up." | agrees | The read after the event gives the state that counts |
| docs/research/vpp-deployment-reference.md | Facts | `internal/plugins/iface/vpp` | "VPP v26.06 sends `sw_interface_event` without the admin-up flag and with `deleted` false when an interface is created." | agrees | The stub sends this event too, and Ze announces nothing for it |
| docs/architecture/iface/management.md | Carrier events are queued per interface, never dropped | `internal/component/iface` | "The queue holds ONE pending entry per subject" | agrees | One pending look for the whole list is the same idea |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "Ze refuses to run VPP unmanaged." | agrees | How VPP is run does not change |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "Ze knows how to manage and restart an external VPP" | agrees | How VPP is restarted does not change |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "After a failure, when the VPP process is alive, forwarding continued" | agrees | The same monitor goes on with its record, and looks once after the adoption |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "When VPP could have crashed or stopped forwarding, Ze reflects it in its own model" | agrees | `vpp/withdrawn` still announces every interface down |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "One timer: the alive test and the loss declaration use the same time" | agrees | A look that gets no answer declares no loss |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "As soon as a loss is declared, Ze makes sure the process is terminal" | agrees | The look never acts on the process |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "Inside the single timer Ze reconnects to the same pidfd-proven process" | agrees | The look takes no part in the decision to adopt |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "systemd configuration: Ze cannot be sure that an OS update will not change the unit's settings" | agrees | No unit is read or changed |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "Two limits. The alive test and the loss declaration use the same time" | agrees | The look adds no limit |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery." | agrees | Inside the limits a look announces no down for a link that is not back yet |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "After a withdrawal Ze keeps retrying recovery with a growing backoff." | agrees | `vpp/recovered` brings the interfaces up, as today, when their link works |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "(proven via `/run/ze-vpp/start-record`)" | agrees | Which VPP runs is not touched |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "Ze's own VPP build is always shipped with Ze" | agrees | The build is not touched |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "Ze starts only its own VPP, the one installed with Ze." | agrees | The start is not touched |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "Every Ze patch is ported to VPP version 26" | agrees | VPP gets no patch. The facts are of v26.06 |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "Every appliance image carries Ze's VPP, test images included, by one path and with no setting that leaves it out." | agrees | No image changes |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "nFPM stays the tool that assembles the package" | agrees | No package changes |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "VPP is post-release. The first release ships the Linux kernel data plane" | agrees | The page says above its table that this row no longer holds. This work follows the decision of 2026-12-30 that replaced it |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "Ze starts VPP only in a way that it controls" | agrees | The start is not touched |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "Who starts VPP and which VPP runs are two questions." | agrees | Neither is touched |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "On a Linux server the `ze` program carries Ze's VPP and the hashes of its files" | agrees | The program is not touched |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "Without Ze's own VPP, Ze refuses to run the VPP backend." | agrees | The refusal is not touched |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "A DEB, an RPM and every other package carry the same single `ze` program" | agrees | No package changes |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "Ze does not work with a VPP that is not its own" | agrees | The look asks only the VPP that Ze is connected to |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "The time between two tries to start VPP doubles" | agrees | The look starts no VPP |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "Ze detects how to start VPP, and no configuration setting chooses it." | agrees | No setting is added |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "When a new Ze finds the VPP that an older Ze release started" | agrees | An upgrade is not touched |
| docs/research/vpp-deployment-reference.md | Design decisions | `internal/plugins/iface/vpp` | "Every appliance image carries Ze's VPP unless its appliance.json says" | agrees | No image changes |
| docs/features/interfaces.md | Design decisions | `internal/plugins/iface/vpp` | "`ze init` claims every discovered device by default" | agrees | `ze init` is not touched |
| docs/features/interfaces.md | Design decisions | `internal/plugins/iface/vpp` | "takes only an explicit answer" | agrees | `ze init` is not touched |
| docs/features/interfaces.md | Design decisions | `internal/plugins/iface/vpp` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative" | agrees | No command is added |
| docs/architecture/iface/logical-name-resolution.md | Design decisions | `internal/plugins/iface/vpp` | "The factory MAC address identifies a network card, and a name never does" | agrees | How a card is found does not change |
| docs/architecture/iface/logical-name-resolution.md | Design decisions | `internal/plugins/iface/vpp` | "A protocol names an interface that the configuration declares" | agrees | The events keep the names of the configuration |
| docs/architecture/testing/interop.md | Design decisions | `internal/plugins/iface/vpp` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | The new test is a Go test beside the bond test and adds no suite |
| docs/architecture/testing/interop.md | Design decisions | `internal/plugins/iface/vpp` | "End the historical 4.2 api-flow comparison" | agrees | No ExaBGP comparison changes |
| docs/architecture/testing/interop.md | Design decisions | `internal/plugins/iface/vpp` | "Repair the scoped VPN helper startup race" | agrees | No VPN test changes |
| docs/architecture/vpp-direct-start.md | Design decisions | `internal/test/vppstub` | "Ze starts VPP directly from the bytes in the ze binary." | agrees | The start is not touched |
| docs/architecture/vpp-direct-start.md | Design decisions | `internal/test/vppstub` | "A preloaded wrapper answers the file calls" | agrees | The wrapper is not touched |
| docs/architecture/vpp-direct-start.md | Design decisions | `internal/test/vppstub` | "A build of Ze without VPP needs no C compiler" | agrees | The build is not touched |
| docs/architecture/vpp-direct-start.md | Design decisions | `internal/test/vppstub` | "VPP stops when Ze stops, with systemd too." | agrees | Starting and stopping VPP is not touched |
| docs/architecture/vpp-direct-start.md | Design decisions | `internal/test/vppstub` | "One program is on the disk, `ze`." | agrees | No program is added |
| standards/rfc/short/rfc9915.md | Compliance Checklist | `internal/plugins/iface/dhcp`, which hears the events | "[RFC9915-18.2.12-2] [MUST] If the client has any valid delegated prefixes obtained from the DHCP server, the client MUST initiate a Rebind/Reply message exchange as described in Section 18.2.5, with the exception that the retransmission parameters should be set as for the Confirm message (see Section 18.2.3). (§18.2.12)" | agrees | The client does this after a down and an up. On VPP it gets the up with this work |
| docs/architecture/api/process-protocol.md | Design decisions | `internal/plugins/iface/vpp` | "Every engine operation names the message it carries or" | agrees | No engine operation is added |
| docs/architecture/api/process-protocol.md | Design decisions | `internal/plugins/iface/vpp` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | The bus is not changed, and the worker emits each event once |
| docs/architecture/api/process-protocol.md | Design decisions | `internal/plugins/iface/vpp` | "a plugin that only an optional dependency edge loads" | agrees | No dependency changes |
| docs/architecture/api/process-protocol.md | Design decisions | `internal/plugins/iface/vpp` | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No permission changes |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Nothing that is refused on VPP today becomes accepted |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | No verdict on a configuration changes |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | The firewall is not touched |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "Every data-plane selector names the plane it programs" | agrees | No selector changes. Both planes now mean the same by up |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | BGP policy is not touched |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | BGP policy is not touched |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "are BGP engine steps compiled into `policychain.Chain`" | agrees | BGP policy is not touched |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "Within an export chain, explicit next-hop sets" | agrees | BGP policy is not touched |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | BGP policy is not touched |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | BGP policy is not touched |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "is published through one queryable implied-filter seam" | agrees | BGP policy is not touched |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "Ze always starts. The configuration of one service never makes" | agrees | A port without a cable never stops the start |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "Traffic that the configuration sends through a tunnel goes through the tunnel, or Ze drops it." | agrees | No route and no rule changes, and VPP itself drops what leaves over a dead link |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "is superseded for the start: ze starts, that feature stays off" | agrees | The start is not touched |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | The start is not touched |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "Each plugin registers its own implied entry in" | agrees | No registration changes |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "ze keeps only the management plane running" | agrees | The start is not touched |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "Keep existing plugin failure handling." | agrees | It is kept |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "reaches the peers without the reactor lock" | agrees | The BGP reactor is not touched |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "The two reactor commands that write to a peer's session under the reactor lock" | agrees | The BGP reactor is not touched |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "An incomplete BGP peer definition, an undecodable peer family" | agrees | BGP peers are not touched |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "An accepted configuration commit retries every BGP neighbour" | agrees | BGP peers are not touched |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | No configuration changes |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "Table-0 MPLS ingress pushes flow through" | agrees | No label route changes |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | No permission changes |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "A BGP prefix-list entry may name an address group" | agrees | BGP policy is not touched |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | BGP peers are not touched |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "Ze never starts with a policy route" | agrees | Policy routing is refused on VPP |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path" | agrees | The start is not touched |
| docs/architecture/core-design.md | Design decisions | `internal/plugins/iface/vpp` | "By default a long-lived stale route is to be withheld" | agrees | BGP routes are not touched |
| docs/architecture/iface/management.md | The resolver fan-out discards the oldest, never the newest | `internal/component/iface` | "It does no I/O either, for the same reason." | agrees | A link event now also waits for no reload, which is the same rule carried further |
| docs/architecture/vpp-host-tuning.md | Design decisions | `internal/component/vpp` | "When Ze does not believe the host has" | agrees | The start of VPP is not touched |
| docs/architecture/bgp/interface-event-reactions.md | Design decisions | `internal/component/iface` | "Ze excludes BGP route-flap dampening" | agrees | BGP gets no dampening, and the look holds no event back |
| docs/architecture/bgp/interface-event-reactions.md | Design decisions | `internal/component/iface` | "Interface and neighbor change re-advertisement" | agrees | No delay is added to what BGP does when an address goes |
| docs/architecture/bgp/interface-event-reactions.md | Design decisions | `internal/component/iface` | "The unit of an interface or neighbor" | agrees | What BGP sends again does not change |
| docs/architecture/bgp/interface-event-reactions.md | Design decisions | `internal/component/iface` | "A peer's link scope is published by" | agrees | The address tables that BGP reads do not change |
| docs/architecture/bgp/interface-event-reactions.md | Design decisions | `internal/component/iface` | "A commit that removes an address BGP" | agrees | No commit is judged in another way |
| docs/architecture/bgp/interface-event-reactions.md | Design decisions | `internal/component/iface` | "The loss of its local address does" | agrees | Only an address that an interface borrows goes with the cable, as on Linux. BGP then does what this row says |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "The pipe wins: a command path names" | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "A pipe operation works on the answer of the command before it." | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "When BGP graceful restart is enabled," | agrees | BGP restart is not touched |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "In `\| text` and `\| table` output," | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "`show bgp peer` and `show bgp family`" | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "Interface admin state (`up`/`down`)," | agrees | No command is added. Ze only reads the state |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "The shell commands `ze interface up`," | agrees | The shell commands are not touched |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "Each operational subject owns one rich," | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "`\| status` and `\| summary` are standard" | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "Human rendering (`\| text` and `\| table`)" | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "Identity-keyed maps no longer exist" | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "`peer` vs `address` field names across" | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "Uniform route payload shape and pipe" | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "Every command that has `\| limit` keys" | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "When the one word typed after a command" | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "A word left over after a command's" | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "Every command declares, for each of" | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "On `show bgp` and `show bgp rib`, whose" | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "Before the first release Ze owes no" | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "A command may not register a view (a" | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "A configured object whose name is the" | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "The one word typed after `show bgp rib`" | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "`\| limit` is pre-processing: it narrows" | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "The BGP peers are their own subject," | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "`show bgp peer` answers the peer rows" | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "`show bgp \| summary` answers the BGP" | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "In `\| text` and `\| table`, the state" | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "A transition row of `show bgp peer \| history`" | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "Every operational JSON key and every" | agrees | No key changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "On `show bgp peer`, the default key" | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "Thomas said (voice-transcribed) “we" | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "On `show bgp peer`, `\| limit asn 65001`" | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "On `show bgp peer`, `name` selects" | agrees | No command changes |
| docs/architecture/api/commands.md | Design decisions | `internal/component/iface` | "A named commit holds announcements" | agrees | BGP commits are not touched |
| docs/architecture/cli/command-namespacing.md | Design decisions | `internal/component/iface` | "The token-position rule for operational" | agrees | No command changes |
| docs/architecture/cli/command-namespacing.md | Design decisions | `internal/component/iface` | "The BGP Egress Peer Engineering and" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "we should use/store the hash of the" | agrees | No YANG changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "A fresh download generates the built-in" | agrees | No YANG changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "The interactive CLI and config editor" | agrees | The editor is not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "The settings a client gives feature" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "BGP BFD leaves (`strict`, `hold-down`," | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "BFD client grammar across BGP, OSPFv2/OSPFv3," | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "A session editor (SSH, attached console)" | agrees | The editor is not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "The adoption offer is by identity (account" | agrees | The editor is not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "Adopting requires the `config set`" | agrees | The editor is not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "Only the sessions of the same user" | agrees | The editor is not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "The config editor's session verbs are" | agrees | The editor is not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "The allow and deny source lists of" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "WireGuard, whose socket the kernel" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "`policy { address-group <name> }` is" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "Refuse the commit: a deny, drop or" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "One keyword, `none`, may stand alone" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "A deny, drop or reject rule whose own" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "The row above that begins "One keyword," | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "Every named definition a config references" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "An address group names each source" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "A list may name a defined empty group" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "Keep `address-group` with `cidr`, `port-group`" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "A nonempty group with no address of" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "The longest matching prefix wins across" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "Equal-length matches on both service" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "A management access change that would" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "Protect the entire `policy` root against" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "Investigate chained set lookups and" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "An address group has at most one membership" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "An address group `url` accepts HTTP" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "Use the group-level `invert yes` modifier" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "`invert yes` applies to `cidr`, `dns`," | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "The 2026-12-12 row above is narrowed" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "Add `policy { address-pair-group <name> { pair <id> { source <cidr\|host>; destination <cidr\|host>; } } }`" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "Add `external` as a 6th mutually exclusive" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "The two 2026-12-18 rows above are superseded" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "When the same YANG structure or type" | agrees | No YANG changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "Use `tcp-mss` for the fixed MSS in" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "Every service that contacts a configured" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "The source address of the row above" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "Ze has no built-in server. It contacts" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "An IPsec peer that Ze connects to follows" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "Completion lists the well-known public" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "On a service that binds its own listeners" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "The 2026-12-12 `policy` root protection" | agrees | No setting changes |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "The shared draft of the session editor" | agrees | The editor is not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "Pending changes carry no numbers: a" | agrees | The editor is not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "When Ze cannot tell what the operator" | agrees | The editor is not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "An entry renamed, saved, and renamed" | agrees | The editor is not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "When you delete an entry in which a" | agrees | The editor is not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "`discard saved all` clears a shared" | agrees | The editor is not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "`discard force <path>` confirms a discard" | agrees | The editor is not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "Resuming a session that clashes with" | agrees | The editor is not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | `internal/component/iface` | "`commit monitored <seconds>` exchanges" | agrees | The editor is not touched |
| docs/architecture/plugin/plugin-system.md | Design decisions | `internal/component/iface` | "With no daemon running, a command that" | agrees | No declaration changes |
| docs/architecture/plugin/plugin-system.md | Design decisions | `internal/component/iface` | "Every Ze routing plugin (`bgp`, `bgp-rib`," | agrees | No process is added |
| docs/architecture/diagnostics/production-diagnostics.md | Design decisions | `internal/component/iface` | "Proactive dataplane drift sweep interval" | agrees | The drift checks are not touched |
| docs/architecture/diagnostics/production-diagnostics.md | Design decisions | `internal/component/iface` | "`fib-kernel` `AF_MPLS` and `fib-vpp`" | agrees | The drift checks are not touched |
| docs/architecture/diagnostics/production-diagnostics.md | Design decisions | `internal/component/iface` | "Dataplane drift checks use one subsystem" | agrees | The drift checks are not touched |
| docs/architecture/diagnostics/production-diagnostics.md | Design decisions | `internal/component/iface` | "Drift is checked periodically, and" | agrees | The drift checks are not touched |
| docs/architecture/fleet-config.md | Design decisions | `internal/component/iface` | "A reload that changes the certificate" | agrees | The fleet is not touched |
| docs/architecture/fleet-config.md | Design decisions | `internal/component/iface` | "Thomas chose “Allow first provisioning" | agrees | The fleet is not touched |
| docs/plugin-development/metrics.md | Design decisions | `internal/component/iface` | "An object that exists has every metric" | agrees | No series comes or goes. Only the value of the link state changes |
| docs/plugin-development/metrics.md | Design decisions | `internal/component/iface` | "Every metric of Ze's own has one form:" | agrees | No metric gets another name or label |
| docs/plugin-development/metrics.md | Design decisions | `internal/component/iface` | "The Netdata-compatible metrics keep" | agrees | They keep their names and labels |
| docs/plugin-development/metrics.md | Design decisions | `internal/component/iface` | "The first row above is narrowed for" | agrees | No feature state changes |
| docs/plugin-development/metrics.md | Design decisions | `internal/component/iface` | "The name from the configuration says" | agrees | BGP metrics are not touched |
| docs/plugin-development/metrics.md | Design decisions | `internal/component/iface` | "A label holds only values that Ze or" | agrees | No label is added |
| docs/plugin-development/metrics.md | Design decisions | `internal/component/iface` | "Ze publishes no value "per second"" | agrees | No rate is added |
| docs/architecture/provisioning/image-server.md | Design decisions | `internal/component/iface` | "An enabled image server names the interfaces" | agrees | The image server is not touched |
| docs/architecture/update-building.md | Design decisions | `internal/component/iface` | "Gate draft-simpson 0x0800 FlowSpec" | agrees | BGP updates are not touched |
| docs/architecture/update-building.md | Design decisions | `internal/component/iface` | "A condition-flip rebuild of a direct" | agrees | BGP updates are not touched |
| docs/architecture/update-building.md | Design decisions | `internal/component/iface` | "Preserve LLGR_STALE on every further" | agrees | BGP updates are not touched |
| docs/architecture/update-building.md | Design decisions | `internal/component/iface` | "Toward an IBGP neighbour without LLGR" | agrees | BGP updates are not touched |
| docs/architecture/config/transaction-protocol.md | Design decisions | `internal/component/iface` | "A commit or a reload that fails leaves" | agrees | A port without a cable fails no commit, and the undo of a commit does not change |
| docs/architecture/config/transaction-protocol.md | Design decisions | `internal/component/iface` | "Plugins apply a configuration change" | agrees | The order of the plugins does not change |
| docs/architecture/config/syntax.md | Design decisions | `internal/component/iface` | "The short form at the edge of the tree" | agrees | The text of the configuration is not touched |
| docs/architecture/config/syntax.md | Design decisions | `internal/component/iface` | "A list the printer groups into one" | agrees | The text of the configuration is not touched |
| docs/architecture/config/syntax.md | Design decisions | `internal/component/iface` | "A validation hint whose line is the" | agrees | The text of the configuration is not touched |
| docs/architecture/config/syntax.md | Design decisions | `internal/component/iface` | "A deactivated list entry never shares" | agrees | The text of the configuration is not touched |
| docs/architecture/config/syntax.md | Design decisions | `internal/component/iface` | "`ze config edit -f` refuses a config" | agrees | The editor is not touched |
| docs/architecture/config/syntax.md | Design decisions | `internal/component/iface` | "`connection md5` of a BGP peer, a group" | agrees | BGP peers are not touched |
| docs/architecture/config/syntax.md | Design decisions | `internal/component/iface` | "A BGP configuration where the address" | agrees | BGP peers are not touched |
| docs/architecture/config/syntax.md | Design decisions | `internal/component/iface` | "A duplicate watchdog route, or a watchdog" | agrees | BGP routes are not touched |
| docs/architecture/policyroute/policy-routing.md | Design decisions | `internal/component/iface` | "Every `policy route` rule must declare" | agrees | Policy routes are not touched |
| docs/architecture/policyroute/policy-routing.md | Design decisions | `internal/component/iface` | "Thomas: "then remove order from policy" | agrees | Policy routes are not touched |
| docs/architecture/l2tp/bng-5-pppoe.md | Design decisions | `internal/component/vpp` | "D-1, a VPP API loss with the process" | agrees | The look takes no part in ending a VPP |
| docs/architecture/l2tp/bng-5-pppoe.md | Design decisions | `internal/component/vpp` | "When Ze adopts the VPP, retained owners" | agrees | The look reads over the new connection only after the adoption, which proved the process |
| docs/architecture/l2tp/bng-5-pppoe.md | Design decisions | `internal/component/vpp` | "Adoption happens only inside the single VPP loss timer:" | agrees | The page says above its table that this row no longer holds |
| docs/architecture/l2tp/bng-5-pppoe.md | Design decisions | `internal/component/vpp` | "D-1 (a VPP API loss with the process" | agrees | The monitor goes on over the connection of the adopted process. After a restart it is replaced |
| docs/architecture/l2tp/bng-5-pppoe.md | Design decisions | `internal/component/vpp` | "E-1 (unknown-outcome PPPoE session" | agrees | PPPoE sessions are not touched |
| docs/architecture/l2tp/bng-5-pppoe.md | Design decisions | `internal/component/vpp` | "C-1 (configured subscriber rate for" | agrees | Subscriber rates are not touched |
| docs/architecture/ike/ipsec-7-ikev2-engine.md | Design decisions | `internal/component/vpp` | "The IPsec engine (the `ike` plugin)" | agrees | The IPsec engine is not touched |
| docs/architecture/ike/ipsec-7-ikev2-engine.md | Design decisions | `internal/component/vpp` | "The traffic of a configured tunnel" | agrees | No rule of IPsec changes |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `sw_interface_event` of VPP over the binary API, into the notification channel of the monitor

### Transformation Path
1. The event goroutine takes the event. A deletion is handled as today. Every other event only asks for a look, in a slot of one.
2. The look worker reads the whole interface list with one `sw_interface_dump`, only over the connection of this monitor. It holds no lock while it waits for VPP.
3. Under `publicationMu` it compares each interface with the record of what Ze announced up, emits what differs, and updates the record.
4. The event bus gives `up` and `down` to the resolver, the protocols and the external plugins, as today.
5. `show interface`, the metrics and the web page read `State` of `detailsToInfo`, which uses the same test for up.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| VPP to Ze | binary API, `sw_interface_event` and `sw_interface_details` | No |
| Engine to plugin | `interface/up` and `interface/down`, JSON unchanged | No |

### Changed-Wire Census

No format changes. The JSON of `interface/up` and `interface/down` keeps its fields and its writer. Only the moments change.

**Search evidence:** `ifaceevents.EventUp`, `ifaceevents.EventDown`, `.State` and `LinkStateUp` in `internal`, `cmd` and `pkg`, tests left out. Positive control: `internal/component/iface/link_queue.go` `subscribeLinkEvents` subscribes to both events, and `internal/plugins/iface/netlink/monitor_linux.go` writes both.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `interface/up`, `interface/down` JSON | writer | `internal/plugins/iface/vpp/monitor.go` `stateEventPayload`, `emit` | marshals `name`, `unit`, `index` | fields preserved |
| `interface/up`, `interface/down` JSON | writer | `internal/plugins/iface/netlink/monitor_linux.go` `handleLinkUpdate` | the same three fields | not touched |
| `interface/up`, `interface/down` JSON | reader | `internal/component/iface/resolve.go` `decodeLinkEvent`, and the other files of "What each consumer does", below | each decodes `name`, and the resolver `index` too | not touched |
| `interface/up`, `interface/down` JSON | reader | external plugins that subscribe to the namespace `interface`, such as `internal/test/fixture/vpp_fixture_firewall_wait.go` `vppFWIfaceObserver` | decodes `name` and `index` | not touched |

### Integration Points
- `internal/component/vpp/link_hold_release.go` `RegisterTerminalDownListener` - still tells the monitor that Ze cannot raise a link. `LinkHold` is asked about no other `up` or `down`
- `internal/component/vpp/doctor_recovery.go` `recoveryDoctorStatus` - asked under `publicationMu`, before a look announces anything
- `internal/plugins/iface/vpp/monitor.go` `publicationMu` - already orders addresses, deletions and the terminal down. The record of announced links comes under it
- `internal/plugins/iface/vpp/monitor.go` `renewAdopted` - gives the monitor its new connection, and asks for a look when the new subscription is ready
- `internal/component/iface/resolve.go` `onLinkEvent` - reads the active backend without `backendsMu`, so the monitor never waits for a reload

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | VPP, monitor, event bus, as today |
| No unintended coupling (components stay isolated) | Yes | The VPP backend asks the VPP component one question more, beside `LinkHold`. No consumer learns that VPP exists |
| No duplicated functionality (extends existing, does not recreate) | Yes | One test for up, used by the list and by the look. One state says withdrawn. `seenUp` and `ShouldSuppressDown` go |
| Zero-copy preserved where applicable (refs, not copies) | N-A | No packet path. A look copies the list once, as the listing does each second |
| Registration over hardcoding, outbound | Yes | Nothing is registered or listed |
| Registration over hardcoding, inbound | Yes | No list learns a name. The new flag of the stub is in the flag set of the stub |

## The design

### When an interface is up

An interface on VPP is up when a fresh `sw_interface_details` has both flags, admin-up and link-up. One function says so. `detailsToInfo`, the look, `collectMissedUpsLocked` and `publishRecovered` call it. `AdminState` stays the admin-up flag alone.

### The look

| Question | Answer |
|----------|--------|
| Who reads | One worker of the monitor, which `startMonitor` starts and `stop` joins. The event goroutine never waits for it |
| When | After each event that is not a deletion, and after an adoption. The request is a slot of one, and it is a slot of its own: a look that has not started covers every event before it, and an event during a look causes one more |
| What it reads | One dump of all interfaces. When VPP has a pipe, also the list of pipes, as `ListInterfaces` does. It finds out which indexes to skip before it takes `publicationMu` |
| From which VPP | Only over the connection on which this monitor asked for events. An adoption gives the monitor its new connection. On any other connection the read is refused before it is sent, and counts as "no connection" |
| What it announces | `up` for an interface that is up and that the record does not hold as up. `down` for an interface that is in the list, is not up, and that the record holds as up. Nothing for the rest |
| What it skips | The three kinds that `ListInterfaces` hides (the parent of a pipe, an unused pipe end, the pipe under a private bridge interface), and an index that was created or deleted while the read ran |
| An index that the list does not hold | The look says nothing about it. Ze deletes in VPP first and clears its records later, and the event of a deletion from outside can still wait. So the path of the deletion announces it, with the addresses first |
| While VPP is withdrawn | The look announces nothing |
| The name | The name of the configuration, and the name VPP has for an interface that Ze does not know, as `publishRecovered` does |

### What the monitor remembers

One record: for each index, what Ze announced last, up or down. An index with no entry is one for which Ze announced nothing yet. The record is guarded by `publicationMu`. It replaces `seenUp` and its lock.

| What happens | The record |
|--------------|---------|
| The monitor starts | Holds as up each interface that is up in the first list. Nothing is announced for them, as today. The links that waited while no monitor ran are announced up when they are up, as today |
| The monitor starts while VPP is withdrawn | Empty. Nothing is announced, also not for the links that waited. Ze already said `down` for each interface that the monitor of that moment knew. "Known Limitations" says when there was none |
| `up` or `down` is announced | Holds it |
| Ze cannot raise a link (`handleTerminalDown`) | With no entry, `down` is announced, as today. With an entry, nothing is announced, because a look already said what is true |
| Ze deletes an interface, or VPP reports a deletion, or VPP gave the index to another interface | The entry goes. A read that runs at that moment skips the index. The new interface has events of its own |
| `vpp/withdrawn` | Every known interface is announced down, as today, and held as down |
| `vpp/recovered` | Emptied. The worker reads the list and the addresses, and announces each interface that is up and its addresses, as today |
| VPP restarts | The backend is replaced, and the new monitor starts with the list of the new VPP |

### While VPP is withdrawn

After repeated crashes Ze announces `vpp/withdrawn`, starts VPP again, and waits until VPP stayed up for some time. The start gives a new monitor, and the wait comes after it. So the monitor cannot be the one that remembers the withdrawal.

The VPP component already publishes it, for `ze doctor`. It writes it before it announces `vpp/withdrawn`. This spec lets the monitor ask for it. Two rules make the answer safe:

1. The published state says "not withdrawn" before `vpp/recovered` is announced. Today it is the other way round, and a monitor that starts between the two would stay silent for ever.
2. A monitor subscribes to the events first, and asks then. So it misses neither a withdrawal nor a recovery.

A manager of VPP that ends clears the state, as today. So no monitor waits for a recovery that nobody announces.

`handleTerminalDown` asks too, and announces nothing while VPP is withdrawn. Ze said `down` for the link at the withdrawal, when a monitor ran then and knew the link. In the other cases the link stays silent until `vpp/recovered`, and "Known Limitations" names them.

The worker handles both `vpp/withdrawn` and `vpp/recovered`, in the order in which they came. A new withdrawal takes away a recovery that still waits, so never more than two wait. A withdrawal can now wait behind a read that VPP does not answer, for one reply limit. The monitor can be replaced in that time, and the new one stays silent. So a withdrawal that still waits is announced before the old monitor ends.

### A link that waits for its firewall rules

The look does not ask `LinkHold`. A new link that waits was never announced up, so the look has no `down` to announce for it. That is the silence that Ze has today.

Ze raises a link, and VPP does it but answers too late. Ze still counts the link as waiting. VPP sends its event, the look finds the link up, and announces `up`. The next try of Ze changes no flag in VPP, and VPP sends no event for it. So this look is the only chance, and a gate on waiting links would lose the `up` for ever.

A link can also wait again after it was up, when Ze turns a port off and on for a larger MTU and its firewall rules are gone. Its traffic stops, so `down` is announced, and `up` when it is raised.

### The lock of the active backend

A reload holds `backendsMu` until the old backend has closed, and the close joins the monitor and the worker for late ports (`stopLatePortWorker`). Either one can be in the middle of an announcement, and the subscribers run inside it. So no subscriber of an interface event may wait for `backendsMu`. Two do today:

| Subscriber | Event | What it needs |
|------------|-------|---------------|
| `resolver.onLinkEvent` in `internal/component/iface/resolve.go` | `created`, `up`, `down` | the name and the generation of the active backend |
| the subscriber of `EventCreated` in `internal/component/iface/register.go` | `created`, which `emitLatePortCreated` sends for a late port | the active backend itself, for `TakeAppearedPort` |

The backend, its name and its generation become one value. A reload replaces it as a whole while it holds the lock, and these two read it without the lock. It replaces the three variables, so there is no second copy. During the reload both still read the old backend, which is the one that announces. That is also the backend that knows which late port appeared. The apply that the port asks for runs after the reload, on the new one.

**Search evidence:** every `Subscribe` on `ifaceevents.Namespace` in `internal`, `cmd` and `pkg`, tests left out. The handlers of the events that a backend sends (`created`, `up`, `down`, and the addresses) were read, and compared with every call of `GetBackend`, `ActiveBackendName`, `RequireActiveBackend`, `EnsureBackend`, `captureActiveBackend`, `BackendReplyLimit` and `backendsMu`. Positive control: both rows above. The others wake a worker, put an entry in a queue, or take a lock that is held for work in memory only.

### When the read fails

Ze announces nothing and keeps the record. It never takes a failed read for down.

| Failure | What follows |
|---------|--------------|
| VPP did not answer inside the reply limit (`iface.ErrBackendTimeout`) | The worker looks again at once. VPP was silent for one whole reply limit before each new try, so this is no busy loop and needs no timer. GoVPP gives a read that waits when VPP crashes this same error. The next try then finds another connection or none, and is refused |
| No connection (`iface.ErrBackendNotConnected`), also because it is not the connection of this monitor, or any other error | The worker waits for the next request. `vpp/adopted` makes one. A VPP that restarted gets a new monitor |
| The read after `vpp/recovered` fails | The recovery stays owed. The worker reads the list and the addresses again, by the two rules above, until it announced both. Today the addresses are already cleared at that moment, and never come back |

The first failure after a good read is logged at warning with the code `doctor-vpp-monitor-emit` that the monitor uses today. The ones that follow are not.

### Bursts and order

- Down and up again before a look reads: the state did not change, and Ze says nothing. VPP itself reads the link of a DPDK port every 3 seconds, so a shorter loss is often not seen at all.
- Down, up, down: the last event asks for a look that reads after it. So the last thing Ze announces is the state in which the link stays.
- For one interface the announcements are in the order in which they were decided, because each one is decided and emitted under `publicationMu`.
- Between two interfaces there is no promise of order. No consumer needs one.

### A port without a cable

Ze turns the port on, and there is no link. `show interface` says `down`, and `AdminState` is up. Ze announces nothing, because it never announced the port up. The first cable gives `up`. A port that VPP shows only later, after the start of Ze, behaves in the same way.

The reason for the silence is a restart of VPP. A DPDK port gets its link only some seconds after it is turned on again. Ze would otherwise announce `down` for every port while the restart recovers, and OSPF, IS-IS and RSVP-TE would drop what they hold. The decisions of 2026-11-23 forbid that.

The silence changes nothing for the protocols. OSPF and IS-IS open an enabled interface every 30 seconds without a look at its link, on Linux too (`RescanInterfaces`). The DHCPv6 client takes an `up` with no `down` before it as no change (`linkMoved`).

### A cable pulled while VPP restarts

The new monitor knows nothing of the old one, so it announces no `down` for a port whose link does not come back. To hand over the record does not help. The new VPP has new indexes, and no event says when a link had its time to come back. Ze would need a timer to tell a pulled cable from a port that is still starting. So this stays a known limitation, and "Known Limitations" says what an operator sees. After a withdrawal the case does not exist: everything was announced down, and only a port with a link is announced up.

### VLANs, pipe ends, and the cost

The list gives each VLAN its own admin-up flag and the link-up flag of its port. So the comparison finds every VLAN of a pulled port, and the design looks for no parent.

With 1,000 VLANs on `uplink`, a pulled cable costs one request with 1,001 answers, one pass over them, and 1,001 events. The listing that runs each second already sends that request and two more for each interface. At a boot, many events come while one look reads, and they cause one more look, not one each.

### What each consumer does

| Consumer | Today on VPP, cable out and in | After | Proof |
|----------|--------------------------------|-------|-------|
| `show interface`, web page, fleet counts, `ze_interface_state{about="link"}` | `up` all the time | `down`, then `up` | `TestInterfaceIsUpOnlyWithItsLink`, `test/vpp/vpp-link-follows-the-cable.ci` |
| IPv4 address that `lan0` borrows from `uplink` (`unnumbered`) | stays on `lan0` | goes with the link of `uplink`, and comes back | `test/vpp/vpp-link-follows-the-cable.ci` |
| External plugin that subscribes to `interface/up` and `interface/down` | down, down, and nothing for VLANs | down, up, for the port and each VLAN | `test/vpp/vpp-link-follows-the-cable.ci` |
| OSPFv2, OSPFv3, IS-IS | close at the first down, open again with the rescan after up to 30 seconds | open again with the `up` | `TestLookAnnouncesEachChangeOnce`, and the tests of the transports that exist (`TestOSPFTransportCloseOnLinkDown`, `TestOSPFTransportOpenOnLinkUp`, `TestISISTransportCloseOnLinkDown`, `TestISISTransportOpenOnLinkUp`) |
| RSVP-TE | handles a second failure when the cable is back | one failure for each interface that went down. It keeps 16 failures that wait and drops the rest (`linkDownCh`), so a port with many VLANs can lose some, as on Linux | `TestLookAnnouncesEachChangeOnce`, and `TestHandleLinkDownSendsPathErrAndTears`, which exists |
| DHCPv6 client | never hears `up`, so it does not check its lease. Its fault says that no server answers | checks its lease (RFC 9915 Section 18.2.12). Its fault says that the link is down and to check the cable | `TestLookAnnouncesEachChangeOnce`, and `TestDHCPv6AddressFlushedByLinkDownReinstalledNotDeclined`, which exists |
| LDP | a down changes nothing | the same. The `up` checks its socket | its own tests, unchanged |
| NAT on `firewall backend vpp` | loads its rules again when an interface is turned on | also once when the cable of an outside interface is back. The rules are the same | its own tests, unchanged |
| Firewall, sysctl, network instance followers | wake at each event, and find no change | the same | their own tests, unchanged |
| `ze doctor` for a bond | says nothing when no member works | reports `operstate down` for that bond | `TestBondDoctorDegraded`, which exists |
| sFlow interface status | operational up all the time | follows the link | `TestInterfaceIsUpOnlyWithItsLink` |
| Default route of DHCPv4 and of router advertisements | not reached: both are refused on VPP | the same | `test/parse/iface-vpp-rejects-dhcp.ci`, `test/parse/iface-vpp-rejects-ipv6-accept-ra.ci` |
| Router advertisement sender | not reached: refused on VPP | the same | `test/parse/iface-vpp-rejects-router-advertisement.ci` |
| VRRP | not reached: VPP runs VRRP itself and reads its own link state | the same | `internal/plugins/vrrp/backend.go` `usesDriver` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | A static bond keeps admin-up and loses link-up when its members go down | `docs/research/vpp-deployment-reference.md`, Facts, unverified row of 2027-01-02 | The deployment test needs another way to take a link away. The design does not change | `TestVPPLinkFollowsTheCableDeployment` | unvalidated |
| A-2 | VPP sends an event when a bond loses its last member | the fact about a change of the link alone, which the research read for ports | No look starts, and the bond is announced late | `TestVPPLinkFollowsTheCableDeployment` | unvalidated |
| A-3 | No commit waits for `up` or `down` | `internal/component/iface/operation.go` and `internal/component/iface/instance_operation.go` name `created`, `addr-added` and `instance-addr-added` alone | A commit that turns on a port without a cable would wait and fail | the fixtures of `test/vpp` that commit an interface, and a search at implementation | unvalidated |
| A-4 | No consumer needs the `down` that a new interface gets today when no firewall runs on VPP | each such consumer also takes `created` (`vrffollow`, firewall, sysctl, policy routing) | A consumer misses a new interface | `./le test functional vpp` | unvalidated |
| A-5 | VPP sends no `sw_interface_event` when an interface that is on is turned on again | not in the Facts of `docs/research/vpp-deployment-reference.md`. The judge of this design inferred it | Nothing in Ze changes: a look after such an event finds no difference. The stub then follows the fact, and the silent case stays the harder one for AC-21 | `TestVPPLinkFollowsTheCableDeployment` turns the bond on a second time and looks for an event | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A read that started before a deletion gives the new interface on that index the state of the old one | an `up` for an interface that is off | the look skips each index that was created or deleted while it read (AC-7) |
| R-2 | The monitor or the worker for late ports does not end, and the reload that waits for it holds `backendsMu` | every question about an interface stops | No subscriber of an interface event waits for `backendsMu` (AC-20). A read that waits when VPP crashes ends after the reply limit, and the worker checks for the stop before each try. So a stop can wait one reply limit longer than the last answer of VPP, as it does today for its own request |
| R-3 | After a withdrawal a monitor announces up before the wait is over | protocols come back and go again | The withdrawal is kept outside the monitor, and a monitor that starts asks for it (AC-11, AC-17, AC-18) |
| R-4 | Existing tests describe the old rule. Some give the fake VPP the admin-up flag alone and expect `up` (`TestReconnectedPublishesNoDown`, `TestLinkLeftDownIsPublishedDown`). `TestMonitorEmitsDownOnAbsentFlag`, and step 5 of `TestMonitorIsSilentForAWaitingLink`, take `down` from the flags of an event. The tests of `LinkHold` ask `ShouldSuppressDown` | red tests in two packages | Each test keeps its events, and the fake VPP gets the flags that a real one has in its list. `TestMonitorEmitsDownOnAbsentFlag` gets a port that was up first, because its claim is wrong: no flag in an event means "changed". The tests of `LinkHold` still ask, for each index, if it waits and if Ze gave up on it. They take it from `WaitingLinks`, and from the state of the hold, which is in their own package. `ze-test-judge` judges each change |
| R-5 | The cable is pulled while VPP restarts, and nobody hears `down` | OSPF keeps the interface open | A known limitation: see "A cable pulled while VPP restarts" |
| R-8 | The old monitor reads the new VPP, and takes every port for down | `down` for all ports at a restart | each read is tied to the connection of the monitor (AC-19) |
| R-9 | A fixture of `test/vpp` waits for an event that the stub sends today for flags that did not change | a red fixture after phase 1 | phase 1 runs all of `test/vpp`, and such a fixture is corrected to the event that VPP sends |
| R-6 | The stub writes an event while it writes an answer on the same connection, and the two frames mix | a stub client error, a flaky test | the event of the cable takes the same write lock as the answers |
| R-7 | Another session edits `internal/test/vppstub` or `internal/component/iface` | a conflict in a shared file | commit whole files and name the other edits |
| R-10 | The `up` of a link that still counts as waiting is lost, and nothing brings it back | a port works and `show interface` says up, but OSPF does not run on it until its rescan | the look asks nothing about waiting links (AC-21, AC-22) |
| R-11 | A look takes an interface that is missing from the list for down | `down` for an interface that Ze deletes, or `down` before its addresses go | the look says nothing about such an index (AC-23) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | An interface that works would read as down on VPP, and protocols would leave it |
| How is it reverted? | By the commits of phases 2 and 3. Each one stands alone. No configuration and no stored state changes |
| Who else touches this path? | `spec-metrics-one-form-1-interfaces` changes `internal/component/iface` and its metrics page. `spec-iface-apply-on-device-appear` covers ports that appear late |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `sw_interface_event` for `uplink` without a link, in a running `ze` | → | the look of `monitor`, then `interface/down` and `interface/up` at an external plugin | `test/vpp/vpp-link-follows-the-cable.ci` |
| `show interface name uplink \| json` with the cable out | → | `detailsToInfo` | `test/vpp/vpp-link-follows-the-cable.ci` |
| A bond on a real VPP loses its members | → | the look, for the bond and for its VLAN | `TestVPPLinkFollowsTheCableDeployment` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `uplink` is turned on, and its details have admin-up without link-up, then both | The list, `GetInterface` and `GetLink` give `State` down, then up. `AdminState` is up both times | A loopback, a tunnel and a WireGuard interface are up without a cable, because VPP gives them the link with admin-up |
| AC-2 | `uplink` with the VLANs 100 and 200 is up, and VLAN 200 is turned off. The cable goes out: VPP sends one event with flags 0 for `uplink` | `interface/down` once for `uplink` and once for `uplink.100` | `uplink.200` gets no event, because it was not up |
| AC-3 | After AC-2 the cable comes back: VPP sends one event with link-up alone for `uplink` | `interface/up` once for `uplink` and once for `uplink.100`, and no `interface/down` | `uplink.200` gets no event, because it stays off |
| AC-4 | `uplink` with 50 VLANs, all up, and one event for `uplink` | One dump request, no other request, and 51 `interface/down` | One more dump is right when an event comes during the read, and one request for the pipes when VPP has a pipe |
| AC-5 | The link goes down and up before the look reads, and VPP sends events that change nothing | The record stays, and a later real loss gives one `interface/down` | Silence for the short loss is right: the state at each read was up |
| AC-6 | The cable goes out, and VPP does not answer the dump twice | Ze announces nothing while VPP is silent, and answers a request to replay the addresses in that time. With the first answer it announces `interface/down` once | The log holds one warning for the two failures |
| AC-7 | During a look, Ze deletes the VLAN at index 12 and VPP gives index 12 to a new VLAN that is off | No event carries the state of the old VLAN under the name of the new one. When the new VLAN is turned on, `interface/up` comes once with its name | The other interfaces of the same look are announced |
| AC-8 | A new port waits for its firewall rules, VPP sends events for it, and then the rules are refused. Later the port is raised with a cable | No event while it waits, one `interface/down` at the refusal, one `interface/up` when it works | None other: a second down would be a second failure for RSVP-TE |
| AC-9 | Ze turns on `wan0`, which has no cable. Later the cable is put in, and pulled | The list says down from the start. `interface/up` comes with the cable, and `interface/down` when it is pulled | No event before the first cable, because nothing changed for anyone who listens |
| AC-10 | VPP restarts. The new monitor starts, Ze turns `uplink` on, and the link comes three seconds later | One `interface/up` with the link, and no `interface/down` before it | The list says down for those seconds, because that is the state |
| AC-11 | `vpp/withdrawn`, then events from VPP with working links, then `vpp/recovered` | Down for every interface at the withdrawal, no `up` before `vpp/recovered`, then `up` for each interface with a link | An interface that is on and has no link stays down after the recovery |
| AC-12 | The connection to VPP is lost, the cable goes out, and Ze takes the same VPP back (`vpp/adopted`) | `interface/down` once for `uplink` after the new subscription, and nothing for interfaces that did not change | None other: an adoption announces differences only |
| AC-13 | A monitor starts after two links waited, and one of them has a cable | `interface/up` for the one with the cable | The other one is silent, and the list says down |
| AC-14 | `ze` with the stub: `uplink` with VLAN 100, and `lan0` that borrows the address of `uplink`. The cable goes out and comes back | An external plugin records exactly down then up for `uplink` and for `uplink.100`. `show interface` says down in between. VPP is asked to remove the borrowed /32 from `lan0`, and then to add it again | The addresses of `uplink` itself stay, as on Linux |
| AC-15 | A real VPP v26.06 with a static bond of two members and a VLAN on the bond. Both members are set down in VPP, then up | `interface/down` once and then `interface/up` once, for the bond and for its VLAN. In between the list says `State` down and `AdminState` up for the bond | The members get events of their own |
| AC-16 | The stub: a switch takes the cable of a port away and gives it back | Lost: link-up goes from the port and its VLANs in the dump, and one event with flags 0 comes for the port. Back: link-up returns, and one event with link-up alone comes for the port. A VLAN that is turned on gives an event with admin-up alone. A new loopback and a new VLAN give an event with flags 0 | A port that is turned off gives no event when its cable changes, because its flags do not change. A port that is up and is turned on again gives none either |
| AC-17 | Repeated crashes: `vpp/withdrawn`, then a new VPP and a new backend with a new monitor. Links waited while no monitor ran, the apply turns `uplink` on, and VPP sends events with working links. Then the wait ends | After `vpp/recovered`, one `interface/up` for each interface with a link, and each address. Before it, the new monitor announces no `up` and no `down`, neither when it starts, nor for an event, nor when the firewall rules are refused. When `vpp/withdrawn` comes while the old monitor waits for an answer of VPP, and that monitor is then replaced, each interface still gets its one `interface/down` | An `up` that comes a second time is right only when VPP sends an event between the end of the wait and `vpp/recovered`. `show interface` and the metric can read `up` during the wait |
| AC-18 | The VPP component runs through repeated crashes, a start, the wait and the recovery | It answers "withdrawn" when `vpp/withdrawn` and the `vpp/reconnected` after it are announced, and "not withdrawn" when `vpp/recovered` is announced. It answers "not withdrawn" after the manager ended | None: a monitor that reads the old answer after `vpp/recovered` stays silent for ever |
| AC-19 | `uplink` is up. VPP crashes while a look waits for its answer. The new VPP answers before the old monitor is stopped, and has `uplink` turned off. Then the new monitor starts, and `uplink` gets its link | The next read of the old monitor ends with `iface.ErrBackendNotConnected`, and the new VPP gets no request from it. The new monitor announces `interface/up` once. No `interface/down` comes before it | The warning for the failed read is right |
| AC-20 | A reload holds `backendsMu` and waits for the old backend to close, in two cases: the monitor is announcing a link, and the worker for late ports is announcing `interface/created` for a port that appeared | Both end. `LoadBackend` and `CloseBackend` return. The subscribers of the name get the link event with the name of the old backend, and the late port gets its apply after the reload | None: a lock here stops every question about an interface |
| AC-21 | A new port waits for its firewall rules. Ze raises it, VPP does it, and the answer comes after the reply limit. The next try finds the port already on, so VPP sends no event for it | One `interface/up`, with the event of the first try, and nothing with the next try | None other: a rule that keeps back what happens to a waiting link loses this `up` |
| AC-22 | Two ports were announced up and wait again for their firewall rules. The link of the first goes, and the second stays up in VPP. Then the rules are refused, and later the link of the second goes | One `interface/down` for each port, when its link goes | The refusal brings no `down` for either: the first is already down, and the second still carries traffic |
| AC-23 | VLAN 100 is up, and a look reads a list that does not hold it: first because Ze deletes it and has not cleared its records yet, then because something else deleted it in VPP and the event still waits | Deleted from outside: each address goes first, then one `interface/down`. Deleted by Ze: its addresses go, and no `interface/down` comes | The other interfaces of the same look are announced |
| AC-24 | `vpp/recovered` comes, and VPP does not answer the first read of the list or of the addresses | With the first full answer, `interface/up` for each interface with a link, and then each address | Nothing is announced before that answer |
| AC-25 | The configured port `uplink` is not in VPP at the start. Later VPP shows it, without a cable. Then the cable is put in, and pulled | `interface/created` when it appears, `interface/up` with the cable, `interface/down` when it is pulled | No `down` when it appears, because Ze announced nothing for it |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Pulls the cable of `uplink` and runs `show interface` | VPP details, `detailsToInfo`, `show interface` | `test/vpp/vpp-link-follows-the-cable.ci` |
| 2 | Puts the cable back, and the router goes on | VPP event, look, `interface/up`, consumer | `test/vpp/vpp-link-follows-the-cable.ci` |
| 3 | Loses every member of a bond that carries VLANs | VPP event for the bond, look, `interface/down` for bond and VLANs | `TestVPPLinkFollowsTheCableDeployment` |

## 🧪 TDD Test Plan

### Unit Tests

All in `internal/plugins/iface/vpp` unless a row says otherwise.

| Test | Validates | Status |
|------|-----------|--------|
| `TestInterfaceIsUpOnlyWithItsLink` | AC-1, for a port, a VLAN and a loopback | |
| `TestLookAnnouncesEachChangeOnce` | AC-2, AC-3: the real flags of VPP for cable out and cable in, with two VLANs. Red today: down, down, and nothing for the VLAN | |
| `TestLookReadsOnceForEveryVLAN` | AC-4, counts the requests of the fake VPP | |
| `TestBurstEndsInTheLastState` | AC-5, with the read held until all events are queued | |
| `TestUnansweredLookAnnouncesNothing` | AC-6, with the address replay answered meanwhile | |
| `TestLookSkipsAnIndexThatWasReused` | AC-7, with the deletion during the read | |
| `TestWaitingLinkIsAnnouncedByItsHold` | AC-8 | |
| `TestPortWithoutACableIsSilent` | AC-9, AC-10 and AC-25. The late port comes through `pollAbsentPorts` | |
| `TestWithdrawnKeepsLinksDownUntilRecovered` | AC-11 | |
| `TestAdoptionAnnouncesWhatChanged` | AC-12 | |
| `TestMonitorThatStartsReadsTheWaitingLinks` (exists, gains a case without a cable) | AC-13 | |
| `TestVPPStubCarrierSwitch` in `internal/test/vppstub` | AC-16 | |
| `TestNewMonitorIsSilentWhileWithdrawn` | AC-17. It replaces the monitor between `vpp/withdrawn` and `vpp/recovered`. Red today: `up` at the first event | |
| `TestWithdrawnIsPublishedForTheWholeWait` in `internal/component/vpp` | AC-18. It asks inside the subscriber of each event. Red with today's order: the answer is still "withdrawn" at `vpp/recovered` | |
| `TestLookNeverReadsAnotherConnection` | AC-19. The fake VPP changes its connection while a dump waits. Red when a read takes the connection in use | |
| `TestReloadDoesNotWaitForAnInterfaceEvent` in `internal/component/iface` | AC-20, one case for each row of "The lock of the active backend". The close of a fake backend waits for an announcement that started before it, and the subscribers are the real ones of `resolve.go` and `register.go`. Each case is red today: it does not end within the limit of the test | |
| `TestLateRaiseIsAnnounced` | AC-21. Red when the look skips a waiting link | |
| `TestWaitingLinkThatWasUpIsAnnouncedDownOnce` | AC-22. Red today: nothing at the loss, and `down` at the refusal | |
| `TestLookLeavesAMissingIndexToItsDeletion` | AC-23, both ways. Red when a missing index reads as down | |
| `TestRecoveryIsReadUntilAnswered` | AC-24. Red today: the addresses never come | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| none: the change takes no number | N/A | N/A | N/A | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `vpp-link-follows-the-cable` | `test/vpp/vpp-link-follows-the-cable.ci`, driver `vpp/vpp-link-follows-the-cable` in `internal/test/fixture` | AC-14. The stub has the ports `uplink` and `lan0`, and a file is the cable of `uplink`. The driver waits for each state in the log of the plugin and of the stub, never for a time. Red today: the second event is `down`, and the borrowed address never moves | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `TestVPPLinkFollowsTheCableDeployment` | `internal/plugins/iface/vpp`, build tags `integration ze_core ze_vpp`, run as `TestVPPBondLACPDeployment` is (`docs/architecture/testing/interop.md`) | real VPP v26.06 | AC-15. The bond is `active-backup`, so no LACP partner is needed. The test sets the members down and up with `vppctl` | |

## Subsystems changed
- `internal/plugins/iface/vpp` - the test for up, the look and its worker, the record of announced links, and the end of `seenUp`
- `internal/component/iface` - the active backend becomes one value that a link event reads without the lock of a reload. The comment on `LinkStateUp` also changes: it says that VPP reports up for an admin-up interface
- `internal/component/vpp` - other packages can ask if VPP is withdrawn, the answer changes before `vpp/recovered` is announced, and `ShouldSuppressDown` goes
- `internal/test/vppstub` - the cable switch, the link of a VLAN, and the event flags that VPP sends

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | no setting |
| YANG validation constraints | No | no leaf |
| YANG custom validators | No | no leaf |
| CLI commands/flags | No | `show interface` keeps its fields |
| CLI grammar (keyword before value) | No | no command |
| Editor autocomplete | No | no leaf |
| Functional test for new RPC/API | Yes | `test/vpp/vpp-link-follows-the-cable.ci`, for the changed behavior |
| Pipe completeness | No | no command |
| Env var registration | No | no variable |
| Doctor check for runtime dependencies | No | no new dependency |
| Doctor code per problem class | Yes | a look that fails uses `doctor-vpp-monitor-emit`, which the monitor registers today in `internal/plugins/iface/vpp/register_doctor_codes.go` |
| Prometheus counters/metrics | No | `ze_interface_state` keeps its form. Its value becomes right |
| BGP family surface | N-A | no BGP change |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/interfaces.md`: the new deployment proof |
| 2 | Config syntax changed? | No | no setting |
| 3 | CLI command added/changed? | No | no command |
| 4 | API/RPC added/changed? | No | the event keeps its JSON |
| 5 | Plugin added/changed? | No | no registration changes |
| 6 | Has a user guide page? | Yes | `docs/guide/vpp.md`, `docs/guide/monitoring.md` |
| 7 | Wire format changed? | No | no format |
| 8 | Plugin SDK/protocol changed? | No | no SDK change |
| 9 | RFC behavior implemented, changed, or newly proven? | No | no RFC tag |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md`: the cable switch of the stub. `docs/architecture/testing/interop.md`: the command of the new test |
| 11 | Adds, completes or removes something a comparison lists? | No | searched `docs/comparison.md` and `website/compare` for carrier and link state with VPP |
| 12 | Internal architecture changed? | Yes | `docs/architecture/iface/management.md`: a new section, "When an interface on VPP is up", with the look, the record and the withdrawal, and one sentence on the lock in "The resolver fan-out discards the oldest, never the newest". `ai/digests/vpp-dataplane.md`, paragraph (P) |
| 13 | Route metadata keys added/changed? | No | no route metadata |
| 14 | Prometheus counters added/changed? | Yes | `docs/guide/monitoring.md`: what `up` means on VPP |
| 15 | Registered plugin, event type or inventory changed? | No | no new event type |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `docs/features/interfaces.md` names `shouldSuppressDown` and `collectMissedUpsLocked`. `docs/architecture/traffic/cos-dynamic.md` names `detailsToInfo` and is not affected |
| 17 | Existing docs show config/CLI/API examples for this area? | No | no example changes |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/interfaces.md` | the proof on a real VPP is missing | 4 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/monitoring.md`, "With `interface backend vpp`, `up` says only" | wrong: it says that `up` stays while the cable is out. The sentence goes | 3 |
| User documentation | `docs/features/interfaces.md`, DHCP fault: "On VPP a pulled cable reads as a server that does not answer" | wrong: Ze now says that the link is down. The sentence goes | 3 |
| User documentation | `docs/features/interfaces.md`, the paragraph on `vpp.LinkHold` and the table of the backend | wrong: "the interface monitor suppresses `interface/down` while Ze still has a try to come". Must say when `up` and `down` are announced | 3 |
| User documentation | `docs/guide/vpp.md` | missing: what up means on VPP, that VLANs follow the port, that Ze says nothing during a restart, and that it says `up` after repeated crashes only when the wait is over. Wrong: a refusal "publishes `interface/down` for those links". It does so only for a link that was never up | 3 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | none: searched for cable, carrier and link state with VPP | nothing | none |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: the same search | nothing | none |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | the pages that follow `docs/guide/monitoring.md`, `docs/guide/vpp.md` and `docs/features/interfaces.md` | the same sentences | wiki sync |

## Design presentation

### What changes

On VPP, an interface is up only while its link works. Ze says so in `show interface`, in the metrics and on the web page, and it tells the routing protocols once when the link goes and once when it is back. VLANs follow their port.

An event of VPP now only makes Ze look. One worker reads the list of interfaces, compares it with what Ze announced, and announces the difference. When VPP does not answer, Ze announces nothing and asks again.

Two faults that exist today go with it. After repeated crashes Ze waits before it trusts VPP again, and now it announces no `up` for the whole wait. And a reload of the interface backend can no longer wait for ever for an announcement that waits for the reload, neither for a link nor for a port that appears late.

The path, from left to right: VPP sends an event, the monitor asks for a look, the worker reads the list and compares it, the event bus carries `up` or `down`, and OSPF, IS-IS, RSVP-TE, DHCPv6 and your own plugins hear it.

### Before and after

1. The cable of `uplink` is pulled and put back. VLAN 100 is on `uplink`.
   - Before: `down uplink`, then `down uplink` again. Nothing for `uplink.100`.
   - After: `down uplink`, `down uplink.100`, then `up uplink`, `up uplink.100`.
2. `show interface` while the cable is out.
   - Before: `uplink` has the state `up`.
   - After: `uplink` and `uplink.100` have the state `down`.
3. OSPF on `uplink` after the cable is back.
   - Before: it starts again after up to 30 seconds.
   - After: it starts again at once.
4. The DHCPv6 client on `uplink` with the cable out, when it holds no address.
   - Before: "no DHCP server gives it one; check the link, the server and the network between them".
   - After: "its link is down; check the cable and the device at the other end".
5. VPP restarts while all cables are in.
   - Before: no `down`, then `up`.
   - After: the same.
6. VPP crashes again and again, and Ze waits 60 seconds before it trusts it.
   - Before: `down uplink`, then `up uplink` as soon as VPP answers.
   - After: `down uplink`, then `up uplink` when the 60 seconds are over.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Read the flags of the event better: link-up alone means up | An event is not a state. A port that is off can send it, edges of one batch are joined, and VLANs get no event |
| Read only the index of the event, and find its VLANs in the map of parents | It needs one more read for each VLAN, a map that must follow each change, and it does not see a link event that GoVPP dropped |
| Read on the event goroutine | A VPP that does not answer would stop duplicate address events, deletions and the events of a VPP failure for 10 seconds or more, and events would be dropped |
| Let the listing that runs each second send the events | The component would announce for one backend alone, up to a second late, and a failed listing would hold up the protocols |
| Announce `down` for each port that is turned on without a link | It takes every port down during a restart of VPP, which the decisions of 2026-11-23 forbid |
| A wait before `down` is announced after a restart | A timer and a value to choose, for a port that the protocol timers already cover |
| Hand the record of the old monitor to the new one | The new VPP has new indexes, and the new monitor still cannot tell a pulled cable from a port that is starting. It would need that same timer |
| Keep back the `down` of a link that waits for the firewall, and look again when it leaves the wait | A link leaves the wait in four ways, and each one would have to ask for a look. The record gives the same silence for a new link with nothing to ask |
| Keep "withdrawn" in a new variable beside `LinkHold` | The VPP component already publishes it for `ze doctor`. A second copy could disagree with it |

### Documents departed from

none

### Choices for Thomas

none: the rules, the decisions about a VPP failure and the facts about VPP settle each choice.

## Implementation Steps

1. **Phase: Wiring and stub (MANDATORY FIRST)** -- the cable switch and the true event flags of the stub, the fixture and the `.ci`
   - Input: the facts of this spec and AC-16. The switch is one repeatable option of the stub, `--no-carrier <port>:while=<path>`: the port has no link while the file exists. The stub watches the file only when the option is given
   - Tests: `TestVPPStubCarrierSwitch`, `vpp-link-follows-the-cable`
   - Verify: the stub test is green. The `.ci` is red: down, down
   - Verify: the other fixtures of `test/vpp` still pass with the true flags. A VLAN that is turned on then sends admin-up alone
2. **Phase: The ground under the look** -- the active backend as one value that a link event reads without the lock, and the question "is VPP withdrawn" with its right order at the recovery
   - Tests: `TestReloadDoesNotWaitForAnInterfaceEvent` (AC-20) and `TestWithdrawnIsPublishedForTheWholeWait` (AC-18), each red first
   - Also: every place that reads or writes `activeBackend`, `activeBackendName` or `activeBackendGeneration` uses the one value, `register_reload_conformance.go` included. The subscriber of `EventCreated` in `register.go` gets a name, so that the test can use the real one. The section "The resolver fan-out discards the oldest, never the newest" of `docs/architecture/iface/management.md` says that a link event waits for no reload
   - Verify: both are green
3. **Phase: The look** -- one test for up, the worker, the record, the tie to the connection, the silence while VPP is withdrawn and about an index that the list does not hold, the recovery on the worker, and the end of `seenUp`, `seenUpMu`, `shouldSuppressDown` and `LinkHold.ShouldSuppressDown`
   - Tests: the other unit tests of the plan, each red first
   - Also: the comments of `detailsToInfo`, `handleEvent`, `emitCreated` and `LinkStateUp`, and the pages of phase 3 above
   - For who writes the code: `publishWithdrawn` returns when `m.stopped` is closed, and `stop` closes it first. So the last announcement of a withdrawal that still waits needs a path of its own.
   - Verify: the `.ci` is green
4. **Phase: Proof on VPP** -- `TestVPPLinkFollowsTheCableDeployment`, `features/interfaces.md`, `docs/architecture/testing/interop.md`, and the status of the two unverified facts
   - Verify: red with the code of phase 3 taken out, green with it

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | No code path takes `up` or `down` from `SwInterfaceEvent.Flags`. Each `down` and each `up` changes the record under the same lock |
| Naming | The stub option reads as the other `:while=` options |
| Data flow | A look holds no lock while it waits for VPP, and works out what to skip before it takes `publicationMu`. Only the read after `vpp/recovered` holds `publicationMu`, as today. The worker never takes `opMu`, and no subscriber of an interface event takes `backendsMu` |
| Connection | No read of the worker can go to another connection than the one of its monitor |
| Operator errors and doctor codes | The warning of a failed look names what is not known, why, and `ze show doctor` |
| Rule: clean room | Nobody who writes the code opens the source of VPP |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| One test for up | `grep -n LINK_UP internal/plugins/iface/vpp/*.go` shows one place outside tests |
| `seenUp` and the second gate are gone | `grep -rni 'seenUp' internal/plugins/iface/vpp` and `grep -rni 'shouldSuppressDown' internal` answer nothing |
| The active backend is one value | `grep -rnE 'activeBackend(Name\|Generation)' internal/component/iface` shows no variable of those names, and `backend.go` declares one value for the active backend |
| The stub has a cable | `le test vpp stub` lists the option in its help |
| The pages | the sentences named in Public Pages are gone |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Resource use | A port that flaps all the time causes one look after the other and never a queue that grows |
| Trust | The input comes from VPP alone, which Ze starts |
| Fail open | A link that waits for its firewall rules is announced up only when VPP has it on, and Ze turns it on only after its rules are there. This spec does not change when Ze turns a link on |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| The real VPP does not do what A-1 or A-2 says | Correct the fact, and ask the research agent for another way. The design stays |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- On VPP three features that were named as victims of this defect are not reached: VRRP runs inside VPP, and router advertisements and DHCPv4 are refused. The protocols that suffer are OSPF, IS-IS, RSVP-TE and DHCPv6.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Compare the whole list | read one index, and a map of parents | one request, no second record of parents, and it heals a lost event about a link |
| Remember what Ze announced last | remember admin-up, or the state of every interface | it answers each question of the design, it keeps a restart of VPP quiet, and it makes the question to `LinkHold` needless |
| Leave an index that is not in the list to its deletion | announce down for it | the deletion announces the addresses first, and nothing for a deletion by Ze |
| Ask the VPP component if it is withdrawn | the monitor remembers it | a restart of VPP replaces the monitor in the middle of the wait |
| Ask again at once after a timeout | a timer | the wait for VPP is the pause |

## Known Limitations
- A bridge of VPP is up without a working port, and a Linux bridge is not. VPP gives its bridge interface the link with admin-up.
- A link that is lost and back between two reads is not announced.
- The cable is pulled while VPP restarts, and is still out when VPP is back. Ze announces no `down`. `show interface` says `down`. OSPF, IS-IS and BGP lose the neighbor when their own timers end, RSVP-TE repairs no path before that, and the DHCPv6 client does not check its lease when the cable is back. The next loss after the cable was in again is announced.
- GoVPP can drop the event of an interface that something else than Ze deleted in VPP. Then no `down` comes for it, as today. The same holds when it is deleted while Ze has no connection to VPP.
- When Ze itself finds first that such an interface is gone (`evictMissingLocked`), it forgets the name. The `down` that follows then carries `sw_if_index_` and the index, as today.
- While Ze waits after repeated crashes, `show interface` and the metric read `up` for an interface that VPP has up, as today, because they show what VPP says. Ze also announces an address when it puts the address on, as today, because a commit waits for that. OSPF and IS-IS also try to open each enabled interface every 30 seconds, and do not ask if its link is up.
- VPP dies after a reload closed the old monitor and before the new one runs. Then `vpp/withdrawn` is announced to nobody, as today. The interfaces that were announced up, and their addresses, stay up for the protocols until `vpp/recovered`. A repair would keep the names and addresses that were announced up outside the monitor, as `activeWaitedWithoutMonitor` does for the links that waited.
- VPP dies in the middle of the apply after a restart. Then only the interfaces that were made so far get a `down`, as today. The same repair would cover it.

## State of the work

- The plan is approved by its judge. Nothing is implemented.
- Thomas ordered this fix. Nothing waits for him.
- Start with phase 1: the stub, the fixture and the `.ci`. The metrics commit "iface: links, bonds and network instances keep their metrics" has to be in the tree first. Both change `internal/test/vppstub` and `internal/test/fixture`.
- Nobody who writes the code opens the source of VPP. The facts are in `docs/research/vpp-deployment-reference.md`, "Facts", rows of 2027-01-02.
- `docs/guide/monitoring.md` says today that `up` on VPP says only that the interface is turned on. Phase 3 changes that sentence.
- This plan repairs two faults that exist today. The first is a reload that waits for ever when a link event or a late port comes at that moment (AC-20). The second is interfaces that come up before the wait after repeated crashes is over (AC-17, AC-18).
- What stays open after this plan is under "Known Limitations". It needs an owner at closure.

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
- [ ] AC-1..AC-25 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread. No agent runs any `./le verify` command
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
- [ ] Boundary tests for all numeric inputs (N-A: the change takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A: no protocol changes; the real VPP is the peer)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script
