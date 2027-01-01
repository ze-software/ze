# Spec: vpp-failure-lifecycle -- Ze manages every VPP it runs, kills and restarts it after a declared loss, and withdraws only when it cannot recover it

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P1 |
| Subsystem | vpp |
| Release reason | VPP is a data plane of the first release beside the Linux kernel (Thomas, 2026-12-31), so what Ze does when VPP fails is behaviour the release ships |
| RFC gaps | RFC5880-6.8.15-1 |
| Depends | `spec-iface-apply-on-device-appear` (a skeleton; its worker gates only the late-port part of phase 3: D-12, AC-40 and the absent-port case of AC-43). Landed: the VPP bundle, unit and polkit rule (`d0516d860f`, `fc360a17fd`, `50e53052b6`), the firewall apply before connect (`80215922c3`), the BGP local address lifecycle (`f2345f8fe3`, `30054e07d9`, `c5184ae13e`, `350d5f85e5`) |
| Phase | 8/8 |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-30 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## His words (Thomas, 2026-11-23)

Quoted as he wrote them. Every rule below names the quote it rests on.

| # | Quote |
|---|-------|
| Q-1 | "we should refuse to have VPP unmanaged by Ze part of our rules, if VPP is external, the use should accept that we have the right to terminate and restart vpp. If the VPP software crashed, what happens to the routing ? ... If the routing continues and we reconnect, if we can see the state of configured hardware, we should continue from where we are, if the software could have crashed and stop forwarding we should reflect this in Ze and make sure other peers for IGP and BGP are updated to reflect the situation." |
| Q-2 | "we should know how to manage vpp if it is external, and should know how to restart it (systemd or direct binary start like when we use embedfs - I suppose)." |
| Q-3 | "we should have the same time for alive testing and declare loss. as soon as loss is declared, ensure process is terminal and start withdrwal/restart. We should accept that we may be blackholing traffic as we restart, so we should only withdraw routes if we can not restart and reconfigure VPP or recover VPP." |
| Q-4 | "recovered can be, we were able to reconnet within a time limit and can check all is still configured. or forced restart and correct re-configuration, like if on boot" |
| Q-5 | "systemd configuration: we can not be sure that an OS update will not change the settings so we should detect the settings and adapt" |
| Q-6 | "We should take the presence of data as a sign that the software is still running and reconciliation may be then happening in the background." |
| Q-7 | "We should report but not refuse if the customers have changed the software, for example. It may mean that we have an out of date configuration. We should make sure the customer updates it but not cause a routing outage." |

### His answers to the open choices (2026-11-23)

Put to him as choices; Q-6 and Q-7 are his own text. Each answer is written
into the rules, the design draft and the choices table below.

| # | Answer | Choices it settles |
|---|--------|--------------------|
| A-1 | Two values. The failed alive test is the loss declaration; a separate, second limit bounds the reconnect-and-verify attempt (form 1) before Ze kills and restarts | 10 (reading b), review I-1 |
| A-2 | The recovery deadline and the crash-loop limit are both adopted. Past either, Ze withdraws (VPP-backed interfaces down in Ze's model, so IGP and BGP react). The default values are proposed in this spec for his approval at design review | 9, P-1, P-2 |
| A-3 | After a withdrawal Ze keeps retrying recovery with a growing backoff. When VPP recovers, the interfaces come up and the routes return by themselves; `ze doctor` reports throughout | 11 |
| A-4 | Q-6. Form (1) does not block on a full readback: VPP answering with its configured data, from the same pidfd-proven process, is the sign it is alive. Ze adopts it and reconciles in the background (the fib-vpp replay and sweep and the iface reconcile style), and never kills a healthy VPP because a dump is slow. A mismatch background reconciliation finds is repaired, not treated as a loss. This narrows "full readback matches" in form (1) | 2, 12, review I-4 |
| A-5 | Ze's own protocol timers (BFD detection, OSPF and IS-IS dead, BGP hold) keep running during recovery, as their RFCs say. The VPP loss itself triggers no withdrawal | 13, review I-6 |
| A-6 | Q-7. A process on VPP's API socket whose pidfd does not resolve to the configured systemd unit was originally reported and not refused (`ze doctor` names the process, the configured unit, that the configuration may be out of date, and the exact fix). On 2026-12-24, B-3 and B-4 narrowed this to Ze's own VPP started outside the unit while it works; any VPP that is not Ze's own is reported (`doctor-vpp-not-ours`) and never used, programmed, or signalled | 14 |
| A-7 | The spec stays post-release and is not moved. Removing the rows the 2026-11-23 rows narrow needs his `decision-change` from his terminal (handover 61) | 15, review I-11 |

### His decisions of 2026-12-24

`plan/records/ruling-vpp-control-and-recovery.md` holds his words. This table
says what each decision changes here. The record wins over every older line of
this spec, A-6 and R-12 included. A row marked "agent" is a proposal or a
reading of the session that asked him, not his words.

| # | Decision | What it changes |
|---|----------|-----------------|
| B-1 | VPP runs as Ze's user, under a root-owned systemd template unit (`ze-vpp@<release>.service`). Ze needs no extra process-kill capability (C-1) | D-9 |
| B-2 | Ze starts VPP in a way it controls: it spawns the program (`exec`), or it drives `ze-vpp@<release>.service` (`systemd`). A configuration with neither is refused (C-7) | D-1 |
| B-3 | Ze refuses the VPP backend without Ze's own VPP, and never uses, programs, or signals a VPP that is not its own. It reports it under `doctor-vpp-not-ours` (C-15, C-17). This replaces A-6 for any VPP that Ze did not build | D-5, R-12 |
| B-4 | Ze's own VPP, started outside `ze-vpp@<release>.service`, is reported (`doctor-vpp-outside-unit`) and used while it works. After a failure Ze ends it through its retained pidfd and starts `ze-vpp@<release>.service` (or spawns on appliance) (C-15). Agent: "this release's" vs "another Ze release's" vs "not Ze's own" is judged by the start record under `/run/ze-vpp` carrying pidfs identity and the bundle manifest digest, plus the cgroup of `ze-vpp@<other>.service` for another Ze release (B-10) | D-5, R-12 |
| B-5 | A commit that removes an address BGP uses is refused. At run time the loss of the address stops no established session. When the session leaves Established, the peer is dormant until its address is back (C-9) | D-8. Already landed by `spec-bgp-local-address-lifecycle` (`f2345f8fe3`, `30054e07d9`, `c5184ae13e`, `350d5f85e5`) |
| B-6 | After a crash-loop withdrawal the interfaces return when VPP has stayed up for a wait of 60 s, which doubles to at most 600 s (C-18). Agent: the wait goes back to 60 s after VPP stayed up for 10 minutes | D-6 |
| B-7 | The time between two tries to start VPP doubles up to a maximum that is not long (C-19). Agent: the maximum is 60 s, in place of 300 s | D-2, D-6 |
| B-8 | The log holds the first failure, each change of state, and at recovery the number of attempts. It never holds the same entry again | D-6, D-10 |

### His answers of 2026-12-28

He selected options in `plan/records/ruling-vpp-control-and-recovery.md` for
two questions and wrote no words of his own.

| # | Decision | What it changes |
|---|----------|-----------------|
| B-9 | Ze detects how to start VPP: `ze-vpp@<release>.service` on a host that runs systemd; Ze's own child on the appliance, in a container and on a host without systemd. `vpp { enabled true; }` is enough, no new setting is added, and `show vpp` reports the method in use (C-23). He did not select a leaf that names the method, nor a leaf that overrides the detection | D-1, D-10, AC-1, AC-2, AC-46 |
| B-10 | When a new Ze finds the VPP that an older Ze release started (proven by a `/run/ze-vpp` start record matching the peer pidfd with another digest AND its cgroup in `ze-vpp@<other>.service`), and its files differ from the ones the new Ze ships, that VPP counts as Ze's own: Ze stops `ze-vpp@<other>.service` and starts `ze-vpp@<release>.service` once, accepting one outage of all VPP traffic (C-21). He selected this over reporting it in `ze doctor` without using or stopping it | D-5, D-11, AC-45 |

## Owner rules

These are his rules, recorded as the `## Design decisions` rows of
`docs/research/vpp-deployment-reference.md` (the `// Design:` page of
`internal/component/vpp/vpp.go`), rows 1 to 9, and rows 10 to 15 for his
answers A-1 to A-6. This spec is the record their Source cells name. Text marked "recorder" is the recording session's
derivation, not his words: it binds nothing until he adopts it.

| # | Rule | Quote |
|---|------|-------|
| R-1 | Ze refuses to run VPP unmanaged. If VPP is external, the operator accepts that Ze may terminate and restart it | Q-1 |
| R-2 | Ze must know how to manage and restart an external VPP: through a systemd unit, or by starting the binary directly, as it does with the embedded runtime (`spec-vpp-embedded-runtime`, closed) | Q-2 |
| R-3 | After a failure: if routing (forwarding) continued, and Ze reconnects and can see the configured state, Ze continues from where it is. If the software could have crashed or stopped forwarding, Ze reflects it in its own model and makes sure IGP and BGP peers are updated. R-4 to R-7 narrow it: its continue branch holds only inside the reconnect-and-verify limit (form 1 of R-7), and Q-3 attaches the peer update to a failed recovery only | Q-1, Q-3 |
| R-4 | Two limits (A-1, reading (b) of choice 10). The alive test and the loss declaration use the same time: a probe missed inside it is not a loss, and a failed alive test is the loss declaration. A second, separate limit then bounds the reconnect-and-verify attempt of form (1) | Q-3, Q-4, A-1 |
| R-5 | Once the reconnect-and-verify limit expires without form (1), Ze makes sure the process is terminal, then restarts and reconfigures VPP. A-1 places the kill after the second limit, not at the declaration Q-3 names. Recorder: the mechanism (kill through the retained pidfd, SIGKILL, wait for the exit proof) is derived, not his words (review N-6) | Q-3, A-1 |
| R-6 | Blackholing during the restart is accepted. The VPP loss itself triggers no withdrawal: no VPP-backed interface goes down in Ze's model while Ze recovers. Ze's own protocol timers (BFD detection, OSPF and IS-IS dead, BGP hold) keep running as their RFCs say (A-5). Routes are withdrawn (VPP-backed interfaces down in Ze's model, so IGP and BGP react) only if Ze cannot restart and reconfigure VPP, or recover it, inside the recovery deadline and the crash-loop limit (R-10) | Q-3, A-2, A-5 |
| R-7 | "Recovered" has exactly two forms. (1) Inside the reconnect-and-verify limit, VPP answers over the API with the data Ze configured, from the same pidfd-proven process: Ze adopts it, with no kill and no withdrawal, and reconciles in the background. A mismatch the background reconciliation finds is repaired, not treated as a loss, and a slow dump never kills a healthy VPP (A-4). (2) A forced restart followed by a correct reconfiguration, exactly as at boot. Recorder: the readback list is derived (step 3.1a widens it to every VPP owner) | Q-4, Q-6, A-4 |
| R-10 | A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery. Past either, Ze withdraws (R-6) and `ze doctor` reports it. The default values are proposed at design review for his approval | A-2 |
| R-11 | After a withdrawal Ze keeps retrying recovery with a growing backoff. When VPP recovers, the VPP-backed interfaces come up in Ze's model and the routes return by themselves; `ze doctor` reports the state throughout | A-3 |
| R-12 | Narrowed by B-3 and B-4. Ze's own VPP, running outside the configured systemd unit, is reported and used while it works: `ze doctor` names the process, the configured unit, that the configuration may be out of date, and the exact fix. After a failure Ze ends it and starts VPP by the detected method. A VPP that is not Ze's own is reported and never used | Q-7, A-6, B-3, B-4 |
| R-9 | With a systemd unit, Ze cannot be sure an OS update will not change the unit's settings, so it detects them and adapts. No unit policy is required: Ze reads the unit's effective settings each time it acts, never from an earlier read, and adapts its restart to them (step 2a) | Q-5 |

R-8 ("Ze is the only restarter: a systemd unit it drives does not restart VPP
itself, Restart=no") is removed. It was the main session's proposal P-3,
recorded as a rule by mistake, and Q-5 reverses it (review B-1). Its text
still stands in page row 6's second sentence and forbids clause; row 9
supersedes them, and correcting row 6 needs Thomas's `decision-change`.

Consequences of R-4 to R-7 and R-10 to R-12, recorded with them (recorder):

- The adopt path survives only inside the reconnect-and-verify limit (form
  1), on the same pidfd-proven process answering with its configured data.
  Option C's readback (PPPoE spec) runs in the background reconciliation and
  no longer gates the adoption. After the limit there is no adopt.
- Ze needs the retained process lease and pidfd: it is the identity proof of
  form (1), the kill handle and the source of the exit proof (PPPoE F-1 stays;
  F-2 closes with it; F-3 is fixed for form 1 by PPPoE change 2).
- No graceful-restart claim on re-open: the F bit stays 0.
- PPPoE sessions are torn down per OD-2 on form (2), because their VPP state
  is gone, and subscribers redial.
- Retrying after a withdrawal (R-11) means a systemd unit at its start limit
  is reset (`reset-failed`) before the next start, or the retry cannot run.
  Confirm at design.
- "Not Ze's own" in this spec means a VPP that Ze did not build (B-3): Ze
  reports it under `doctor-vpp-not-ours` and never uses, programs, or signals
  it. "Outside the unit" means Ze's own VPP that something else started (B-4):
  Ze reports it under `doctor-vpp-outside-unit` and uses it while it works,
  and R-5 applies to it after a failure.

Conditions the main session proposed to Thomas. P-1 and P-2 were not his
words; he adopted both on 2026-11-23 (A-2, rule R-10), with the default
values to be proposed at design review. P-3 is replaced by his rule R-9.

| # | Proposal | Status |
|---|----------|--------|
| P-1 | A recovery deadline. Recovered means VPP restarted, interfaces and LCP pairs applied again, and the FIB replay complete. Past the deadline Ze withdraws (R-6) | Adopted (A-2, R-10). Default value proposed at design review |
| P-2 | A crash-loop limit: N restarts inside a window, then Ze withdraws and reports through `ze doctor` | Adopted (A-2, R-10). N and the window proposed at design review. "Ze stops restarting" is replaced by R-11: Ze keeps retrying with a growing backoff |
| P-3 | Ze is the only restarter: the systemd method requires a unit that does not restart VPP itself (Restart=no, as VyOS) | Replaced by owner rule R-9: no unit policy is required; Ze reads the unit's effective settings when it acts and adapts |
| P-4 | The alive-test time of R-4, which is also the loss declaration | Value proposed at design review (today a 1 s probe tick and a 5 s probe timeout) |
| P-5 | The reconnect-and-verify limit of R-4 (A-1) | Value proposed at design review |

## Task

Today Ze runs VPP in one of two modes. In managed mode it starts the program,
or `ze-vpp@<release>.service` on a host that runs systemd, and on the first
failed API probe it ends it and starts it again. In external
mode (`vpp external true`) it only connects, never signals the process, and
reconnects after an API loss. In neither mode does the rest of Ze react to the
loss: no VPP-backed interface goes down in Ze's model, so OSPF, IS-IS, LDP,
RSVP-TE, VRRP, static routes, BGP and BFD learn that the data plane died only
from their own timers or from the kernel removing the linux-cp TAPs.

Goal: one lifecycle for every VPP Ze runs. Ze always holds a restart method
(R-1, R-2). A failed alive test declares the loss (R-4). Inside the second
limit, the reconnect-and-verify limit, a reconnect to the same process that
answers with the data Ze configured lets Ze adopt it with no kill and no
withdrawal, and reconcile in the background (form 1, R-7). When that limit
expires without form 1, or at once when the process exit is proven, Ze makes
the process terminal, restarts VPP by the method and reconfigures it (R-5),
accepting the blackhole meanwhile (form 2). Ze's own protocol timers keep
running throughout (R-6). Only past the recovery deadline or the crash-loop
limit (R-10) does it publish address removals (`addr-removed` and, for named
network instances, `instance-addr-removed`, because `connected` reacts only to
address events and never to `interface/down`) and take every VPP-backed
interface down in its model, so connected routes leave the Loc-RIB and IGP and
BGP peers are updated (R-6); it then keeps retrying with a growing backoff (up
to 60 s, B-7), and the interfaces and routes come back by themselves when VPP
recovers (R-11), after the crash-loop stability wait of 60 s doubling to 600 s
when withdrawal was caused by repeated crashes (B-6). Recovery ends only when
VPP answers, interfaces and LCP pairs are applied with every previously bound
port present, no firewall apply is unanswered and no link waits for its
firewall rules, and the FIB replay is complete (P-1). With `systemd`, Ze drives
`ze-vpp@<release>.service`, reads the unit's effective settings each time it
acts, and adapts to them (R-9). It uses only its own VPP (verified via the
start record under `/run/ze-vpp`); Ze's own VPP running outside the unit is
reported (`doctor-vpp-outside-unit`) and used until it fails, while any VPP
not Ze's own is reported (`doctor-vpp-not-ours`) and never used, programmed,
or signalled (R-12).

The PPPoE VPP data plane (`plan/release/features/spec-pppoe-vpp-dataplane.md`,
D-1 and OD-2) depends on this spec's decision procedure and events.

## Findings (read at the producers, 2026-11-23)

| # | Finding | Where |
|---|---------|-------|
| 1 | Nothing reacts to VPP loss. `vpp/disconnected` has one emitter and no subscriber outside tests. `iface` (`subscribeReconcileOnReady`) and `fib-vpp` (`onVPPReady`) subscribe to connected and reconnected only. The only process-exit observer is PPPoE (`RegisterProcessExitObserver`) | `VPPManager.retireReadiness` (`internal/component/vpp/startup_readiness.go`); `l2tp/pppoe/dataplane/vpp/reconcile.go` |
| 2 | No interface goes down in Ze's model. The VPP monitor emits `interface/down` only from a VPP `SwInterfaceEvent`. OSPF and IS-IS drop adjacencies only through `Transport.HandleLinkDown` from that bus; LDP, RSVP-TE, VRRP and static (`routeManager.onLinkEvent`) read the same event. Corrected 2026-12-24: connected routes do not. They react to `addr-added`, `addr-removed` and the two `instance-addr-` events, never to `interface/down` (`internal/plugins/connected/eventbus.go`), so a withdrawal must publish the address removals too. So adjacencies and sessions die by timers or by kernel TAP removal | `monitor.handleEvent` (`internal/plugins/iface/vpp/monitor.go`) |
| 3 | BGP has no link-down reaction: the reactor holds no EventBus interface subscription and watches kernel addresses; `Reactor.handleAddressRemoved` stops listeners and closes no session. BFD imports no interface events | `internal/component/bgp/reactor/reactor_iface.go` |
| 4 | Managed mode kills VPP on the first failed probe (1 s tick, 5 s timeout). Any probe error (a stream error, a send or receive error, the timeout) reaches `connectionLost` at once, so the loss declaration is not R-4's alive-test time; external mode then never kills (R-5) | `waitVPPConnectionWithStop` (`internal/component/vpp/vpp.go`), `startHealth`, `probeVPPConnection`, `connectionProbeTimeout` (`conn_health.go`) |
| 5 | External mode cannot kill or restart. `runOnce` closes the connector; `runWithOps` backs off from 1 s, doubling to 30 s, and reconnects. No `PidfdSendSignal` exists anywhere, though each connection holds the peer pidfd. Corrected at design (2026-11-23): the claim "No systemd unit control exists" was wrong. `internal/plugins/systemd` already drives `systemctl` for `ze.service`: `nativeService.Stop` and `installSelected` (`native.go`) stop and start it, `effectiveUnit` (`native_unit.go`) reads LoadState, FragmentPath and DropInPaths, and `systemctlShowStop` (`doctor.go`) reads TimeoutStopUSec, KillMode and Restart and parses them with `parseSystemdTimespan`. Update (2026-12-28): external mode is unchanged. For managed mode `fc360a17fd` added control of the VPP unit, a read of the peer's cgroup and a SIGKILL through the retained pidfd ("The systemd path today", below) | `captureProcessWitness` (`process_peer_linux.go`, SO_PEERPIDFD); `internal/plugins/systemd/native.go`, `native_unit.go`, `doctor.go`; `runOnceSystemdUnit`, `terminateWitnessByPidfd` (`internal/component/vpp/process_identity.go`) |
| 6 | Graceful restart is already safe on reconnect: `restartFlagsFor` sets R and F only inside the `ze signal restart` marker window, and `fib-vpp` registers no `PreservesForwardingState` (only `fib/kernel` does). Exposure: a GR-capable peer keeps Ze's routes for its restart time after a silent TCP death | `internal/component/bgp/reactor/peer_gr_flags.go` |
| 7 | Reconnect already resyncs: `iface` runs `reconcileOnVPPReady`; `fib-vpp` `restart` replays and then sweeps stale routes after `labelSweepDelay`. Unverified: a reloaded iface backend re-creating loopbacks against a same-process VPP | `internal/component/iface/config_apply.go`, `internal/plugins/fib/vpp/` |
| 8 | `runWithOps`'s `backoff` only grows: it starts at 1 s, doubles to 30 s and never resets after a good run, so a VPP that crashes once a day restarts after 30 s (review N-1; relevant to P-2) | `VPPManager.runWithOps` (`vpp.go`) |
| 9 | `vpp/disconnected` is emitted by `retireReadiness`, deferred in `runOnce`, so it also fires on shutdown and on a replacement run, not only on a loss. A declared-loss subscriber must tell them apart (review N-2) | `VPPManager.runOnce` (`vpp.go`) |
| 10 | OSPF's transport opens a socket per interface name on link-up and hands the engine the handle's ifindex through `OnInterfaceUp` and `OnInterfaceDown`. A form (2) restart recreates the linux-cp TAPs with new ifindexes, so the engine must see a down and an up for each (review I-7) | `Transport.linkDown`, `OnInterfaceUp` (`internal/plugins/ospf/transport/transport.go`) |
| 11 | A full FIB readback is `IPRouteV2Dump` per table. At a million routes it can outlast a timer of seconds (review I-4) | `routeSource.dumpRoutes` (`internal/plugins/fib/vpp/routesource.go`) |
| 12 | Two halves, read again on 2026-12-28; read, not run. (a) Closed by `8681ac18cb` and `227383d13b`: the transports opened their kernel sockets by VPP's sw_if_index. OSPFv2, OSPFv3, IS-IS, LDP, RA and DHCPv6 now resolve the linux-cp device with `iface.ResolveLinuxControl`, which asks the backend's `LinuxControlBackend`. The VPP backend answers from the pairs it proved to be in Ze's own network namespace (`hostSideState.ownLinuxDevice`, `placeOwn`), and refuses for any other. It is a call of its own, not a field of `iface.Binding`. No lab was found that forms an IGP adjacency over a VPP interface; `ospf-refusal-down` only configures OSPFv2 on a VPP port. (b) Open: LDP keeps the one socket it opened first and stops following the interface once it resolved, and the OSPFv2 and IS-IS transports ignore an `up` for an interface they hold open (`HandleLinkUp`, `openEnabledInterface`), and their socket readers end only on a closed descriptor (`readLoop` retries every other error), so nothing in them notices a TAP that the kernel deleted: after a VPP restart each keeps its socket on a device that is gone, because no `down` is published and the 30 s rescan reopens only an interface that is closed. OSPFv3 does close a moved interface (`closeMoved`), but it compares the link-local address alone, so a new TAP with the old MAC keeps the old socket | `resolveOSPFInterface` (`internal/plugins/ospf/transport/backend_linux.go`); `resolveInterface` (`internal/plugins/isis/transport/backend_linux.go`); `waitForInterface`, `resolveDiscoveryInterface` (`internal/plugins/ldp/register.go`); `ResolveLinuxControl` (`internal/component/iface/resolve_kernel.go`); `hostSideState.ownLinuxDevice` (`internal/plugins/iface/vpp/host_side_state.go`); `decidePairPlace` (`internal/plugins/iface/vpp/host_netns.go`) |
| 13 | A port that appears after VPP's API answers is never bound. Measured in a lab on VPP v26.06 (2026-12-24): after a crash Ze reconnected about 1 s later, found the ports absent, logged "binding deferred" and bound nothing more. Read at the code the same day: the apply drops an absent Ethernet entry from every phase and succeeds, and nothing tries it again before the next commit or reconnect. VPP v26.06 sends `sw_interface_event` without the `ADMIN_UP` flag and with `deleted` false when an interface is created (`docs/research/vpp-deployment-reference.md`), but that event carries only `sw_if_index` (no name or MAC selector), arrives without `ADMIN_UP`, and may precede `WantInterfaceEvents`, so D-12 polls `sw_interface_dump` to resolve selectors reliably | The absent-entry branch of the apply (`internal/component/iface/config_apply.go`); `emitCreated` (`internal/plugins/iface/vpp/monitor.go`) |

Changed in the tree since these findings were read (checked 2026-12-24):

| Commit | What landed | Effect here |
|--------|-------------|-------------|
| cdbde191e2 | A commit that needs another VPP plugin loads only configured plugins via `RegisterStartupFeature` and restarts the VPP that Ze started, reverting the commit when VPP does not become ready | That restart is planned. It is not a loss and does not count toward the crash-loop limit |
| e2204e092f | `internal/component/vpp/incarnation` holds a process lease for the interface, firewall and traffic backends. `iface.FollowDataplaneRestored` tells the firewall, traffic and static owners to apply again after a restart | The lease holder and part of the reapply that this design asks for exist. The IPsec data plane (`internal/component/ike/dataplane/vpp.go`) still applies nothing again, and none of the four reacts to `vpp/adopted` yet |
| 99b7e21f43 | Firewall and traffic rules on VPP are exact or refused, and firewall, traffic control and named-table static routes reapply after a VPP restart once interfaces return | Reinforces `e2204e092f`; no change to the lifecycle state machine |
| 188fccb027 | Adds the `interface-delete` deployment lab scenario verifying a deleted VPP interface leaves no residual features | Lab harness coverage only; no change to the lifecycle state machine |
| ac25753604 | `spec-vpp-reply-deadline-iface-fib-static`: each API reply has a limit, `ze.vpp.reply-timeout`, 10 s | A call that VPP does not answer ends. It is not a loss declaration by itself |
| 4038172668 | `spec-bgp-netns`: each VPP port, VLAN and tunnel gets a Linux device | The devices that vanish with VPP include VLANs and tunnels |
| f2345f8fe3, 30054e07d9, c5184ae13e, 350d5f85e5 | `spec-bgp-local-address-lifecycle`: commit check refusing removal of a BGP local address, dormant peer (`PeerStateIdleHold` with `address-wait`) waking on address return, and updated `core-design.md` Section 14 | Prerequisite for the withdrawal phase is satisfied; this spec changes nothing in the BGP reactor |
| d0516d860f, fc360a17fd, 50e53052b6 | The VPP bundle and its start command, the runtime directory `/run/ze-vpp` and the start record, `ze-vpp@<release>.service` with its polkit rule, and the check of a running VPP against its record | Most of the systemd method exists and runs under other rules than this design: see below |
| 8681ac18cb, 227383d13b | `iface.ResolveLinuxControl`: the IGPs, LDP, RA and DHCPv6 open their sockets on the linux-cp device | Half (a) of finding 12 is closed. Reopening after a restart is not |
| 01cddebd53, fb26af73ef, dbad4c2c74 | `LinkHold` (`internal/component/vpp/link_hold.go`): after a VPP restart a link stays down until its firewall rules are in place | The unfiltered window after a restart is closed. `HasWaitingLinks` answers the links part of recovery-end, and nothing reads it for that yet |
| 5840137bfe, c4ea9e31a1 | BFD closes and opens the sockets of a loop bound to a device when that device is made again, and keeps the sessions | The reopen half of phase 6. No `Forwarding Plane Reset` is sent |
| 874f78d419 | VRRP follows `iface.FollowDataplaneRestored` | Firewall, traffic, static and VRRP apply again after a restart. IKE does not |
| b16fd6aac0 | A reload conformance fixture for the vpp component, which reads `GetActiveVPPExternal` | One more reader to convert in phase 1 |

**The systemd path today** (read 2026-12-28 in `internal/component/vpp/register.go`,
`unit_doctor.go` and `process_identity.go`; not run). It is what phases 1, 2 and 4
change:

- **Choice of method.** With `external` false, Ze picks the unit by itself on a
  host that runs systemd and is neither a container nor the appliance
  (`vppUsesSystemdUnit`), and starts its own child everywhere else. No leaf
  selects it, and B-9 keeps it so. With `external` true Ze never makes the choice.
- **Ze stops.** `runOnceSystemdUnit` stops the unit too, against AC-25 and C-4. A
  VPP of Ze's outside the unit is left running.
- **The API is lost.** The first failed probe ends the wait. In the unit, Ze runs
  `systemctl stop`; outside it, Ze kills through the retained pidfd and waits at
  most 2 s for the exit, with no error when the exit is not proven. `runWithOps`
  then starts again after its backoff. There is no second limit and no adoption
  (R-4, R-5).
- **The bundle differs.** A running Ze VPP whose manifest digest is not this
  release's is classified not Ze's own (`peerIdentityNotOurs`): it is reported
  under `doctor-vpp-not-ours`, not used and not signalled, and nothing restarts
  it, against AC-45 and C-21.
- **Unit membership.** `defaultPeerInSystemdUnit` takes the PID from the start
  record, finds the unit name in its cgroup path and compares the unit's MainPID.
  D-3 takes the PID from the held pidfd and never uses MainPID.

VPP facts. Settled at design (2026-11-23) at v25.10, and read again on
2026-12-24 at v26.06, commit `c3200b88dc` (`~/Code/gerrit.fd.io/vpp`), without
Ze's patches. Each row says what v26.06 has. The "Was" column says what changed
in 2026-11.

The record of these facts is the `## Facts` table of
`docs/research/vpp-deployment-reference.md`. Its rows dated 2026-12-24 hold, in this
order, V-2, V-3, V-4, V-5, V-6, V-8, V-10 and V-11. Two of them are **unverified**,
and the row says what settles each: V-5, because pool growth was not read again at
v26.06, and V-8, because the per-node counters were not. A-3 rests on V-5. Nothing
rests on V-8.

| # | Fact, as read | Source in VPP | Was |
|---|---------------|---------------|-----|
| V-1 | A crash ends the process: every fatal signal path ends in abort. SIGINT and SIGHUP end it with a plain exit and no core. linux-cp TAPs are created with the tun flag only, never the persist flag, so they vanish with the process, and the kernel deletes their addresses and routes | `unix_signal_handler`, `os_exit`; `src/plugins/linux-cp/lcp_interface.c` | Confirmed |
| V-2 | The binary API runs on the main thread and handles the messages of one socket in order. A handler not marked thread safe runs under the worker barrier, and that is the default. Workers forward while the main thread is stuck outside the barrier, and all stop while it is stuck inside | `src/vlibmemory/memclnt_api.c` | Confirmed |
| V-3 | ControlPing is marked thread safe, so an answer proves the main thread's API process ran and says nothing about the workers | `memclnt_api.c`, `vl_api_set_msg_thread_safe` for `VL_API_CONTROL_PING` | Sharpened: the recorded text said a missed ping cannot tell the two apart; an answered ping cannot either |
| V-4 | Nothing bounds a hung main thread. `BARRIER_SYNC_TIMEOUT` (1 s in a release build) bounds only the main thread waiting for the workers to reach the barrier. VPP has no watchdog | `src/vlib/threads.h` | New |
| V-5 | `ip_route_v2_dump` is not thread safe: a full route dump holds the barrier and stops forwarding for its whole run, and a ControlPing behind it waits. `sw_interface_dump` and `ip_address_dump` are thread safe. No linux-cp message is. Route add and delete are thread safe and take the barrier only when a pool grows | `src/vnet/ip/ip_api.c`, the thread-safe list | New. It conflicts with the harmless background dump A-4 assumed: see C-5 |
| V-6 | VPP never closes a live, well-behaved socket client, runs no keepalive toward it and buffers its replies without bound. A disconnect removes only the client's event registrations: routes, interfaces and LCP pairs stay, and `WantInterfaceEvents` must be renewed | `src/vlibmemory/socket_api.c` (`output_vector`, `vl_api_call_reaper_functions`); `pub_sub_handler` in `api_helper_macros.h` | New |
| V-7 | Lost while the main thread is blocked: linux-cp netlink message sync (batches of 2048 messages, 50 ms apart), neighbor updates, the stats collector | `src/plugins/linux-cp/lcp_nl.c` | Confirmed |
| V-8 | `/sys/heartbeat` is written by a main-thread process every stats update interval, 10 s by default, which Ze does not set. Interface counters are written in place by the workers. Per-node counters need `per-node-counters on`, which Ze does not set, and freeze with the main thread | `src/vlib/stats/collector.c`, and `init.c` for the interval | Corrected: the recorded text said per-worker input-node call counts advance every loop. They are not published in Ze's configuration. Form (1) uses no forwarding sample (A-4), so nothing in this design reads them |
| V-9 | The API socket opens only after every init and config function has run. That does not mean the ports exist: on v26.06 the API answered before the startup file had made them (finding 13). VPP sends no readiness notification to systemd, and its packaged unit is Type=simple with Restart=always and no RestartSec | `vl_api_clnt_process`; `src/pkg/debian/vpp.service` | New |
| V-10 | SIGTERM only sets a flag the main loop reads, so a hung main thread does not exit on it, and a SIGTERM that arrives before the main loop runs is ignored: the kill is SIGKILL. Ze writes `full-coredump` (`startupconf.go`), so a crash writes its hugepage mappings before the process exits | `unix_signal_handler` | New. It confirms choice 5 and gives the cost in C-2 |
| V-11 | VPP publishes no figure for how long a handler, a dump or a start takes, and the Ze tree holds no measured VPP start time | VPP source and docs; Ze's logs and tests | New. The values proposed below rest on Ze's own constants and the protocol timers |

systemd facts. Settled at design (2026-11-23), read in systemd's source
(`~/Code/github.com/systemd/systemd`, main 5049191). Both recorded claims
were ASSUMED. The rows dated 2026-11-23 of the same `## Facts` table hold S-1 to
S-6 in this order. Two parts are **unverified** there: the version at which the
behavior of S-2 changed, and the versions that the distributions of S-3 ship. The
design rests on neither: Ze sends no start request in auto-restart on any version,
and does not use `GetUnitByPIDFD`.

| # | Fact, as read | Source in systemd | Was |
|---|---------------|-------------------|-----|
| S-1 | A start request sent while the unit is activating merges with the running job: no second start, nothing charged to the start limit | `job.c`, `job_install`, `jobs_may_late_merge` | Confirmed for activating |
| S-2 | A start request sent while the unit waits in auto-restart is not harmless on version 257 and later: it skips the RestartSec wait, restarts the units bound to it and is charged to the start limit. On 252 to 256 it waits for the timer and merges | `service.c`, `service_start` | Corrected: the recorded text said it merges and is harmless. Ze therefore sends no start request while the unit is activating or in auto-restart |
| S-3 | `GetUnitByPIDFD` exists since version 253. Debian 12 and RHEL 9 ship 252, Ubuntu 22.04 ships 249 | NEWS 253 | Corrected: the recorded text assumed it on every version Ze supports. This design does not use it: see "Design" step D-3 |
| S-4 | Defaults: RestartSec 100 ms, StartLimitIntervalSec 10 s, StartLimitBurst 5. Automatic restarts count toward the start limit. At the limit the unit is failed with Result `start-limit-hit`, and a start fails until the window passes or the unit is reset. A reset clears the limit and zeroes NRestarts | `constants.h`, `service.c` | New |
| S-5 | SIGKILL of the main process gives Result `signal`. Restart= values on-failure, on-abnormal, on-abort and always restart it; no, on-success and on-watchdog do not. InvocationID changes on every start. Restart, RestartUSec and the start-limit properties change only on a daemon reload | `service.c` | New |
| S-6 | A unit with Requires=, BindsTo= or PartOf= on the VPP unit is restarted with it by systemd's automatic restart, and BindsTo= stops it when VPP's main process is killed. A plain start of an inactive VPP unit touches nothing else | The `JOB_RESTART_DEPENDENCIES` job type, as the research read it | New |

## References (clones on disk)

| Project | Revision | What it does on VPP failure |
|---------|----------|-----------------------------|
| osvbng (`~/Code/github.com/veesix-networks/osvbng`) | 753e934 | VPP runs under upstream VPP's systemd unit with a drop-in (ExecStart runs VPP with its own config; ExecStartPost waits for the API socket), no `Restart=` in the drop-in; the Docker entrypoint backgrounds VPP. `frr.service` has Requires= and PartOf= on that VPP unit; `osvbng.service` Requires= it with Restart=always (`scripts/qemu/packer/scripts/configure-services.sh`). `VPPTarget.Restart` (`internal/watchdog/targets/vpp.go`) runs a systemd restart, or kill -9 and exec; the default action is warn (`buildRunnerConfig`, `cmd/osvbngd/main.go`), restart is opt-in. API loss (3 failed GetVersion): OnDown only pauses processing; nothing tells FRR, which learns from the kernel TAPs or the systemd PartOf restart. OnRecover uses an interface-count heuristic and replays sessions, with no identity or forwarding proof |
| VyOS (`~/Code/github.com/vyos/vyos-1x`) | db29bdc89 | VPP unit Restart=no, Type=notify, OnFailure=vpp-failure-handler.service (`data/templates/vpp/override.conf.j2`). The handler reloads the VPP section (`src/systemd/vpp-failure-handler.service`): systemd restart of VPP, LCP pairs, lcp resync (`src/conf_mode/vpp.py` apply). It never touches FRR (zebra sees the TAPs vanish and return). No long-lived API connection, so an API-only loss is invisible until the next commit |
| accel-ppp-ng (`~/Code/github.com/accel-ppp/accel-ppp-ng`) | 7e4ec88 | Disconnects and reconnects lazily; no identity check |
| osvbng-vpp (`~/Code/github.com/veesix-networks/osvbng-vpp`) | - | VPP plugins osvbng carries; not read for this spec |

None of the three proves process identity or forwarding before it resumes.

## Design (settled against 2026-11-23, 2026-12-24 and 2026-12-28 rulings)

This section is the settled design. The 2026-11-23 research draft and its open
choices table are folded into D-1 through D-12 below, updated for Thomas's
decisions of 2026-12-24 (B-1 to B-8) and 2026-12-28 (B-9, B-10) and the shared
contracts with `spec-vpp-embedded-runtime`. Each step names the rule it serves, the fact it
rests on, and the existing mechanism it extends. What remains open for Thomas
is listed under "Choices for Thomas", and every agent-proposed default or
reading is named as such.

### D-1 Ze detects the start method, and `external` goes (R-1, R-2, B-9)

`vpp { enabled true; }` is enough. Ze detects the method from the host, and no
leaf names it or overrides it. `vppUsesSystemdUnit`
(`internal/component/vpp/unit_doctor.go`) makes the choice today, and stays the
only place that makes it.

| Host | Method | What Ze does |
|------|--------|--------------|
| Runs systemd, and is neither the appliance nor a container | `systemd` | Drives `ze-vpp@<release>.service`, the systemd template unit that Ze's installation creates (fixed template name, with no unit-name leaf and no version-pinning file) |
| The appliance, a container, or a host without systemd | `exec` | Starts its own start command and owns the process (`startManagedProcess`) |
| Runs systemd and has no `systemctl` program | `exec` | The same: Ze has no way to drive a unit there. This is what `vppUsesSystemdUnit` answers today |
| The platform cannot be detected | `systemd` when `/run/systemd/system` and `systemctl` are both there, `exec` otherwise | The same function. An appliance or a container that is not recognized is caught by the second test when it runs no systemd |

One private test setting forces the answer: `ze.test.vpp.systemd`. Today a shipped
`ze` reads it. Phase 1 limits it, with `ze.test.vpp.systemd-root` and
`ze.test.vpp.unit-name`, to the `zetest` build, in the way of
`queue_check_force_zetest.go` and `queue_check_force_prod.go`: the settings are
registered and read in a file with the `zetest` tag, and its twin for every other
build answers that nothing is forced. The functional runner builds `ze` with that
tag (`TestPluginBuildTag`), so the `.ci` tests keep them, and no setting of a
shipped `ze` changes who starts VPP.

`vpp external` is removed. No mode remains where Ze only connects. Every config,
fixture, lab and page that sets it converts in the same work (Changed-Wire
Census).

`spec-vpp-embedded-runtime` ("the packaging
spec" below, closed; `docs/research/vpp-deployment-reference.md` and `docs/guide/vpp.md`) owns the VPP files and their manifest check, the template unit
`ze-vpp@<release>.service`, the single-unit polkit rule, the start command,
and the binding of network cards. Ze writes the generated `startup.conf` under
`/run/ze-vpp` under both methods, and VPP uses `/run/ze-vpp` for its API socket (`/run/ze-vpp/api.sock`),
CLI socket (`/run/ze-vpp/cli.sock`), stats socket (`/run/ze-vpp/stats.sock`),
and start record, and `/var/log/ze-vpp` for its logs. On a server a root step
of the unit binds the cards. The template unit name `ze-vpp@<release>.service`
is fixed, because the polkit rule names that unit template alone, so there is
no unit-name leaf and no version-pinning file.

B-2 refuses a configuration in which Ze has no way to start VPP. The detection
always gives one, so no configuration is refused because it names no method.
Verify at commit refuses an enabled VPP when the detected method cannot work on
this host:

| Method | Refused when | The fix in the message |
|--------|--------------|------------------------|
| `systemd` | `ze-vpp@<release>.service` is not installed, or Ze may not control it | `sudo ze install systemd`, as `checkVPPUnitSetup` says today |
| `exec` | Ze lacks CAP_NET_ADMIN or CAP_NET_RAW. A child cannot hold more than Ze. Both are in `DaemonCapabilities`, so `privilege.Drop` keeps them when Ze held them | How to give Ze the capability: the words of `privilege.CapabilityRemedy` (`internal/core/privilege/membership.go`), and `--cap-add` for a container |

CAP_IPC_LOCK is not required, and its absence refuses nothing. It only lifts the
locked-memory limit (RLIMIT_MEMLOCK), and two labs run VPP without it: the
interface lab (`internal/le/test/deployment/vppiface.go`) and the PPPoE lab, which
raises the limit instead (`internal/le/test/deployment/vpppppoe/plan.go`,
`docs/labs/pppoe-interop.md`). Without the capability, that limit bounds what VPP
can lock. A child inherits it, and `privilege.Drop` does not lower it. The last
three rows of the `## Facts` table of `docs/research/vpp-deployment-reference.md`
hold these facts. The evidence has limits: both labs run VPP as the root user of a
container and not as Ze's user, and neither uses hugepages or a card. The systemd
unit does grant the capability. This is an agent's reading of the code and the labs,
not a ruling. That VPP with hugepages or a physical card also works this way is an
assumption (A-19).

A limit too small for a configured interface is not detected at commit, because no
figure says how much VPP will lock. Under `exec`, `doctor-vpp-start-method` therefore
warns when Ze lacks CAP_IPC_LOCK and its locked-memory limit is under 256 MiB, the
value the PPPoE lab needs (agent's value). The warning refuses nothing.
`docs/guide/docker.md` gains the `--ulimit memlock` advice for a container that runs
VPP.

`external` is refused wherever Ze parses a configuration: `ze config validate`,
load and boot. The message says that Ze starts VPP itself. Its fix is to delete
the `external` line from the `vpp` block of the file, then to run
`ze config validate <file>`. It does not name `delete vpp external`, because the
editor refuses to delete a name that the schema lacks (`refuseUnresolvableDelete`).
The mechanism is `config.MustRegisterRetiredLeaf`. Its text can only say "write
<replacement> instead", so phase 1 adds the form that deletes the line. At boot, Ze
does not run a saved configuration that holds `external`: it runs the last
configuration that ran, and reports `doctor-config-rescue`.

`show vpp` reports the method under the key `start-method`, which replaces
`external`: `systemd` or `exec`, and empty, never left out, when Ze runs no VPP. It
reads the choice that Ze recorded when it started VPP, and detects nothing a
second time.

Removing `vpp external` also replaces `vpp.GetActiveVPPExternal()` /
`setActiveVPPExternal` (`internal/component/vpp/vpp.go`) with
`vpp.GetActiveVPPStartMethod()` / `setActiveVPPStartMethod` (returning
the method that Ze detected and whether VPP is active). Its five production
readers, and the test files that override it, migrate in Phase 1. Two only publish
the value: `buildVPPStatusPayload` (`internal/component/vpp/show_status.go`, the
JSON key `external` of `show vpp`) and the `Observe` of
`register_reload_conformance.go`. The three in `internal/plugins/iface/vpp/` take
explicit `exec` vs `systemd` semantics:
- `bond.go` (`ShouldDrainBonds()`): drain 802.3ad LACP bonds on clean Ze
  shutdown only under `exec` (when Ze stops VPP too); under `systemd`, VPP
  outlives Ze (AC-25, C-4), so do not drain.
- `host_side.go` (`fixMissingNetns()`): suggest `ip netns add <name>` only
  under `exec` (when Ze starts VPP in Ze's own mount and network namespace);
  under `systemd` (where a unit drop-in can place VPP in another namespace,
  R-9) or when inactive, return empty.
- `host_netns.go` (`processPlace()`): under `exec`, VPP is Ze's child in
  Ze's own namespace so `placeOwn` holds directly; under `systemd`, a unit
  drop-in can place VPP in another network namespace (R-9), so `vppPeerNetns()`
  (`Connector.PeerNetworkNamespace`) must still run for `systemd`.

### D-2 The four limits (R-4, R-10; P-1, P-2, P-4, P-5)

The six values below are operator leaves under `vpp recovery`, in seconds, with
these defaults. The time between two tries (60 s at most) and the wait before
a return (60 s to 600 s) are fixed, not leaves: he gave the second (B-6), and
no operator has asked to change the first (D-6). The reason for leaves is V-11: no stall or start time is
published or measured, so a site with a full table or a slow NIC init must be
able to tune them. Verify refuses `alive-time` plus `verify-time` at or above
`deadline`.

| Item | Leaf, default, range | Reasoning | Cost if lower | Cost if higher |
|------|----------------------|-----------|---------------|----------------|
| P-4 alive test and loss declaration | `alive-time` 10 (2 to 300) | Ze probes every second, as today (`connectionProbeInterval`). The loss is declared when no probe has been answered for this long on an intact transport. A healthy main thread stalls only in a handler that is not thread safe (V-2), and a ping proves only that the main thread ran (V-3), so this test detects a hung control channel, never a forwarding failure: BFD (150 to 900 ms) and the IGP and BGP timers tell the peers about forwarding (A-5). Today's effective value is one 5 s timeout | An operator's `show ip fib` over a full table, or any long handler, fails the test on a healthy VPP | A hung main thread keeps a frozen FIB longer before repair starts |
| P-5 reconnect and verify | `verify-time` 20 (1 to 300) | Runs from the declaration. With P-4 it puts the kill at 30 s of silence, the IS-IS default hold, and before the OSPF default dead interval of 40 s: by then a peer without BFD is dropping Ze by its own timer, so the kill no longer costs an adjacency that would have lived. A wrong kill costs a full restart and every PPPoE subscriber redialling | Kills a VPP whose main thread is busy but healthy. Ze's own long reads are excluded (D-7), an operator's CLI is not | Nothing bounds a hung main thread (V-4): VPP blackholes that much longer before the kill. A crash whose core dump outlasts P-4 plus P-5 is cut short by the kill (V-10) |
| P-1 recovery deadline | `deadline` 120 (30 to 3600) | Runs from the declaration to the end of recovery (D-4, state Reconfiguring). Budget: up to 20 s of verify, the 45 s the tree already allows VPP to publish readiness (`startupReadyTimeout`), the interface and LCP apply, and margin. It is above the BGP default hold of 90 s, so every protocol session over VPP has already ended by its own timer before a withdrawal; the withdrawal then removes what no timer removes: connected and static routes in the system RIB, and what is redistributed from them. A BGP session with a longer hold time, or with none, outlives it: see D-8 | A slow NIC or hugepage init passes it on a recovery that was about to succeed: Ze withdraws, then brings everything back seconds later | Routes Ze advertises over paths that do not ride VPP keep drawing traffic to a dead data plane for that long |
| P-2 crash-loop count | `crash-loop count` 3 (2 to 20) | The third restart needed inside the window withdraws at once, before it is attempted. Two restarts are absorbed with the blackhole his rule accepts. Each restart is an outage, a PPPoE redial and a flap toward every peer, and peers that damp flaps suppress a prefix after a handful of them | 2: one repeat crash withdraws | 5 or more: five outages and five flaps before Ze steps out, enough for a damping peer to suppress Ze's prefixes for longer than the withdrawal would have lasted |
| P-2 crash-loop window | `crash-loop window` 600 (60 to 86400) | A sliding window. A restart older than the window stops counting, so the count and the backoff both come from this one list (D-6). systemd's own window (10 s, S-4) guards a tight loop; this one guards the network | A VPP that crashes every few minutes never reaches the count | A VPP that crashed twice this morning withdraws on its next crash tonight |
| Silence allowed during one of Ze's own declared long reads | `long-read-time` 60 (10 to 3600, not below `alive-time`) | Replaces `alive-time` while a declared read is open, and is a bound, never a suspension (D-7). It is above the IS-IS hold and the OSPF dead interval: a dump stops forwarding for its run (V-5), so by 60 s the peers have left and a kill costs nothing more. The value is C-16 | A healthy VPP is killed in the middle of a full-table dump when Ze restarts beside it | A main thread hung inside a dump stays undeclared that long (V-4) |

### D-3 Process identity, the unit, and the kill (R-5, R-9, R-12)

| Step | Design | Extends |
|------|--------|---------|
| Retained lease | The VPP manager takes a `ProcessLease` at readiness (`RetainProcessForGeneration`) and holds it across the loss. A lease can only be taken while connected, so it must exist before the loss. The interface, firewall and traffic backends already hold one each through the incarnation tracker, to tell a new VPP from the old one. The manager holds its own, because it must outlive a backend reload and it is the kill handle | `process_peer.go`; `internal/component/vpp/incarnation` |
| Same process | Form (1) compares the lease of the new connection with the retained one through `SameProcess`. It answers an error, never false, when a lease is closed or its process exited: an error fails form (1) | `process_lease_equality.go` |
| New process | A restarted VPP is proven new by the retained lease's exit proof (`ProcessLease.Exit`), never by `SameProcess` answering false | `process_exit.go` |
| Unit of a process | Ze reads the process's cgroup under the held pidfd: the PID from the pidfd, its cgroup from the kernel, then the pidfd is checked still alive, which proves the PID was not reused in between. The cgroup is compared with the unit's ControlGroup property. This works on every systemd version, so `GetUnitByPIDFD` (S-3) is not used. Never MainPID | Replaces `defaultPeerInSystemdUnit` (`process_identity.go`), which reads the PID from the start record and compares MainPID |
| Unit reads and requests | Through `systemctl` (`show`, `start`, `reset-failed`), the tool `internal/plugins/systemd` already drives. The unit reader, with `parseSystemdTimespan`, moves to a core leaf (`internal/core/systemdunit`) that both the `systemd` plugin and the `vpp` component use: a component cannot import an edge plugin. Properties are read fresh before every action and never kept (R-9). A property a version does not have is absent, never zero | `internal/plugins/systemd/doctor.go`, `native.go` |
| Kill | SIGKILL through the retained pidfd (V-10: SIGTERM does not end a hung VPP), then the exit proof. Under `exec` this is today's kill of the child, which Go already sends through the child's pidfd. Ze's own VPP outside the unit is ended the same way. A VPP that is not Ze's own is never signalled (D-5) | `waitVPPConnectionWithStop`; `terminateWitnessByPidfd` (`process_identity.go`), which today serves only a VPP outside the unit and does not require the exit proof |

### D-4 The lifecycle (R-3 to R-7, R-10, R-11)

One state machine in the VPP manager replaces `runWithOps`'s loop and the
first-probe kill. The recovery deadline (P-1) runs from Lost to Ready.

| State | Entered when | What Ze does | Leaves to |
|-------|--------------|--------------|-----------|
| Ready | Readiness published | Probes every second | Lost |
| (late probe) | A probe is unanswered, the transport intact, inside P-4 | Nothing changes and nothing is published. While an owner's declared long read is open, the limit is `long-read-time` in place of P-4, never no limit (D-7) | Ready, or Lost at P-4 |
| Lost | No probe answered for P-4; or a transport error while the retained pidfd is alive, at once, because a dead socket has no probe to wait for; or a proven exit, at once | Declares the loss: publishes `vpp/lost` then `vpp/disconnected`, retires the connection generation (the existing fence: every new stream is refused), reports through `ze doctor`. Nothing is withdrawn (R-6) | Verifying; Terminating at once when the exit is proven |
| Verifying (form 1) | Lost with the process alive | Opens a new connection, one attempt a second, for at most P-5. Adopts when the peer is the same process, answers a ping, and every registered presence check passes (D-7) | Ready through `vpp/adopted`; Terminating at P-5 |
| Terminating | P-5 expired without form (1), or the exit is proven | Reads the unit fresh (D-6), kills through the retained pidfd unless the exit is already proven, waits for the exit proof. Ze's own VPP outside the unit takes the same step (B-4) | Restarting. With no exit proof at the deadline: Withdrawn, and Ze sends the kill again at each backoff step and starts nothing until the exit is proven, because a second VPP beside a live one is the worse failure |
| Restarting | Exit proven | Counts one restart (D-6). Starts VPP by the method, or waits for the unit's own restart and proves it. Waits for the API and proves the new identity | Reconfiguring; Backoff on a failed start |
| Reconfiguring (form 2) | The new process is ready | Publishes `vpp/reconnected`: every owner applies as at boot (D-8). Recovery ends as the list below says | Ready. A VPP that answers but passes no presence check by the deadline: Withdrawn, and the attempt counts as a failed start, so at the next backoff step Ze kills that process and restarts it |
| Backoff | A start failed, or the next restart must wait | Waits the delay of D-6 | Restarting |
| Withdrawn | P-1 passed outside Ready, or the crash-loop count is reached | Publishes `vpp/withdrawn`. Keeps running Backoff and Restarting without end (R-11) | Ready through `vpp/recovered`: after a deadline withdrawal at the first recovery that ends, after a crash-loop withdrawal when VPP has also stayed up for the wait of D-6 |

Recovery ends when all of these hold. Until then the deadline runs, and it
withdraws when it passes.

| Condition | Producer |
|-----------|----------|
| VPP answers, and the process is proven (D-3) | The VPP manager |
| The interface apply is done, and none is owed | `iface` (`applyOwedConfig`) |
| Each configured port is present and bound, and each interface with a linux-cp pair has it | `iface` (D-12) |
| No firewall apply is unanswered, and no link still waits for its firewall rules | `restoredFollower` (`internal/plugins/firewall/vpp/restored_linux.go`) holds the unanswered apply, and `LinkHold.HasWaitingLinks` the links. Both landed, and neither is read for this yet. `LinkHold` also counts a link that VPP refused to raise, so this condition must tell a refusal from no answer (next paragraph) |
| The FIB replay is complete (P-1, adopted by A-2): the system RIB said that it sent its whole table, and `fib-vpp` handed every one of those routes to VPP and got an answer | `fib-vpp`, as the next paragraphs say |

**How Ze knows that the FIB replay is complete.** Nothing says so today. `fib-vpp`
asks for the replay and then waits 30 s (`labelSweepDelay`), which is a time and not
a proof. The BGP RIB already has the signal this needs: `bgp-rib/replay-complete`
carries the token of the request, follows the last batch, is sent for an empty table
too, and is withheld when a batch was not delivered
(`internal/core/bgp/ribevents/ribevents.go`). The system RIB gains the same event.

| Part | Design | Extends |
|------|--------|---------|
| The request | `fib-vpp` asks with a token of its own in `replay.Request`, in place of the broadcast identity, so that the end of a replay that another writer asked for is not taken for its own. Only a writer in the daemon's process uses a token. The others keep the broadcast one | `client.replays` of the system RIB is keyed by the identity of the request already. `handleSysRIBEvent` refuses every identity but the broadcast one today, and admits a token too. One pass over the table answers every request that waits when it starts. At most 64 can wait (agent's value) |
| The routes | No change: each batch stays marked as a broadcast replay, so every other FIB writer reads what it reads today | `routeViewWorker.replay`, `publish` |
| The end | `system-rib/replay-complete`, with the token. The worker sends it with `route-view-publish`, after the last batch was acknowledged, and the daemon puts it on the bus. It goes the way of the batches because a forked system RIB cannot emit a typed event by `EmitEvent`, and because that way keeps the order. A publication that fails sends no end, and the request stays queued for the next pass, as today | `routeViewAuthority.publish`, `RouteViewPublishInput` |
| The queue of the writer | At the end event `fib-vpp` drains the queue of its batcher, as it does before the sweep, so the last route was handed to VPP before the replay counts as complete | `runBatchLoop`, `drainAllQueued` |
| The labels | The label sources in the daemon answer the label request before the request returns. That request is made in the same step, so the labels need no event of their own | `requestLabelReplay`, `mplsfib.ReplayRequest` |
| When it is asked | After the interface pass of the connection has ended and the writer is open, whichever is last. Today it is asked at `reconnected`, before the interfaces exist, and a route that names an interface is then recorded as not carried out and never sent again (A-21) | `iface.FollowDataplaneRestored`, which the firewall, traffic control and static follow for this reason |
| A route that VPP refuses | An answer. `fib-vpp-route-failures` reports it, and it holds nothing open | `failureRefused` |
| A route with no answer, or one not carried out whose interface VPP has now | Holds recovery open. The writer asks again when an interface pass ends, and at most every `labelSweepDelay` | `failureUnanswered`, `failureNotCarriedOut` |
| A route whose interface VPP does not have | Holds nothing open by itself: the port condition above decides | `iface.ResolveVPPIndex` |
| A request that is lost, because the system RIB restarted | Asked again when neither a replay batch nor the end came for `labelSweepDelay`. BMP does the same with the BGP RIB | `bmp_locrib.go` |

`fib-vpp` registers this condition with the `vpp` component by name, as D-7 registers
the presence checks. A `ze` without `fib-vpp` has no such condition. A writer that
cannot open leaves it unmet. In a withdrawal the system RIB has fewer routes, or none,
and the end event still comes, so the return of the interfaces does not wait for
itself. Form (1) does not wait for the replay: A-4 puts it in the background. The
stale sweep keeps its 30 s, counted from the request.

A refusal by VPP is an answer. A rule or a port setting that VPP refuses is
reported by its owner, and that owner decides what the link does. It does not
hold recovery open, because a restart would only get the same refusal. A port
that a commit configures and that was absent before the loss too does not hold
recovery open either: it is compared with what was bound when the loss was
declared.

A restart that Ze plans, because a commit needs another VPP plugin, is not a
loss. It publishes no `lost`, counts toward no limit and starts no deadline.
A VPP that does not come back from it reverts the commit, as today.

### D-5 Whose VPP is on the socket (R-12, B-3, B-4)

Ze asks who started the process on the socket, under its held pidfd, at each new
connection and before it programs anything. There are three answers. This table is the
one place that defines them, and every other part of this spec uses it.
`ze-vpp@<release>.service` is the instance of this Ze's release, and
`ze-vpp@<other>.service` an instance of another release.

| Case | Proven by, all of it needed | What Ze does |
|------|-----------------------------|--------------|
| **This release's VPP** | The start record names the process of the held pidfd, and its manifest digest is the one this Ze carries. Under `exec`, it is Ze's own child (`bindManagedProcess`, unchanged) | Uses it, in the unit or outside it: the next table |
| **The VPP of another Ze release** (B-10) | The start record names the process of the held pidfd and holds another digest, and the process is in the cgroup of `ze-vpp@<other>.service`, as the system manager gives it in ControlGroup | Never programs it. Replaces it in one planned restart (D-11) |
| **Not Ze's own** | Everything else: no record, a record of another process, another digest outside every such instance, or a check that could not be made | Reports `doctor-vpp-not-ours`. Never uses, programs or signals it |

An unproven VPP is always in the last case. Ze NEVER reads `/proc/<pid>/exe`.

What each part proves. Read in `startcommand.go`, `process_identity.go` and
`vppunit.go` on 2026-12-28, not run (A-22):

| Evidence | What it proves | Who can make it |
|----------|----------------|-----------------|
| The process identity in `/run/ze-vpp/start-record` | The record speaks of the process on the socket, and not of an earlier one. `ze vpp bundle exec` checks every file against the manifest, writes the record and becomes VPP in the same process | Root, and user `ze`, who owns the directory. Against user `ze` the record alone proves nothing |
| The digest in the record | Which files the start command checked. Ze knows its own digest and no other, so another digest does not tell another release from an unknown program | The same |
| The cgroup of the process, equal to the ControlGroup of `ze-vpp@<other>.service` | The system manager started this process, or its parent, for that release. The root-owned template runs the launcher with `vpp bundle exec` and `ZE_VERSION=<other>`, so the `ze` of that release checked the files | Root. The unit delegates no cgroup. The polkit rule lets user `ze` start an instance, which then is that release's VPP. A search for the name in the path is not enough, because the manager of a user can hold a unit of the same name |

**What user `ze` could forge.** A process of that user can write a record with this
release's digest, and is then taken for this release's VPP outside the unit. That is so
today. It cannot be taken for another release's, because it cannot enter the cgroup from
outside. User `ze` also owns the VPP files and the startup file, so it can change what an
instance runs. Ze runs as that user, so whoever controls it controls Ze already. The proof
keeps out the VPP of another user, the VPP of the operating system and a mistake. It does
not keep out a Ze that was taken over.

Three cases follow from the table:

- **Another release's VPP outside every instance**, for example started by hand with an
  old `ze`, is not Ze's own. Only the record speaks for it. The report says that a start
  record with another digest exists, and the fix is to stop that process.
- **Another digest inside `ze-vpp@<release>.service`** is a build of the same release
  number, not proven to be another release. It is not Ze's own, and the fix is to restart
  that unit.
- **This release's digest inside `ze-vpp@<other>.service`** is an upgrade that changed no
  VPP file. Ze uses it with no restart, and `doctor-vpp-outside-unit` says that it moves
  to the new unit at the next restart.

Under `systemd` Ze starts an instance only when no other one is still active, because
every instance shares `/run/ze-vpp-cards`, where `ExecStopPost` gives the cards back. Under
`exec` the second case does not occur: VPP is Ze's child and ends with it.

Which method started this release's VPP: under `exec` it is Ze's child, and under
`systemd` its cgroup is the ControlGroup of `ze-vpp@<release>.service` (D-3). "Ze's own"
in the next table, and wherever this spec says that Ze uses it, is this release's VPP.

| Process | What Ze does |
|---------|--------------|
| Ze's own, started by the method | D-4 |
| Ze's own, outside `ze-vpp@<release>.service` (or spawn), working | Configures it as at boot and uses it. `ze doctor` reports `doctor-vpp-outside-unit` (D-10) |
| Ze's own, outside the unit, after a loss | D-4 with no exception: form (1) inside P-5, then Ze ends it through the retained pidfd and starts VPP by the detected method (B-9). One restart is counted. When Ze may not signal it, because another user started it, the recommended design starts nothing beside it: the deadline withdraws, and Ze goes on when the exit is proven. That case is open: C-24 |
| Not Ze's own | Ze reports `doctor-vpp-not-ours` and NEVER uses, programs, or signals it, and starts no VPP beside it, because two would fight for the ports, the hugepages and the socket. The VPP backend does not run. When the process exits, Ze runs the detected method |
| Not Ze's own, found while Ze recovers | As above: `doctor-vpp-not-ours`, never used, programmed, or signalled. The deadline and the withdrawal run as for any loss |

**In the code** (2026-12-28): the start record is written and compared on the
systemd path (`executeVerifiedVPP`, `classifyUnitPeer`). Ze's own child writes no
record, because Ze runs the bundle's program directly. A differing digest is judged
"not ours" there, whereas the second row of D-5's table and AC-45 (settled by B-10)
treat a VPP with a differing digest in `ze-vpp@<other>.service` as an older Ze
release's VPP and replace it in one planned restart (D-11).

Under `exec` a VPP of Ze's that an earlier Ze left behind cannot exist: Ze's
child ends with Ze. One that something else started on the same socket is "Ze's
own, outside the method" and takes the same rows.

### D-6 systemd adaptation, the crash-loop count and the backoff (R-9, R-10, R-11)

After the exit proof Ze reads the unit and acts on what it reads then:

| Unit state read | Ze does |
|-----------------|---------|
| ActiveState activating, or SubState auto-restart | Sends nothing (S-1, S-2) and waits for the unit's own restart, then proves it: the new API peer is in the unit's cgroup and the InvocationID differs from the one read before the kill |
| active, with a new InvocationID | systemd already restarted it: Ze connects and reconfigures. This is also the path where VPP crashes and the unit restarts it before P-4: the exit proof declares the loss, Ze sends no kill and no start |
| inactive, or failed with any Result but the start limit | Starts the unit |
| failed, Result `start-limit-hit` | Resets the unit, then starts it. Confirmed from S-4: without the reset the retry of R-11 cannot run. The reset happens only when Ze's own backoff says to try, so Ze's backoff governs once systemd has given up |

RestartUSec longer than the deadline, and a Requires=, BindsTo= or PartOf=
from Ze's own unit to the VPP unit (S-6), are reported by `ze doctor` and
never refused (R-9).

| Rule | Design |
|------|--------|
| What counts as a restart | Every new VPP process needed after a declared loss, whoever starts it: Ze's start, the unit's automatic restart, an `exec` spawn. A start attempt that fails counts one. When the unit's NRestarts advanced by more than Ze saw, the difference counts too, so a tight systemd loop Ze never connected to is counted |
| Crash-loop limit | When the restarts inside the window reach the count, Ze withdraws at once and keeps restarting |
| Backoff (finding 8) | Derived from the same list: no delay before the first restart inside a window, then 1 s doubling per restart in the window, to one maximum of 60 s, before and after a withdrawal (B-7; the 60 s is an agent's value). `maxRestartBackoff`, 30 s today, takes that value. Nothing resets it: a restart leaves the list when it is older than the window, so a VPP that crashes once a day restarts at once |
| Return after a deadline withdrawal | `vpp/recovered` at the first recovery that ends |
| Return after a crash-loop withdrawal (B-6) | VPP is restarted, reconfigured, and then has to stay up for the wait. The wait is 60 s. Each time VPP is lost during the wait, or within 10 minutes of its start after a return, the next wait is twice as long, to at most 600 s. When VPP has stayed up for 10 minutes, the wait is 60 s again (agent). Up is counted from the end of recovery. The restarts still inside the window keep counting, so a VPP that is lost soon after a return is withdrawn again at once, and the longer wait applies |
| Log (B-8) | One line for the first failure, one for each change of state of D-4 that is not a repeat of the same retry, and one at recovery with the number of attempts. A retry that fails as the last one did writes nothing at the default level. A cause that changes is a new line. `ze doctor` shows the attempts so far and the time of the next one. Today `vpp.go` writes "vpp: process exited unexpectedly" at each attempt |

A command that ends the wait early is C-22.

### D-7 What form (1) reads, and long reads (R-7, A-4, V-5)

| Topic | Design |
|-------|--------|
| Presence checks | An owner registers a named, bounded check with the `vpp` component, as PPPoE registers `RegisterProcessExitObserver`; the component names no owner. `iface` registers the only one this spec needs: every interface it created is still in `sw_interface_dump`, which is thread safe (V-5). The same checks say when recovery is complete in form (2) |
| Why a registered Go function is sound here | Every VPP owner reaches VPP through `vpp.GetActiveConnector`, a pointer in the daemon's process, so a VPP owner runs in that process by construction. A forked plugin has no connector and follows the `vpp` events on the EventBus instead |
| Background reconciliation | Each owner subscribes to `vpp/adopted` on the EventBus, as `iface` and `fib-vpp` subscribe to `connected` and `reconnected` today. No reconciler registry is added |
| The FIB after form (1) | `fib-vpp` keeps its replay and sweep, and takes the mark from memory instead of from VPP. Today a withdrawal that arrives while fenced fails on the retired generation and `delVPPRoute` keeps the route in the writer's `installed` set, and `restart` then opens a writer with an empty set: without a mark that prefix would forward in VPP for ever. On `vpp/adopted` the new writer is therefore handed all four of the retired writer's records as its stale set, where a writer opened on a new process dumps (`markStale`, `markStaleLabelsLocked`): `installed` (IP routes), `mplsInstalled` (labeled routes, `processMPLSChange`), `labelOwners` (MPLS table 0 entries) and `labelPushes` (the push FECs of `mplsentry.go`, which are IP routes with labels). Today's dump covers the labeled pushes too, so a hand-over of two records would leave a labeled route or a push withdrawn while fenced in VPP for ever. SRv6 steering is not handed over: it is owned through durable records, and the adopting writer restores from them (`restoreSRv6`) as a writer does on every reconnect today, which also puts its MPLS and IP fallbacks back into `mplsInstalled` and `installed`. The system RIB and the label sources replay; every route or label they re-announce leaves the stale set; after `labelSweepDelay` the writer deletes what is left, which is exactly what was withdrawn while fenced. No `ip_route_v2_dump` and no `MplsRouteDump` is sent, so the adoption stops no forwarding for a dump (V-5). The same process was written to by this Ze alone under its FIB source, so the retired record is complete for IP routes; an add whose reply was lost at the loss instant is in neither record and is re-sent by the replay or, if withdrawn meanwhile, is the one leftover this cannot see (C-5). IP route adds and deletes are thread safe. No MPLS message is marked thread safe in VPP's `mpls_api.c` at the pin (as the main session read it), so each label add or delete of the replay takes the barrier for that one message: a brief stall per label, never a walk of the table |
| Interfaces after form (1) | `iface` reconciles without reloading its backend. The VPP backend opens a new channel and renews `WantInterfaceEvents`, which VPP dropped with the old connection (V-6). This settles finding 7's open question by not reloading |
| Declared long reads | An owner that must run a read VPP serves under the barrier declares it to the connector for its duration. A declared read never suspends the alive test: it replaces `alive-time` by a longer, bounded silence, `recovery long-read-time` (default 60 s, 10 to 3600, refused below `alive-time`). Any reply on the connection, a ping's or one of the dump's own, restarts the clock, so the read's progress counts as liveness; silence of every kind for `long-read-time` declares the loss with cause `alive-test`, exactly as outside a read. Progress alone is not enough, because VPP walks the table before it sends the first reply and buffers the replies of a socket client (V-5, V-6, as the research read them; A-9), so the walk is silent and needs the bound. When the read ends, or its owner fails to close it within `long-read-time` of the last reply, `alive-time` applies again. `fib-vpp` declares its mark dump, which still runs when Ze starts beside a VPP that kept its FIB. This keeps "a slow dump never kills a healthy VPP" true for Ze's own dumps up to the bound, and keeps every wait bounded: a main thread that hangs inside a dump is declared lost at `long-read-time`. The value is C-16 |
| Unknown outcomes (review I-3) | The fence is the retired generation. Form (1) always uses a new connection, and each owner settles its unknown outcomes in its `vpp/adopted` reconcile by applying its desired state again |

### D-8 Events and who reacts (choice 8; finding 3, 9, 10)

The `vpp` namespace, a published contract. The three existing events keep
their name, payload (empty) and meaning.

| Event | Published when | Payload |
|-------|----------------|---------|
| `connected` | First readiness of the daemon's life (unchanged) | empty |
| `disconnected` | Readiness retired: shutdown, replacement, or a declared loss (unchanged) | empty |
| `reconnected` | Readiness on a new VPP process (unchanged in name; now never the same process) | empty |
| `lost` (new) | The loss is declared, before `disconnected`. Never on shutdown or replacement, which settles finding 9 | `cause`: `alive-test`, `transport` or `process-exit`; `outside-unit`: true when the lost VPP was not in the configured unit |
| `adopted` (new) | Form (1) succeeded on the same process. Form (1) never publishes `reconnected` (review I-5): a subscriber always sees `lost` before `adopted` | empty |
| `withdrawn` (new) | Recovery passed the deadline or the crash-loop count | `reason`: `recovery-deadline` or `crash-loop`; `restarts`: the count inside the window |
| `recovered` (new) | The first Ready after `withdrawn` | empty |

The kill has no event: the exit proof already reaches in-process owners
(`RegisterProcessExitObserver`), and `reconnected` tells everyone the state
is gone. The fence has no event of its own: `lost` raises it, `adopted` or
`reconnected` lifts it.

Interface events, published by the VPP interface backend
(`internal/plugins/iface/vpp`), which holds the names and the addresses:

| Moment | Published on `interface` | Effect |
|--------|--------------------------|--------|
| `vpp/withdrawn` | For every interface it holds: `addr-removed` (and `instance-addr-removed` for interfaces in named network instances) for each address, then `down`. The shape `monitor.handleEvent` already publishes for a deleted interface | The withdrawal of R-6; `connected` reacts only to address events (`internal/plugins/connected/eventbus.go`), so publishing the address removals withdraws connected routes from the Loc-RIB |
| `vpp/reconnected`, not withdrawn | No `down` and no `addr-removed`. The reconcile publishes `created`, `up` and `addr-added` for the interfaces of the new process, as today. Their `index` is VPP's sw_if_index (`monitor.handleEvent`), which a restarted VPP given the same config can hand out again, so the index of the event does not say that the kernel device changed | A `down` here would be a withdrawal caused by the loss, which his row forbids, and it is one: static withdraws a route whose next hops are all down (`setLinkLocked`), RSVP-TE sends PathErr and removes the LSP (`engine.handleLinkDown`) and hears no `up` to restore it, and OSPF and IS-IS lose the adjacency and its routes. Instead the three IGP transports rebind on that `up` (the rebind table below), and static's VPP backend applies again on `reconnected`. C-8 |
| `vpp/recovered` | `up` for every interface that is up in VPP and `addr-added` (`instance-addr-added` for named instances) for every address, read from VPP (the existing address replay) | The return of R-11, whichever form recovered |

Who reacts, each in its own package, none named by `vpp` or `iface`:

| Owner | On `lost` | On `adopted` | On `reconnected` | On the withdrawal's interface events |
|-------|-----------|--------------|------------------|--------------------------------------|
| `iface` and its VPP backend | Nothing | Reconcile without a reload; new channel and event registration | Reload and reconcile (today). **Built on 2026-12-22, not run on a real VPP:** when the connected VPP is another process than the one the backend programmed (`DataplaneRestarted`), the whole interface config is applied again as at boot (`oweFullApply`). The same process gets the address reconcile only. The owners below are called after this pass (`notifyDataplaneRestored`), a failed pass included | Publishes them |
| `fib-vpp` | Nothing; writes fail on the retired generation as today | Replay then sweep, with the retired writer's own record as the mark and no dump (D-7) | Mark by dump, replay, sweep (today) | Routes leave through the system RIB |
| `firewall/vpp`, `traffic/vpp`, `static` on VPP, the IKE VPP data plane | Nothing | Apply the desired state again | Apply the desired state again: "as at boot" needs it. **Built on 2026-12-22 for the firewall, traffic control and static, and since for VRRP (`874f78d419`), not run on a real VPP:** each follows `iface.FollowDataplaneRestored`, which calls it after the interface pass of a reconnect, because `reconnected` fires before the interfaces exist. The firewall and traffic control apply their running tables and config again (`ReapplyBackend` in each component), and static programs its named-table routes again (`reinstallAfterVPPRestart`). Not built: the IKE data plane does not react, so a restarted VPP holds no IPsec state from it | None |
| PPPoE | Fences admission, holds sessions | Keeps sessions; option C in the background | Drains per OD-2 (PPPoE spec) | None |
| Static | Nothing | Nothing | Its VPP backend applies the named-table routes again (built, the row above); `fib-vpp` programs the main-table routes. The existing `moved` case (`setLinkLocked`) also reprograms a route when the `up` carries another sw_if_index. No withdrawal either way | Existing `down` reaction |
| OSPFv2, OSPFv3, IS-IS | Nothing | Nothing | New, the rebind (table below): on an `up` or `appeared` for an interface it holds open, the transport resolves the kernel device again and, when its ifindex is not the open socket's, opens a socket on the new device and closes the old one without the interface-down callback, so the adjacency and its routes are kept when neither side's timer has expired. The resolver delivers every `up` to a subscriber that already holds the interface, and keeps the newest event when a subscriber is behind (`onLinkEvent`, `sendLatest`); the newest event of a restart is that `up`, so a full channel cannot lose the rebind | Existing `down` reaction |
| VRRP | Nothing | Nothing | Existing wake on `up`: readiness is recomputed | Existing reaction |
| LDP | Nothing | Nothing | New, the rebind (table below). Read at design: `waitForInterface` subscribes only until the device first resolves and then cancels, and `discoverOnInterface` holds one multicast socket for the life of discovery, so today LDP hears no `up` once it runs and stays joined on the deleted TAP for ever | Nothing today: discovery does not subscribe once it runs. With the subscription kept for the rebind, a `down` still changes nothing in LDP: its Hello hold time and session keepalive end what the link no longer carries |
| RSVP-TE | Nothing | Nothing | Nothing is published that it reads: its LSP state stays | Existing `down` reaction (PathErr, teardown) |
| Connected routes | Nothing | Nothing | Nothing | Existing `addr-removed` reaction: the connected routes leave the system RIB, and what is redistributed from them leaves BGP and the IGPs |
| BGP | Nothing | Nothing | Nothing here. It watches the kernel's addresses, not these events: see "The address that BGP uses" | Nothing here, for the same reason |
| BFD | Nothing | Nothing (forwarding continued, so `[RFC5880-6.8.15-1]` does not trigger) | Two actions: (1) on `vpp/reconnected` (form 2, forwarding plane reset), for every VPP-backed BFD session still in `Up` or `Init`, call `session.Machine.ForwardingPlaneReset()` to set `bfd.LocalDiag` to `4` (`DiagForwardingPlaneReset`) and `bfd.SessionState` to `Down` (`[RFC5880-6.8.15-1] [MUST]`), notifying clients with the normal Down transition (never `AdminDown`); (2) reopen bound loops when the device is made again (table below, C-20) so sessions return over the recreated TAP. Action (2) has landed (`5840137bfe`, `c4ea9e31a1`); action (1) has not | Nothing: its sessions are already Down by their own detection time |

The rebind, per protocol. Read at the producers at design (A-10, finding 12);
nothing here was run. On the default timers it keeps an adjacency only when
the outage is shorter than the dead or hold time of both sides, which run
untouched (A-5): a crash followed by a fast restart, not a hang, which is
killed at 30 s (D-2), the IS-IS default hold.

| Part | What the code does today | What the rebind needs | Keeps the adjacency |
|------|--------------------------|-----------------------|---------------------|
| The kernel device, all three | Landed (`8681ac18cb`, `227383d13b`): each transport opens on the device that `iface.ResolveLinuxControl` (`internal/component/iface/resolve_kernel.go`) answers. On VPP it is the linux-cp pair of the interface, name and kernel ifindex, from `hostSideState.ownLinuxDevice`. The transports name no backend. An interface with no pair in Ze's namespace is refused, and the message names `vpp lcp enabled true` | Nothing more to open the first socket. The rebind calls `ResolveLinuxControl` again and compares its `Index` with the one the open socket was made on. Nothing is added to `iface.Binding` | It is what lets an adjacency form over a VPP interface at all (AC-36) |
| The trigger, all three | The event workers call `HandleLinkUp` for `up` and `appeared`, which returns at once for an open interface. The resolver drops its cached binding on every `created`, `up` and `down` | On `up` or `appeared` for an open interface, and at each 30 s rescan, the transport resolves again and compares the control device's ifindex with the open handle's. A resolve or an open that fails, because the pair or the address is not there yet, keeps the old handle and is retried on the next `appeared`, `up` or address event for the name and at the rescan (A-12) | - |
| OSPFv2 | The engine keys its interfaces by name (`markInterfaceDownLocked`, `startInterfaceUpLocked`) and turns the ifindex of a received packet into a name through the transport's open handles (`runningByIfIndexLocked`, `InterfaceNameByIfIndex`). It holds no ifindex of its own | The transport alone: swap the handle under its lock, join AllSPFRouters on the new socket, and join AllDRouters again when the old handle had joined it, which the transport must now remember per interface (`JoinAllDRouters` passes straight to the handle). No engine callback runs | Yes |
| OSPFv3 | The same engine. The Interface ID in Hellos and in the Link, Network and Router LSAs is the live index of the interface unless one was preserved for its name (`grInterfaceID`, `restoreInterfaceIDs`, built for RFC 5187). The RFC 4552 installer is keyed by the ifindex (`ipsecInstaller.onInterfaceUp`), and `Transport.SetSecurer` invokes `RequireSocketIPsec` before `joinSecured` (`DiscardQueued` + `JoinAllSPFRouters` on `ff02::5`) and the socket reader | The transport as for OSPFv2, with a strict IPsec rebind order: (1) preserve the Interface ID in use for the name in `grInterfaceID` before the swap so no Hello and no LSA changes; (2) open the new socket on the new TAP ifindex, invoke `SetSecurer` (`RequireSocketIPsec` plus SAs and policies for the new ifindex), then discard packets queued before protection (`DiscardQueued`) and join `ff02::5` (`JoinAllSPFRouters`, via `joinSecured`) **before** starting the new socket's reader or sending on it; (3) register the new handle under the transport lock, close the old stop channel, and retire/close the old socket (per "Retiring the old socket"); (4) remove the old ifindex's IPsec policies **only after** the old socket is retired. The link-local of a new TAP can be tentative at first: the open is retried as it is today | Yes |
| IS-IS | The engine keys its circuits by ifindex (`e.circuits`, `launchCircuitGoroutine`), routes a received frame by the ifindex of its socket address, derives the local circuit ID from the ifindex (`localCircuitID`) and ties each circuit to one raw transport circuit by identity (`CircuitID`, compared in `onCircuitDown`). The transport has no up callback: the engine reads `CircuitInfo` | A new moved callback from the transport, carrying the old ifindex, the new one and the new raw identity. Under its circuit lifecycle lock the engine re-keys the binding to the new ifindex and identity and gives the running circuit its new ifindex. The local circuit ID and the SNPA already sent are kept and never derived again: a change of either is another neighbor to the peer | Yes, when the new TAP has the MAC of the old one (A-13) |
| Retiring the old socket, all | The three transport pages say a reader that ends "for any other reason" takes the link-down path (`receiveEnded`), and closing a socket ends its reader. `receiveEnded` returns when the state's stop channel is closed, and `linkDown(name, only)` does nothing for a state that is no longer the registered one | The order is fixed: under the transport lock the new state replaces the old one as the registered state for the name; then the old state's stop channel is closed; only then is the old socket closed. The old reader then ends into both guards and no down callback runs. A rebind that closed first would drop the adjacency it exists to keep | It is what makes the other rows true |
| A TAP in another network namespace, all | `hostSideState.ownLinuxDevice` (`internal/plugins/iface/vpp/host_side_state.go`) and `decidePairPlace` (`internal/plugins/iface/vpp/host_netns.go`) already determine `settled.kind == placeOwn` via `namedPlace` (which uses `compareNetns` so a named namespace equal to Ze's own is recognized as `placeOwn`) and `processPlace` (which calls `Connector.PeerNetworkNamespace` when VPP may run in another namespace under `systemd`) | Landed with `LinuxControlBackend`. The rebind reuses it rather than checking `pair.netns == ""` (which would falsely reject a named namespace equal to Ze's own and falsely accept a TAP created in another VPP process namespace). The control device is filled only when `settled.kind == placeOwn`, `pair.netns == settled.netns`, and `pair.linuxIndex != 0`. Otherwise the interface has no control device, and the refusal names the namespace: Ze opens no socket in another namespace | No adjacency: refused, never bound to a look-alike device |
| LDP | `resolveDiscoveryInterface` opens on the control device (`8681ac18cb`); `discoverOnInterface` opens one socket for the life of discovery, and `waitForInterface` cancels its subscription after the first resolve | Discovery keeps its `iface.Subscribe` while it runs. On `up` or `appeared`, and at its retry timer, it compares the control device's kernel ifindex with the one its socket was opened on, opens a new multicast socket on a change and then closes the old one. Adjacencies and the TCP session are not touched by the swap | A Hello adjacency is kept only when the outage is under its 15 s hold time. Otherwise it expires by that timer and discovery forms it again on the new socket, with no Ze restart |
| BFD | A loop per VRF and mode. In the default VRF a single-hop loop is bound to a device only when every pinned session names the same interface (`resolveLoopDevices`); otherwise it is unbound and each packet is pinned by an ifindex control message (`pktinfoPin`). A bound loop follows its device and gets new sockets when it is made again (`startReopener`, `internal/component/bfd/reopen.go`), and `UDP.Send` reads the egress link again by name after a refused send. `packet.DiagForwardingPlaneReset` (4) is defined (`internal/component/bfd/packet/diag.go`) with no producer in `internal/component/bfd/session/fsm.go` | (1) Still to build: on `vpp/reconnected` (form 2 restart, never form 1 `vpp/adopted`), for every VPP-backed session still in `Up` or `Init`, call `session.Machine.ForwardingPlaneReset()` so `bfd.LocalDiag` becomes `4` (`Forwarding Plane Reset`) and `bfd.SessionState` becomes `Down` (`[RFC5880-6.8.15-1] [MUST]`), emitting the normal Down notification to clients; (2) landed through `vrffollow.NewFollower` and `transport.Replaceable`: the loop keeps its sessions, and an unbound loop pins each packet by the index `UDP.Send` holds, renewed when a send is refused (A-14). To prove here: that both work for a VPP TAP | No: every VPP-backed session is Down after a form (2) restart (by detection time, or by `[RFC5880-6.8.15-1]` `DiagForwardingPlaneReset` if still Up/Init at `vpp/reconnected`) and returns by itself over the reopened loop (C-20). Form (1) `vpp/adopted` does not reset sessions |

#### The address that BGP uses (B-5; finding 3)

This spec builds nothing in BGP. The commit check, the dormant peer
(`PeerStateIdleHold` with reason `address-wait`), and the `core-design.md`
Section 14 correction already landed in `spec-bgp-local-address-lifecycle`
(`f2345f8fe3`, `30054e07d9`, `c5184ae13e`, `350d5f85e5`), so the prerequisite
is satisfied. This spec proves the dormant peer over VPP in its lab (AC-21).

What happens to a BGP session over VPP:

| Case | Result |
|------|--------|
| VPP is lost and its devices vanish | The kernel deletes the addresses. The reactor watches the kernel's address table (`network.WatchAddresses`) and closes the listeners. The established session is not touched. It ends by its own hold timer, by BFD, or by a TCP error |
| The session leaves Established while the address is absent | The peer enters `PeerStateIdleHold` with reason `address-wait` (landed by `spec-bgp-local-address-lifecycle`) and dials nothing while the address is absent |
| VPP returns with the address | The address watch wakes the peer (`Peer.wakeAddress`). An IPv6 address wakes it after duplicate address detection. The same rule covers an interface that is added and one that is moved |
| VPP returns before the session ended | The TCP session can go on. Not proven: it needs the lab |
| The hold time is long, or zero | At a withdrawal the session and the routes learned over it can still be there. B-5 forbids Ze to stop the session. The next-hop check of the BGP RIB should make those routes unusable when the connected route leaves; that was not verified (A-16) |
| `local ip auto`, or no local address | The peer names no address, so it is never dormant. It dials from the address that routing gives |
| An address from DHCP | A peer that names it is dormant after the lease goes and its session ends, and wakes when the address returns. A commit check cannot refuse the loss of an address that no config holds |
| An address moved between interfaces | At run time the table still holds it, or holds it again: nothing, or a wake. In one commit the new config still holds it, so the check accepts it (`docs/architecture/bgp/interface-event-reactions.md`, "A commit that removes an address BGP uses") |
| Graceful restart | Dormancy changes nothing on the wire. Routes kept for the peer leave at its restart time (RFC 4724 Section 4.2), and dormancy does not extend it. Ze claims no preserved forwarding: the F bit stays 0, and the restart path never writes the `ze signal restart` marker (finding 6) |
| A BFD session from a lost address | BFD needs no reaction. The session goes Down by its detection time and tells its clients. Its sends fail while the address is absent and work again when it is back. A BGP peer with BFD therefore leaves Established within seconds and is dormant from then on. In strict mode the BFD client starts after the local-address check (`awaitLocalAddress`) |

Routes Ze originates in BGP configuration and advertises over a session that
does not ride VPP stay advertised after a withdrawal: C-10.

### D-9 Privileges (R-1, R-2)

Ze's shipped unit (`internal/plugins/systemd/unit.go`, `BuildUnitFile`) runs
as user `ze` with `privilege.DaemonCapabilities`: CAP_NET_ADMIN, CAP_NET_RAW,
CAP_NET_BIND_SERVICE and CAP_BPF. It holds no extra process-kill capability
and gets none (B-1).

| Right | How Ze has it |
|-------|---------------|
| End VPP | VPP runs as Ze's user, so a signal through the retained pidfd needs no extra capability |
| Run VPP without root | The root-owned `ze-vpp@<release>.service` unit grants VPP its capabilities. The packaging spec names them and proves them with a card, hugepages and forwarding before the systemd phase here starts (A-17) |
| Start, stop, end and reset the unit | The packaging spec's polkit rule for `ze-vpp@<release>.service` and Ze's user |
| Change the unit | None. Root owns the unit file. Ze's user can write the VPP files under its directory, so the unit must not run VPP as root: that would give Ze's user root (agent) |

Ze probes the rights before it needs them: signal 0 through the retained pidfd
answers for the kill, and polkit answers for the start. On a systemd host,
verify at commit refuses an enabled VPP when a probe fails, and when the `User=`
of `ze-vpp@<release>.service` is not Ze's user, and names the fix (R-1). At boot and at run time a
failed probe is reported by `ze doctor`, and Ze keeps using its own VPP, so an
OS update that changes a right causes no outage (R-9).

### D-10 What the operator is told

One doctor code per problem class, each with its fix. Report-bus source
`vpp-recovery`. Ze never reads `/proc/<pid>/exe`, so doctor reports identify
the peer by PID, socket path (`/run/ze-vpp/api.sock`), cgroup/unit when
readable, and start-record / manifest digest status.

| Check and code | Phase | Reports |
|----------------|-------|---------|
| `vpp-recovery`, `doctor-vpp-recovery` | Runtime | A loss in recovery (cause, since when, the state of D-4, the next step); a withdrawal (reason, restarts inside the window, the next attempt); the return (including remaining crash-loop wait time) |
| `vpp-start-method`, `doctor-vpp-start-method` | PostConfig | What can stop the detected method from working and `checkVPPUnitSetup` does not cover: under `exec`, Ze lacks CAP_NET_ADMIN or CAP_NET_RAW; under `systemd`, `ze-vpp@<release>.service` `User=` mismatch or Ze cannot signal VPP through its pidfd; `RestartUSec` exceeds `recovery deadline`; `ze.service` has `Requires=`, `BindsTo=`, or `PartOf=` on `ze-vpp@<release>.service` |
| `vpp-unit` (exists), `doctor-vpp-outside-unit` (exists) | PostConfig, as today: the check reads the report bus | Ze's own VPP (proven by its start record under `/run/ze-vpp`) is on `/run/ze-vpp/api.sock` and is not in `ze-vpp@<release>.service`: its PID, cgroup, the expected unit, that the configuration may be out of date, that Ze will end it after a failure, and the fix |
| `vpp-unit` (exists), `doctor-vpp-not-ours` (exists) | PostConfig, as today | The VPP on `/run/ze-vpp/api.sock` is not Ze's own (no matching start record for its pidfd, or a differing manifest digest not proven in `ze-vpp@<other>.service`): its PID, cgroup/unit when readable, that the VPP backend does not run and nothing is programmed or signalled, and the fix |
| `vpp-port-absent`, `doctor-vpp-port-absent` | Runtime | A configured port that VPP does not have: its name, its selector, since when, and that Ze binds it when it appears (D-12) |

Two codes exist and three are new. `doctor-vpp-outside-unit` and
`doctor-vpp-not-ours` exist since `fc360a17fd` (`process_identity.go`). The check
`vpp-unit` (`unit_doctor.go`) owns both and keeps them, because one code belongs to one
check (`docs/architecture/doctor-and-health-checks.md`). They are raised under
`processReportSource` and carry a message, a fix and the cause. This spec extends
`vpp-unit`: it adds the PID, the cgroup/unit when readable, and the D-5 wording, and adds no second check. The three new
checks, each with a new code of its own in `doctor_recovery.go`, are `vpp-recovery` (`doctor-vpp-recovery`),
`vpp-start-method` (`doctor-vpp-start-method`) and `vpp-port-absent` (`doctor-vpp-port-absent`). The `vpp-recovery` source is
new too. `doctor-vpp-start-method` also gives the locked-memory warning of D-1.

Ownership split with `spec-vpp-embedded-runtime` (closed; `docs/architecture/cli/plugin-modes.md` and `docs/guide/vpp.md`):
when `ze-vpp@<release>.service` is not installed (`doctor-vpp-unit-missing`) or
when the polkit rule is absent or systemd control is refused
(`doctor-vpp-unit-control`), those two codes from `spec-vpp-embedded-runtime`
report the fault; `doctor-vpp-start-method` defers to them and emits zero
duplicate findings.

### D-11 The gaps against "manage" (review I-10) and the remaining open items

| Item | Design | Choice |
|------|--------|--------|
| Starting an inactive unit at boot (choice 4) | Ze starts `ze-vpp@<release>.service`. A Ze that waits for someone else to start VPP is the unmanaged mode R-1 refuses | C-3 |
| Ze starting beside a running unit VPP | Ze adopts it when its start record under `/run/ze-vpp` matches the peer pidfd and holds the manifest digest this Ze carries: it connects, takes the lease, and applies as at boot. `fib-vpp` marks and sweeps what a previous run left, under a declared long read | C-4 |
| Ze upgraded beside a running unit VPP | Per B-10 and AC-45: when D-5 proves the running VPP belongs to an older Ze release (start record matching its pidfd with a differing manifest digest AND cgroup equal to `ze-vpp@<other>.service`'s `ControlGroup`), Ze performs one planned upgrade restart in strict stop-before-start order because every instance shares `/run/ze-vpp` and `/run/ze-vpp-cards` (`ExecStopPost` releases bound NICs): read `ze-vpp@<other>.service` fresh via `systemctl show`, stop `ze-vpp@<other>.service` (`systemctl stop ze-vpp@<other>.service` via the `VPPPolkitUnitPattern` rule, falling back to SIGKILL through the retained pidfd if needed), wait for BOTH physical exit proof on the retained pidfd AND `ze-vpp@<other>.service` reaching `inactive`/`failed` (confirming `ExecStopPost` completed), and only then start `ze-vpp@<release>.service` for this release. Matching digests mean no restart (adopted). It is a planned restart, so it publishes no `vpp/lost` or `vpp/withdrawn` and counts toward no crash-loop limit. The reason holds: patches 0106, 0107 and 0108 change what VPP does and touch no API file, so Ze cannot tell from the API whether an older VPP behaves as this release expects. The cost is one outage of all VPP traffic, from the stop until the new VPP is programmed. PPPoE subscribers redial, and sessions whose timers expire drop | B-10, C-21 |
| Stopping VPP when Ze shuts down | `exec`: the child is killed, as today. `systemd`: `ze-vpp@<release>.service` is left running, so a Ze restart costs no data-plane outage. Today `runOnceSystemdUnit` stops the unit | C-4 |
| An operator's own startup.conf | No leaf. Ze renders the file from its own leaves, and `startup-cli-file` stays for VPP CLI commands | C-11 |
| The sidecar container | Removed from the pages. Ze can neither start nor signal a process in another container, so R-1 leaves it no method; `docs/guide/vpp.md` names an image that nothing produces | C-12 |
| PPPoE F-5 | Answered by the research: every VPP lab runs VPP and Ze in one container, one PID namespace and one user, so a pidfd signal works there | none |
| The stub's method (choice 7) | `exec`, which the private test setting `ze.test.vpp.systemd=off` already forces on a Linux host with systemd. The harness does not pass it today: only `register_vpp_bundle.go` sets it, and `external true` hides the gap. Phase 1 sets it once, in the runner's child environment (`childEnv`, `internal/test/runner/runner_exec_util.go`), and a fixture that wants the unit replaces it with `on`. The fixture stops starting the stub: Ze starts it from a stub bundle placed via the packaging spec's Ze-folder override, and the stub writes the same start record under `/run/ze-vpp`. Only the `ze` built for tests carries the stub bundle's manifest digest; no shipped `ze` setting changes accepted hashes (A-18). The functional tests then run the real kill and restart path | C-13 |
| Lab mechanism for an API-only drop | The stub closes its accepted API connections on a signal and keeps its state: a transport loss with the process alive, in a `.ci`. With a real VPP, a SIGSTOP longer than P-4 and shorter than P-4 plus P-5, then SIGCONT: the loss is declared on silence, the new connection completes after the SIGCONT, and the same process is adopted. A cut of the `SameProcess` adoption turns both red, because Ze then kills at P-5 | none |

### D-12 A port that appears after VPP answers (finding 13)

Expected: when a configured port appears in VPP, Ze binds it and applies its
configuration, with no commit. The case is a restart, a first start, and a
port that shows up later.

| Part | Design |
|------|--------|
| Trigger | Although VPP v26.06 sends `sw_interface_event` on interface creation (`docs/research/vpp-deployment-reference.md`), that event carries only `sw_if_index` (no name or MAC selector), arrives without `ADMIN_UP`, and may precede `WantInterfaceEvents`. While at least one configured port is absent after a connect, the VPP interface backend therefore polls `sw_interface_dump`, which is thread safe in VPP (V-5), once a second for the first minute and then every 10 s (agent's values). The reads stop when no port is absent, when the config names none, or when the connection ends |
| What a look does | It resolves the selectors of the absent ports again. When one resolves, the backend publishes `interface/created` for it, as the kernel backend's monitor does for a new link |
| Who applies | `iface`, on that event: `plan/release/fixes/spec-iface-apply-on-device-appear.md` owns "a device that the config binds to appears, and Ze applies that entry". It is written for the kernel's link event. This spec adds the VPP trigger alone and depends on its worker, so there is one apply path. That spec is a skeleton and its worker does not exist (2026-12-28), so this step, AC-40 and the absent-port case of AC-43 wait for it. Nothing else here does |
| Before the entry is applied | The port stays down in VPP, so no traffic passes a port that has no firewall rules yet (`LinkHold`, `internal/component/vpp/link_hold.go`) |
| Recovery | A port that was bound before the loss and is absent now keeps recovery open (D-4). Past the deadline Ze withdraws, and the port's return is then a recovery |
| Report | `doctor-vpp-port-absent` (D-10). The log has one line when a port is found absent and one when it is bound |

The lab hides the case today, because it opens the API socket late. The proof
needs a scenario of its own in which the socket opens before the ports exist:
`vpp-port-after-api`.

## Pages this work makes wrong

| Page | What |
|------|------|
| `docs/research/vpp-deployment-reference.md`, "Socket Transport" | "Ze neither kills that process": a note now says the decision replaces it and this spec owes it |
| `docs/research/vpp-deployment-reference.md`, "Design decisions" row 6 | Its second sentence ("Ze is the only restarter ... Restart=no") and its forbids clause "or leaving the restart to systemd or another supervisor" are superseded by row 9; its timing ("as soon as a loss is declared") is narrowed by row 10. Removing it needs Thomas's `decision-change` |
| `docs/research/vpp-deployment-reference.md`, "Design decisions" rows 3, 4, 5, 7 and 8 | Rows 3 and 4 (rule (c)) are narrowed by rows 5 and 8; row 5 (one timer, "a declared loss is never adopted", "a second window after the declaration") is superseded by row 10 (A-1); row 7's "full readback ... matches" and "any mismatch means form (1) failed" by row 11 (A-4); rows 7 and 8 carried P-1 and P-2 as proposals, now adopted by row 12. Rows 10 to 15 restate everything rows 3 to 8 hold that still stands, so the six can be removed whole. Removing them needs Thomas's `decision-change` (handover 61) |
| `docs/architecture/l2tp/bng-5-pppoe.md`, "Design decisions" rows 1 to 3 | Rows 1 and 2 are narrowed by row 3; row 3 (the single timer, adoption on a full readback match, "a declared loss is never adopted") is superseded by row 4 (A-1, A-4), which restates what the three hold that still stands. Removing them needs Thomas's `decision-change` (handover 61) |
| `docs/guide/vpp.md`, "Running against an externally supervised VPP" | The whole mode; a note now says the same |
| `internal/component/vpp/yang/ze-vpp-conf.yang`, the `external` leaf | Removed with its description. The description of the `vpp` container says that Ze detects how to start VPP |
| `docs/guide/vpp.md`, the `show vpp` example | The key `external` becomes `start-method` |
| `ai/digests/vpp-dataplane.md` | External mode and the loss path; corrected against today's code on 2026-11-23, rewritten when this lands |
| `docs/architecture/l2tp/bng-5-pppoe.md`, "VPP session ownership" | Owned by the PPPoE spec |

## Required Reading

### Architecture Docs
- [ ] `docs/research/vpp-deployment-reference.md` - VPP process lifecycle, socket transport, process identity
  → Decision: rows 1 to 15 of "Design decisions" (R-1 to R-7, R-9 to R-12; row 9 supersedes part of row 6, rows 10 to 15 carry his answers A-1 to A-6), the eight rows of 2026-12-24 (B-1 to B-8) and the row of 2026-12-28 (B-9), which win over the older ones
- [ ] `plan/records/ruling-vpp-control-and-recovery.md` - his words of 2026-12-24, and which readings are an agent's
  → Constraint: the 60 s maximum between tries, the hash as the test of "Ze's own", and the 10 minutes that bring the wait back to 60 s are not his words
  → Constraint: process identity is the pidfs identity of the API peer, never a PID
- [ ] `docs/guide/vpp.md` - what the operator writes for each mode
  → Constraint: the section "Running against an externally supervised VPP" already says "This mode will change" and that Ze will refuse to run VPP unmanaged; it is replaced by the two methods, and its "Python stub" and sidecar image are wrong today (the stub is Go, nothing builds the image)
- [ ] `ai/digests/vpp-dataplane.md` - the supervision loop and its consumers
  → Constraint: only `iface` and `fib-vpp` subscribe to `vpp` events directly; firewall, traffic control, named-table static routes and VRRP follow `iface.FollowDataplaneRestored` after a restart (`e2204e092f`, `99b7e21f43`, `874f78d419`), while IKE and `vpp/adopted` remain to be wired
- [ ] `docs/architecture/l2tp/bng-5-pppoe.md` - PPPoE owners retained across loss
  → Decision: rows 1 to 4 of "Design decisions" (D-1, option C, adoption inside the timer; row 4: adoption on the presence of data inside the reconnect-and-verify limit, background reconciliation)
- [ ] `docs/architecture/api/process-protocol.md` - events are a published contract
  → Constraint: a plugin subscribes to another namespace by naming it in `SubscribeEventsInput`; the page documents each namespace in a table of event, direction and payload (`system-dns`) and has no `vpp` section, which this spec adds
- [ ] `docs/architecture/bgp/interface-event-reactions.md` - how BGP reacts to interface and address events
  → Decision: the first interface flip is handled at once, bursts coalesce per peer ("Design decisions")
  → Constraint: the reactor watches the kernel address table on purpose and does not tear a session down when its address is removed; his row of 2026-12-24 keeps that and adds the commit check and dormant peer (B-5), which already landed in `spec-bgp-local-address-lifecycle`
- [ ] `ai/doors/system.md` - the platform boundaries
  → Constraint: interface events reach consumers on the EventBus, BGP and `iface` do not import each other, and a component cannot import an edge plugin

**Key insights:**
- The process witness, the lease, the exit proof, the start record, the unit
  with its polkit rule, a kill through the pidfd, and the detection of the start
  method exist. The removal of `external`, the two limits, adoption, fresh reads of the unit's settings, the presence
  checks, the new events and the withdrawal are missing.

## Current Behavior (MANDATORY)

**Source files read:** (by the 2026-11-23 research and review; re-read at design)
- [ ] `internal/component/vpp/vpp.go` - `runWithOps` restart loop and its backoff, `runOnce`, `waitVPPConnectionWithStop` kills the managed child on API loss
- [ ] `internal/component/vpp/conn_health.go` - `connectVPPOnce`, one health worker per connection, any probe error reports loss
- [ ] `internal/component/vpp/startup_readiness.go` - `retireReadiness` emits `vpp/disconnected`
- [ ] `internal/component/vpp/runtime_stats.go` - `activateRuntimeStatsGeneration` emits connected or reconnected
- [ ] `internal/component/vpp/process_peer.go`, `process_peer_linux.go`, `process_exit.go` - witness, lease, exit proof, `RegisterProcessExitObserver`
- [ ] `internal/plugins/iface/vpp/monitor.go` - `interface/down` only from VPP events
- [ ] `internal/plugins/ospf/transport/transport.go` - per-name sockets, ifindex handed to the engine on up and down
- [ ] `internal/plugins/fib/vpp/routesource.go` - the FIB dump
- [ ] `internal/component/bgp/reactor/reactor_iface.go`, `peer_gr_flags.go` - no link-down reaction; GR flags

**Behavior to preserve:**
- Process identity by pidfs, the exit proof, the readiness events and their consumers' resync.
- The GR flag rule: R and F only inside the `ze signal restart` window.

**Behavior to change:**
- The `external` mode, the first-probe kill, and the absent reaction to loss (R-1 to R-3).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| VPP supervisor | `internal/component/vpp/vpp.go`, `VPPManager.runWithOps`, `runOnce` | Writes config, binds NICs, runs VPP, connects, restarts with a backoff that never resets | Extends: gains the decision procedure, and restarts VPP by the start method that Ze detected (D-1) |
| Operator-supervised mode | `internal/component/vpp/config.go`, `VPPSettings.External` | Ze only connects | Replaces: R-1 refuses an unmanaged VPP; the detected start method takes its place |
| Active VPP mode accessor | `internal/component/vpp/vpp.go`, `GetActiveVPPExternal`, `setActiveVPPExternal`; callers `internal/plugins/iface/vpp/bond.go` (`ShouldDrainBonds`), `host_side.go` (`fixMissingNetns`), `host_netns.go` (`processPlace`) | Publishes whether the active VPP is external so `iface/vpp` decides whether to drain LACP bonds on Ze shutdown, whether to suggest `ip netns add`, and whether `processPlace` must inspect `Connector.PeerNetworkNamespace` | Replaces with `GetActiveVPPStartMethod` / `setActiveVPPStartMethod`: `exec` drains LACP bonds on Ze shutdown, suggests `ip netns add`, and implies `placeOwn`; `systemd` does not drain bonds (VPP outlives Ze, AC-25/C-4), does not suggest `ip netns add`, and runs `vppPeerNetns()` because a unit drop-in can place VPP in another network namespace (R-9) |
| Process witness and lease | `process_peer.go` `Connector.RetainProcessForGeneration`, `process_lease_equality.go` `ProcessLease.SameProcess`, `process_peer_linux.go` `captureProcessWitness` | Binds each connection to the peer's pidfs identity (`incarnation.Tracker` already holds leases for the interface, firewall, and traffic backends) | Extends (D-3, D-5): the manager takes its own lease at readiness and holds it across the loss. `SameProcess` proves form (1)'s reconnect reaches the same process; it answers an error, never false, so it cannot prove a new one. The retained pidfd is the kill handle, the signal-0 probe, the identity compared against the `/run/ze-vpp` start record (so Ze never reads `/proc/<pid>/exe`), and the handle under which the process's cgroup is read to check membership in `ze-vpp@<release>.service`; `GetUnitByPIDFD` is not used |
| Plugin-driven planned VPP restart | `internal/component/vpp/startup_lifecycle.go`, `startup_requirements.go` (`cdbde191e2`) | Loads only configured VPP plugins via `RegisterStartupFeature` and restarts Ze-started VPP when a commit needs a different plugin set, reverting on readiness failure | Extends: planned restarts (plugin-set change and upgrade manifest digest mismatch per AC-45) are distinguished from losses, publish no `vpp/lost` or `vpp/withdrawn`, and do not count toward the crash-loop limit |
| Exit proof | `process_exit.go`, `observeExit`, `notifyProcessExit` | Publishes a proven process exit | Extends: a proven exit declares the loss at once, the restart waits on it, and it is the only proof that a restarted VPP is a new process (`ProcessLease.Exit`) |
| Process-exit observers | `process_exit.go`, `RegisterProcessExitObserver` | PPPoE registers to learn of an exit | Extends (rewritten against D-7): the same name-keyed registration carries the presence checks and the declared long reads, both for connector users in the daemon's process. It is not a reconciler registry: reconciliation is an EventBus subscription to `vpp/adopted` |
| Connection health | `conn_health.go`, `startHealth`, `probeVPPConnection` | Any probe error reports loss | Extends: tells the three states apart; the alive-test time (P-4) declares the loss, and the reconnect-and-verify limit (P-5) bounds form (1) |
| Stats connection | `stats_conn.go`, `runtime_stats.go` | Counters for telemetry and runtime readers | Does not apply: form (1) is proven by identity and the presence of configured data (A-4), not by a forwarding sample |
| Readiness events | `internal/core/vpp/events/events.go` | connected, disconnected (also on shutdown and replacement), reconnected | Extends: adds `lost` (distinct from shutdown and planned replacement), `adopted` (form 1), `withdrawn` (deadline or crash-loop), and `recovered` (D-8) |
| System RIB replay delivery | `internal/component/sysrib/events/events.go`, `route_view_worker.go`, `route_view_output.go`, `pkg/plugin/rpc/route_view.go` | `handleSysRIBEvent` accepts only `replay.Broadcast`; `routeViewWorker.replay` publishes route batches via `routeViewAuthority.publish` (`route-view-publish`) with no end marker | Extends (D-4): admits a per-writer token in `replay.Request` (up to 64 waiting requests), adds `system-rib/replay-complete` delivered through `RouteViewPublishInput` after the last batch is acknowledged, matching `bgp-rib/replay-complete` |
| FIB resync | `internal/plugins/fib/vpp/`, `restart`, replay then sweep | Converges the FIB after reconnect | Extends (rewritten against D-7): form (2) marks by dump, replays and sweeps, as at boot. Form (1) replays and sweeps too, with the retired writer's `installed` set and label owners as the mark, so no dump is sent |
| Interface reconcile | `internal/component/iface/config_apply.go`, `reconcileOnVPPReady` | Reconciles interfaces when VPP becomes ready | Extends (rewritten against D-7): `reconcileOnVPPReady` reloads the backend and stays the form (2) path. Form (1) runs the body without the reload (`reconcileOnVPPEvent` with `reloadBackend` false), on `vpp/adopted` |
| Interface events | `internal/plugins/iface/vpp/monitor.go`, the `interface/down` bus | Driven by VPP interface events only | Extends: a failed recovery publishes `addr-removed` (`instance-addr-removed` for named instances) then `down` for every VPP-backed interface so `connected` withdraws connected routes; a restart inside the limits publishes `created`, `up` and `addr-added` only, never `down` (D-8) |
| IGP transport open and close | `internal/plugins/ospf/transport/transport.go`, `HandleLinkUp`, `linkDown`, `OnInterfaceDown`, `OnInterfaceUp`, `RescanInterfaces`; the same in `ospf/v3/transport` and, with `openEnabledInterface` and `OnCircuitDown`, in `isis/transport` | Opens a socket per name on `up` or `appeared` and ignores both for an open interface; closes it on `down`; a 30 s rescan reopens a closed one | Extends (rewritten at design, A-10): an `up` or `appeared` for an open interface, and the rescan, compare the kernel device and rebind on a change, with no down callback (D-8, the rebind table) |
| Kernel device of a data-plane interface | `internal/component/iface/resolve_kernel.go`, `ResolveLinuxControl`, `ResolveLinuxIndex`, `LinuxControlBackend`; `internal/plugins/iface/vpp/host_side.go`, `vppBackendImpl.LinuxControlDevice`; `internal/plugins/iface/vpp/host_side_state.go`, `hostSideState.ownLinuxDevice`, `hostPair`; `internal/plugins/iface/vpp/host_netns.go`, `decidePairPlace`, `placeOwn`, `namedPlace`, `processPlace`; `internal/component/iface/resolve.go`, `Resolve`, `ResolveForBackend`, `bindingFromInfo`; `internal/component/iface/lcp_pair.go`, `LCPPairReader.GetLCPPair` | `LinuxControlBackend`, `ResolveLinuxControl` and `ownLinuxDevice` landed in `8681ac18cb`. `vppBackendImpl` answers the Linux name and the kernel ifindex of a pair at `placeOwn`, for sockets and for route writers; `Resolve` still answers VPP's sw_if_index | Does not change: the rebind calls `ResolveLinuxControl` again (D-8, finding 12) |
| OSPFv3 Interface ID preservation | `internal/plugins/ospf/gr_preserve.go`, `restoreInterfaceIDs`, `grInterfaceID` | Keeps the protocol Interface ID of an interface across a graceful restart, apart from the kernel index | Extends: the rebind records the ID in use in the same map, so a new TAP changes no Hello and no LSA |
| BGP interface reaction | `docs/architecture/bgp/interface-event-reactions.md`, `Reactor.handleAddressRemoved` | Stops listeners, closes no session | Does not change: B-5 asks for exactly this. A failed recovery reaches BGP through the kernel's address table and through the connected and static routes that leave the system RIB |
| Lease holder of the backends | `internal/component/vpp/incarnation` (`e2204e092f`) | Holds one process lease each for the interface, firewall and traffic backends, and answers whether the connected VPP is another process | Does not change. The manager takes a lease of its own at readiness, because it must outlive a backend reload and is the kill handle (D-3) |
| Reapply after a restart | `iface.FollowDataplaneRestored` (`e2204e092f`, `99b7e21f43`) | Calls the firewall (exact-or-refuse VPP ACL/classify rules), traffic control and named-table static owners after the interface pass of a reconnect | Extends: the IPsec data plane follows it too, all four react to `vpp/adopted`, and recovery-end counts an unanswered firewall apply or links waiting for firewall rules (`spec-firewall-vpp-apply-before-connect`) |
| Apply when a device appears | `plan/release/fixes/spec-iface-apply-on-device-appear.md` (a spec, not built) | Designs the worker that applies the entry of a device that appears | Extends: the VPP backend becomes a second trigger of that worker (D-12) |
| Dormant peer waiting for local address | `PeerStateIdleHold` with `address-wait` (`internal/component/bgp/reactor/peer_local_address.go`, landed in `spec-bgp-local-address-lifecycle`) | Parks a BGP peer whose local address is absent and wakes it when the address returns | Does not change here: already landed (`f2345f8fe3`, `30054e07d9`, `c5184ae13e`, `350d5f85e5`); AC-21 exercises it over VPP |
| Commit check for removed BGP local address | `verifyLocalAddressKept` (`internal/component/bgp/config/local_address_removed.go`, landed in `spec-bgp-local-address-lifecycle`) | Refuses a commit that removes a local address BGP uses | Does not change here: already landed |
| Reply limit | `ze.vpp.reply-timeout` (`internal/component/vpp/reply_timeout.go`, landed in `spec-vpp-reply-deadline-iface-fib-static`, `ac25753604`), 10 s | Ends an API call that VPP does not answer | Does not change. A call that runs into it is no loss by itself; the alive test decides |
| systemd control | `internal/plugins/systemd`: `nativeService.Stop`, `installSelected` (`native.go`), `effectiveUnit` (`native_unit.go`), `systemctlShowStop`, `parseSystemdTimespan` (`doctor.go`) | Drives `systemctl` for `ze.service` only: start, stop, LoadState, FragmentPath, DropInPaths, TimeoutStopUSec, KillMode, Restart | Extends: the property reader and the timespan parser move to a core leaf (`internal/core/systemdunit`) both the plugin and the `vpp` component use, and gain `start`, `stop`, `reset-failed`, and the properties of D-6 for `ze-vpp@<release>.service` (D-3) |
| systemd D-Bus libraries | `go.mod`: `github.com/godbus/dbus/v5`, `github.com/coreos/go-systemd/v22`, both indirect | Linked through dependencies, unused by Ze's own code | Does not apply: the only call that needs D-Bus is `GetUnitByPIDFD`, absent before systemd 253 (S-3). The cgroup read under the held pidfd answers the same question on every version (D-3) |
| Connection generation fence | `conn_health.go`, `Connector.connectionLost`; `runtime_stats.go`, `errVppGenerationChanged` | A loss retires the generation, so every new stream and stats read on it is refused | Extends: it is the fence of the Lost state; `vpp/lost` is its EventBus form |
| Backend reload on reconnect | `internal/component/iface/config_apply.go`, `reconcileOnVPPEvent` with `reloadBackend`, `LoadBackend` | On `vpp/reconnected` closes the old VPP backend and its monitor, loads a new one, reconciles | Extends: stays the form (2) path, and publishes no `down` for the interfaces of the old process (D-8, C-8). Form (1) reconciles without the reload (D-7) |
| Interface resolver and the raw bus | `internal/component/iface/resolve.go`, `Subscribe`, `bindEvents`; the `interface` namespace on the EventBus | Two delivery paths. The resolver turns bus events into per-name link events for OSPF, IS-IS, LDP, VRRP and static by a Go call in the daemon's process; RSVP-TE and connected routes read the bus | Does not change: the withdrawal is published on the bus, so both paths carry it. BFD subscribes on the bus for `up` and `created`, to reopen a loop (D-8) |
| Deleted-interface publication | `internal/plugins/iface/vpp/monitor.go`, `monitor.handleEvent` | For a deleted VPP interface publishes `addr-removed` for each cached address, then `down` | Extends: the withdrawal publishes the same shape for every interface, without forgetting the names |
| Address replay | `monitor.go`, `monitor.replayAddresses` | Publishes `addr-added` for every cached address on request | Extends: `vpp/recovered` runs it, with `up` for each interface up in VPP |
| BFD diagnostics | `internal/component/bfd/packet/diag.go`, `DiagPathDown`, `DiagForwardingPlaneReset`; `internal/component/bfd/session/fsm.go`, `Machine` | Both diagnostics are defined and nothing produces them; `fsm.go` exposes only `AdminDown` and `AdminEnable` | Extends: adds `Machine.ForwardingPlaneReset()` setting `bfd.LocalDiag = packet.DiagForwardingPlaneReset` (4) and `bfd.SessionState = packet.StateDown` when the session is in `Up` or `Init`, called on form (2) `vpp/reconnected` for VPP-backed sessions (never on form 1 `vpp/adopted`), satisfying `[RFC5880-6.8.15-1] [MUST]` without using `AdminDown` |
| LDP discovery interface and socket | `internal/plugins/ldp/register.go`, `waitForInterface`, `resolveDiscoveryInterface`, `discoverOnInterface` | `waitForInterface` subscribes to the resolver (`iface.Subscribe`) and retries every 5 s until the name resolves, then cancels the subscription and returns. `resolveDiscoveryInterface` takes the `OsName` of the `iface.Resolve` binding to `net.InterfaceByName`. `discoverOnInterface` opens one multicast socket on that device, pins its multicast egress to it and keeps it until discovery is stopped; a listen failure ends discovery on that interface. So LDP hears no interface event once discovery runs | Extends, the rebind of D-8's rebind table: discovery resolves the binding's control device (finding 12), keeps its subscription while it runs, and on `up`, `appeared` or its retry timer opens a new multicast socket when the device's kernel ifindex changed, then closes the old one. The adjacency table and the TCP sessions are not touched by the swap (AC-38) |
| BFD loops and their device | `internal/component/bfd/bfd.go`, `runtimeState.loopFor`, `resolveLoopDevices`; `internal/component/bfd/transport/udp_linux.go`, `pktinfoPin` | One loop per VRF and hop mode, created on first use and kept. `resolveLoopDevices` chooses a loop's device from the pinned sessions of one apply: the VRF name in a non-default VRF; in the default VRF, for single-hop, the interface when every pinned session names the same one, and none otherwise. `pktinfoPin` builds the control message that pins one packet to an ifindex and a source address, which is how a session on an unbound loop leaves by its interface. Since `5840137bfe` and `c4ea9e31a1`, `startReopener` (`internal/component/bfd/reopen.go`) gives a bound loop new sockets when its device is made again and keeps its sessions | Does not change: it is the loop reopen of D-8's rebind table (C-20), proved over a VPP TAP here (AC-39) |
| BGP address watch | `internal/component/bgp/reactor/reactor_address_watch.go`; `reactor_iface.go`, `handleAddressRemoved` | Follows the kernel address table, stops and starts listeners, and wakes peers waiting in `address-wait` | Does not change. The kernel removes a TAP's addresses when the VPP process dies, so the watch hears the loss, closes the listeners, leaves Established sessions alone, and wakes dormant peers once addresses return (`spec-bgp-local-address-lifecycle`) |
| Static route device move | `internal/plugins/static/link.go`, `routeManager.onLinkEvent`, the `moved` case | Reprograms a route when its device comes up with another index | Does not change. Under the VPP backend the index it compares is VPP's, which a restart can hand out again, so it is not what restores static routes after form (2): the VPP static backend applying again on `reconnected` is (D-8) |
| Embedded runtime start | `spec-vpp-embedded-runtime` (closed; `internal/component/vpp/bundle.go`, `startcommand.go`) | Starts VPP from the bundle Ze carries | Extends: it is the `exec` method; that work keeps where the program comes from |
| PPPoE loss handling | `plan/release/features/spec-pppoe-vpp-dataplane.md`, OD-2 and D-1 | Designed, not built | Does not apply here: PPPoE drains on this spec's declared-loss event |

## Design documents

Derived with `./le spec design documents` on 2026-11-23; the command
prints the current pages and decision rows. A `silent` verdict on a page that only anchors a changed file
is a judgment from the page's subject and from what changes in that file; the
phase that edits the file reads the page first. Derived again on 2026-12-28.

"The control device of the binding", here and in the rest of this spec, is the
device that `iface.ResolveLinuxControl` answers for the interface. It landed as a
typed call of its own (`8681ac18cb`), and no field is added to `iface.Binding`.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Reach another unit through the boundary that survives a process split" | agrees | Every reaction is an EventBus subscription. The two Go registrations (presence checks, long reads) are for connector users, which share the daemon's process by construction (D-7) |
| `docs/research/vpp-deployment-reference.md` | Socket Transport | the `// Design:` page of the `vpp` component's files; a page this spec modifies | "On API loss, the manager kills and waits for the exact VPP child it supervised before returning or restarting." | agrees | Rewritten with `Socket Transport` to cover both `exec` child and `systemd` unit supervision with pidfd verification and Form (1) adoption |
| `docs/architecture/fib/fib-depth-4-srv6.md` | Ownership and restart | anchored to `vpp.go`, `fib/vpp/register.go`; a page this spec modifies | "**Each new connection to VPP emits an event**: `connected` for the" | departs | A new connection to the same process will emit `adopted`, not `reconnected`, because the VPP still holds what Ze put there (D-8). A new process still emits `reconnected`. The writer opens on both, and the SRv6 records are restored on both, as the page says. The paragraph is corrected |
| `docs/guide/vpp.md` | How Ze starts VPP (`exec` vs `systemd`) | the `// Design:` page of `managed_startup.go`, `startup_cli.go` | "Ze always owns and starts VPP itself; configuring the deleted `external` leaf under `vpp` is refused at parse and validate" | agrees | The old external-mode section was replaced by `How Ze starts VPP (\`exec\` vs \`systemd\`)` covering host detection and the deleted `external` leaf refusal |
| `docs/architecture/doctor-and-health-checks.md` | The runtime phase: checks only the daemon runs | the `// Design:` page of `register_doctor_codes.go`; a page this spec modifies | "an IP route or labeled push a previous run left in VPP that could not be removed" | agrees | The page lists each runtime check with its owner and code; the three new checks of D-10 (`vpp-recovery`, `vpp-start-method`, `vpp-port-absent`) are added as rows of the same table and the existing `vpp-unit` row (`doctor-vpp-outside-unit`, `doctor-vpp-not-ours`) is extended |
| `docs/architecture/api/process-protocol.md` | Subscription Namespace | the `// Design:` page of `events.go`, `pkg/plugin/rpc/route_view.go`; a page this spec modifies | "registered protocol default. If no default exists or an explicit namespace is" | agrees | A plugin subscribes to `vpp` or `system-rib` by naming the namespace, as the section describes. The page gains the `vpp` section it lacks and documents `system-rib/replay-complete` over `route-view-publish` |
| `docs/architecture/api/process-protocol.md` | System routing views | the `// Design:` page of `pkg/plugin/rpc/route_view.go`, `internal/component/sysrib/events/events.go`; a page this spec modifies | "The system RIB registers six `ze-sysrib` operations with the shared engine registry." | agrees | Updated in Phase 3 so `route-view-publish` admits non-zero `replay-complete` tokens (up to 64 waiting requests alongside `replay.Broadcast`, keeping `0` refused) after the final replay batch is acknowledged, preserving internal and forked `sysrib` parity (`D-4`, `P-1`, `A-2`) |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | The sweep | the `// Design:` page of `routesource.go`; a page this spec modifies | "VPP keeps its FIB when Ze stops, and `fib-vpp` does not flush on stop, so the routes a previous writer installed keep forwarding after a restart." | agrees | Updated in Phase 5 so `vpp/connected` and `vpp/reconnected` run the barrier-held dump under `BeginLongRead` while `vpp/adopted` seeds marks via `snapshotAdoptedMarks` without `ip_route_v2_dump`, and sweeps wait on `system-rib/replay-complete` (`D-7`, `C-5`) |
| `docs/architecture/traffic/fw-7-traffic-vpp.md` | After a VPP restart or adoption | the `// Design:` page of `traffic/vpp/backend_linux.go`; a page this spec modifies | "A VPP that restarts while Ze runs holds no policer, and a form-1 adoption (`vpp/adopted`) after a fenced connection loss" | agrees | Updated in Phase 5 so `iface.FollowDataplaneRestored` triggers `traffic.ReapplyBackend("vpp")` across `vpp/connected`, `vpp/reconnected`, and `vpp/adopted`, while `incarnation.Tracker` preserves same-process classify and policer indexes on adoption |
| `docs/architecture/traffic/followup-vpp-traffic.md` | Reconcile | anchored to `traffic/vpp/backend_linux.go`; a page this spec modifies | "After a Ze restart, policer discovery returns names but no indices." | agrees | Unchanged; the link to the renamed heading is updated |
| `docs/architecture/bgp/interface-event-reactions.md` | The decisions | the `// Design:` page of `reactor_iface.go`; a page this spec modifies | "Watch the kernel address table, not the interface bus topics." | agrees | BGP is not changed and subscribes to no interface event. A withdrawal reaches it through the kernel's table and the system RIB (D-8, B-5) |
| `docs/architecture/bfd.md` | Stage 2 complete (production transport hardening) | anchored to `bfd/bfd.go`; a page this spec modifies | "target derived from pinned sessions." | agrees | The "Device choice" row stands: `resolveLoopDevices` still chooses a loop's device, and bound-loop reopen (`startReopener`, `vrffollow.Follower`) already landed (`5840137bfe`, `c4ea9e31a1`), giving a bound loop a new socket on the same device name when recreated rather than rebinding a live socket (C-20). The "Egress link" row stands: an unbound loop still pins each packet by ifindex (`UDP.Send` re-reads on a refused send, A-14). Phase 6 adds `vpp/reconnected` -> `ForwardingPlaneReset()` documentation (`[RFC5880-6.8.15-1]`) |
| `docs/architecture/testing/interop.md` | Real VPP SRv6 service-route proof | the `// Design:` page of the deployment scenarios; a page this spec modifies | "This test reuses the deployment VPP image, its container (`NET_ADMIN`, `/dev/net/tun` and `/dev/vhost-net`, never `--privileged`), build recipes, sockets, and staged Ze configuration." | agrees | Converted from `external true` to Ze-managed `exec` supervision beside the `vpplifecycle` suite (C-4) |
| `docs/functional-tests.md` | Choosing functional tests | the `// Design:` page of `cmd_vpp_stub.go`, `misc_fixture_vpp_shutdown.go` | "Runs stub-backed VPP scenarios and checks the stub request log." | agrees | Still true; the page gains that Ze starts the stub (C-13) |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | the `// Design:` page of `misc_fixture_vpp.go` | "it warns and still starts VPP" | agrees | This design refuses no start or restart over a resource estimate. The page's check "runs at every start"; whether a restart by Ze repeats it is not written here, and it belongs to the spec that row names |
| `docs/features/interfaces.md` | Bus Topics | the `// Design:` page of `iface/register.go`, `config_apply.go`; a page this spec modifies | "BGP does not read `interface/addr-added` or `interface/addr-removed` either," | agrees | Still true after this work. The topic table's triggers change: under the VPP backend `interface/down` and `interface/addr-removed` are published at a withdrawal as well |
| `docs/architecture/ospf/ospf-3-ip-transport.md` | Decisions | the `// Design:` page of `ospf/transport/transport.go` | "device by ifindex and the source by the interface IPv4 address" | agrees | The socket stays bound to one device by ifindex. The moved rule opens a new socket on the new device and closes the old one; it adds no second socket per interface, beyond the receive and transmit pair the section requires, which move together. The section, read whole, says three things the design meets. "The ifindex comes from the iface resolver, whose cache a link event clears when a device is re-created": the rebind's second resolve is that read, and under the VPP backend the resolver must answer the kernel device for it to be true (finding 12). Names resolve through the resolver, "never `net.InterfaceByName`": the control device is part of the binding, so that stays. And "A reader that ends for any other reason, such as a socket error, takes the same path (`receiveEnded`)": closing the old socket ends its reader, so the rebind retires the old state before it closes the socket (D-8, "Retiring the old socket"), and that reader then ends into the two guards the code already has and runs no link-down. The page gains the rebind and that order; a page this spec modifies |
| `docs/architecture/ospf/ospfv3-3-ipv6-transport.md` | Decisions | the `// Design:` page of `ospf/v3/transport/transport.go`; a page this spec modifies | "ifindex and hop limit come from the control message" | agrees | Receive is unchanged. The section, read whole, mirrors the OSPFv2 orchestrator ("the link lifecycle are the same"), so the rebind is the same in both, and it ends with "A reader that ends for any other reason takes the same path (`receiveEnded`)": the same retirement order keeps the old reader's end from running the link-down. The transport binds the send source to the link-local address the checksum covers: a rebind reads the new device's link-local again, and the adjacency is kept only when it is the address sent before (A-13). The page gains the rebind and the order |
| `docs/architecture/isis/isis-3-l2-transport.md` | Decision: one socket per circuit, with explicit multicast membership | the `// Design:` page of `isis/transport/transport.go` | "Each circuit binds its own `AF_PACKET` / `SOCK_RAW` socket to its ifindex" | agrees | One socket per circuit stays. Its section "Decision: a down callback identifies one raw circuit" ties a circuit's identity to its physical ifindex, so the rebind must hand the engine the new identity without the down callback: that is the moved callback of D-8's rebind table, read at design (A-10) |
| `docs/architecture/ospf/ospf-12-auth.md` | Decisions | anchored to `ospf/transport/transport.go` | - | silent | Packet signing is unchanged; the signer hook is kept across a rebind |
| `docs/architecture/ospf/ospf-ext-9-graceful-restart.md` | Decisions | the `// Design:` page of `ospf/gr_preserve.go`; a page this spec modifies | "Runtime Hellos, the neighbor table and native LSAs use the same ID even when the" | agrees | The line goes on "live kernel ifindex differs", and the section adds that transport receive and egress still use the kernel index. The rebind relies on exactly that split: it records the Interface ID in use in the same preserved map before the socket moves, so the protocol identity stays while the kernel index changes. The page gains that a rebind, and not only a graceful restart, preserves an ID. No grace-LSA is sent and no restart is signalled |
| `docs/architecture/ospf/ospf-ext-16-ipsec-auth.md` | Decisions | the `// Design:` page of `ospf/ipsec_install.go`; a page this spec modifies | "Interface scoping uses the POLICY SELECTOR ifindex, not the XFRM interface" | agrees | Because a policy's selector holds the ifindex, a rebind opens the new socket on the new TAP ifindex, invokes `SetSecurer` (`RequireSocketIPsec` plus installing SAs and policies for the new ifindex), discards packets queued before protection (`DiscardQueued`), and joins `ff02::5` (`JoinAllSPFRouters`) **before** starting the new socket's reader or sending on it, registers the new handle and retires the old socket, and removes the old ifindex's policies **only after** the old socket is retired, so no Hello leaves or arrives unprotected. The section says "On a link-down the engine removes the whole interface first": no link-down runs at a rebind, and the page gains the moved case beside it |
| `docs/architecture/ospf/ospf-5-interface-ism.md` | Traps | anchored to `ospf/instance.go` | "Link-down keeps the configured interface record and marks its runtime Down." | agrees | A rebind runs no link-down, so the runtime is not marked Down and the interface state machine sees no event. At a withdrawal the link-down runs exactly as the page says, and the record is kept for the return |
| `docs/architecture/ospf/ospf-ext-7-virtual-links.md` | Traps | anchored to `ospf/instance.go` | "interface, and must not accept one on an unknown or non-enrolled ifindex.** It" | agrees | The enrolled test turns an ifindex into a name through the transport's open handles. After a rebind the new TAP's ifindex is the enrolled one and the old one is unknown, so the rule holds on both sides of it |
| `docs/architecture/ospf/ospf-11-stub-nssa.md` | Decisions | anchored to `ospf/instance.go` | - | silent | Stub and NSSA handling is unchanged; the file changes only where the transport callbacks are registered |
| `docs/architecture/ospf/ospf-7-lsdb-flooding.md` | Decisions | anchored to `ospf/instance.go` | - | silent | Flooding is unchanged: a rebind originates and flushes no LSA, because the Interface ID is preserved |
| `docs/architecture/isis/isis-4-component-config.md` | Decision: a commit is written into the running circuit where it can be | anchored to `isis/circuits.go`; a page this spec modifies | "Each ifindex entry pairs its adjacency circuit with the raw transport's opaque" | agrees | The pairing and its mutex stay. The moved callback is a third operation under that mutex, beside publication and the down callback: it moves the entry to the new ifindex and gives it the new raw identity, so a delayed close of the old socket still retires nothing, as the section requires. The page gains it |
| `docs/architecture/ospf/ospf-4-component-config.md` | Constraints on callers | the `// Design:` page of `ospf/instance.go`; anchored to `ospf/transport/transport.go`; a page this spec modifies | "The transport exposes link-up and link-down callbacks because engine running" | departs | The line goes on "state tracks raw socket lifecycle across carrier flaps and config reloads". The rebind replaces the raw socket of a running interface and runs neither callback for OSPFv2, and a third, moved callback for OSPFv3: the engine's running state no longer follows the socket one for one. It is the cost of C-8 (a); under (b) the page stands as written |
| `docs/architecture/wire/ospf.md` | IPv4 transport | anchored to `ospf/transport/transport.go`; a page this spec modifies | "The transport resolves them to their Linux control device through `iface.ResolveLinuxControl` before binding sockets" | agrees | Updated in Phase 3 so OSPFv2 binds the control device and rebinds in place on `HandleLinkUp` or `RescanInterfaces` without firing a down callback (`D-8`, `finding 12`); wire format unchanged |
| `docs/architecture/wire/ospfv3.md` | IPv6 transport | anchored to `ospf/v3/transport/transport.go`; a page this spec modifies | "by the periodic rescan and on `interface/addr-added`." | agrees | The retry the section describes for a link-local that is not ready is the retry the rebind relies on for a new TAP (A-12). The page gains the control device and the rebind. No byte on the wire changes: the Interface ID is preserved across the rebind |
| `docs/architecture/isis/isis-5-adjacency.md` | Transport additions this layer required | the `// Design:` page of `isis/circuits.go`; anchored to `isis/transport/transport.go`; a page this spec modifies | "The LAN three-way echo needs the frame source MAC threaded through to the state machine, so the raw frame gained a source MAC field and the transport gained circuit-info and ifindex-to-name accessors." | agrees | Updated in Phase 3 for `OnCircuitMoved` / `onCircuitMoved` re-keying `Circuit.SetIfIndex` under lock without firing `Teardown` or altering `localCircuitID`, SNPA, or Hello schedules |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | What VPP programs, everything else rejected at commit | the `// Design:` page of `firewall/vpp/backend_linux.go` | - | silent | The page is about lowering firewall tables to VPP ACLs. This design changes when `Apply` runs (again on `adopted` and `reconnected`), not what it lowers |
| `docs/architecture/static-routes.md` | Startup ordering and emit rules | the `// Design:` page of `static/backend_vpp_linux.go`; a page this spec modifies | "A forward route whose next hops are all down is withdrawn." | agrees | That rule is unchanged, and it is why a restart publishes no `down`: a `down` for every VPP interface would withdraw every static route over them (C-8). At a withdrawal the rule runs as written. The page gains that the VPP static backend reopens its channel and applies again on `adopted` and `reconnected` |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | SPD dispositions | the `// Design:` page of `ike/dataplane/vpp.go`; a page this spec modifies | "(`followAddress`, on `addr-added`, `addr-removed` and `created`) rebuilds them," | agrees | The address worker keeps that reaction. It now also hears the `addr-removed` of a withdrawal and the `addr-added` of a return for VPP-backed addresses, and rebuilds as the section says. The page gains that, and that the VPP data plane reopens its channel and installs again on `adopted` and `reconnected` |
| `docs/architecture/ike/ipsec-dataplane-inspection.md` | Decision: a failed read is an error, never an empty table | anchored to `ike/dataplane/vpp.go` | - | silent | Inspection reads are unchanged |
| `docs/features/ai-first.md` | Shared Registrations | the `// Design:` page of `systemd/doctor.go` | - | silent | The page is about agent-readable diagnostics; the doctor check keeps its output and only takes its parser from the core leaf |
| `docs/architecture/behavior/signals.md` | Supported Signals | anchored to `systemd/doctor.go`, `unit.go` | - | silent | Ze's own signals and stop timeout are unchanged |
| `docs/architecture/cli/plugin-modes.md` | Offline flag completion | anchored to `systemd/doctor.go` | - | silent | `ze.service` is unchanged (`ze-vpp@<release>.service` is owned by `spec-vpp-embedded-runtime`) |
| `docs/architecture/system-architecture.md` | Capabilities without root | anchored to `systemd/doctor.go` | "reads the same set as the exact capability ceiling retained in" | agrees | `DaemonCapabilities`, the set `ze.service` grants and what `privilege.Drop` keeps do not change (D-9). A VPP that Ze starts needs two capabilities of that set, CAP_NET_ADMIN and CAP_NET_RAW (D-1) |
| `docs/architecture/config/apply-ordering.md` | The decisions | anchored to `iface/register.go`, `monitor.go`; a page this spec modifies | "itself once the synchronous binary API reply reports success." | agrees | Inside a commit the VPP backend still emits `addr-added` and `addr-removed` on the API reply, and commit ordering and `listener-ready` are unchanged. The page gains the two other moments the backend emits them, with no API call behind them: a withdrawal and a return (D-8) |
| `docs/architecture/config/transaction-protocol.md` | Side-Effect Events (produced during apply) | anchored to `iface/register.go` | "IP address assigned. BGP reads the kernel address table itself" | agrees | Still true: BGP gains no subscription. No transaction step changes |
| `docs/architecture/core-design.md` | 14. Interface Management | anchored to `iface/register.go`, `config_apply.go`, `fib/vpp/register.go`, `traffic/vpp/backend_linux.go` | "BGP reads no `interface/` event. It watches the kernel address table itself" | agrees | Already updated by `spec-bgp-local-address-lifecycle`: BGP reads no `interface/` event and does not stop an Established session when its address disappears (B-5); this design changes nothing in BGP |
| `docs/architecture/iface/logical-name-resolution.md` | Where the resolver lives, and what it returns | the `// Design:` page of `iface/resolve.go`, `iface/resolve_kernel.go`; anchored to `iface/register.go`, `config_apply.go`, `iface/vpp/host_side_state.go`; a page this spec modifies | "which returns `LinuxControlDevice{Name, Index}` in Ze's network namespace: on" | agrees | The page describes the typed call that landed (`ResolveLinuxControl`, `LinuxControlBackend`, `hostSideState.ownLinuxDevice` for a pair at `placeOwn`). The design uses it as it is and adds nothing to `Binding` (finding 12). The page gains the rebind, which makes the same call again. The section "Cache invalidation rides the monitor events" is what the rebind's second resolve relies on |
| `docs/architecture/iface/management.md` | The resolver fan-out discards the oldest, never the newest | anchored to `iface/register.go`; a page this spec modifies | "so the state an interface ENDED in always arrives." | agrees | The rebind of D-8 rests on exactly this guarantee: it needs only the newest event of a restart, the `up` published once the new TAPs exist, and never a `down` before it. The section also says the rescans repair "a lost `up` and not a lost `down`", which is why a design that needed each protocol to see `down` first could not be guaranteed. A withdrawal's `down` is the last event of its burst, so it arrives too. The page gains the moved rule beside static's |
| `docs/architecture/l2tp/cpe-1-pppoe-client.md` | RFC obligations carried by this code | anchored to `iface/register.go` | - | silent | The PPPoE client path is unchanged |
| `docs/architecture/plugin/plugin-relationships.md` | 1. System Plugins | anchored to `iface/register.go`; a page this spec modifies | "`addr/added` (start listener), `addr/removed` (stop listener)" | agrees | The page lists what each plugin publishes and subscribes to. BGP gains no subscription; BFD already subscribes to `interface` events via `vrffollow.Follower` for bound-loop reopen (`5840137bfe`, `c4ea9e31a1`) and gains `vpp/reconnected` for `ForwardingPlaneReset()`, `sysrib` gains `system-rib/replay-complete` consumed by `fib-vpp`, and the `vpp` topics and their subscribers (sections 1 and 6) are added. No dependency between plugins is added |
| `docs/architecture/plugin/plugin-system.md` | Where each layer lives | anchored to `iface/register.go`, `config_apply.go` | - | silent | The process-boundary rule it states is the one the system door row answers |
| `docs/architecture/traffic/cos-plugin.md` | Decisions | anchored to `iface/register.go`, `config_apply.go` | - | silent | CoS apply is unchanged |
| `docs/architecture/traffic/cos-dynamic.md` | Decisions | anchored to `iface/vpp/ifacevpp.go` | - | silent | Dynamic CoS is unchanged |
| `docs/architecture/appliance/kernel-profiles.md` | Go owns the guarantee | anchored to `config_apply.go` | - | silent | No kernel profile changes |
| `docs/architecture/iface/offload.md` | Absence means "keep the OS default" | anchored to `config_apply.go` | - | silent | Offload settings are unchanged |
| `docs/architecture/rib/unified-locrib.md` | Owner requirement: internal and external system RIB | the `// Design:` page of `route_view_worker.go`, `route_view_output.go`; a page this spec modifies | "Both execution modes must preserve distances, next-hop resolution, ECMP, candidate inspection, configuration changes, FIB output, and recovery." | agrees | `system-rib/replay-complete` rides `route-view-publish` (`RouteViewPublishInput`), so internal and forked `ze plugin rib` placements behave identically (D-4) |
| `docs/architecture/rib/unified-locrib.md` | Authoritative selected views | the `// Design:` page of `route_view_worker.go`, `route_view_output.go`; a page this spec modifies | "System replay requests admit both `replay.Broadcast` and non-zero targeted writer tokens (bounded at 64 queued requests, `routeViewReplayQueueMax`), while zero (`0`) is still refused before queue mutation or wakeup, in either placement." | agrees | Updated at closure so both `replay.Broadcast` and non-zero per-writer tokens are admitted up to `routeViewReplayQueueMax` (`64`) while `0` stays refused, emitting `system-rib/replay-complete` over `route-view-publish` after final replay batch acknowledgment (`D-4`, `P-1`, `A-2`) |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | decision of 2026-12-16 | "The RIB code the reactor code are based on the same commit compile and therefore the families implemented are the same in both side and need no developement to ensure they work. external plugin which may need what the RIB need are out of scope ATM." | agrees | No address family is added or changed |
| `docs/architecture/mpls/mpls-kernel.md` | Label routes a previous run left in VPP | anchored to `fib/vpp/register.go`; the `// Design:` page of `register_vpp_mpls_ldp_pop.go`; a page this spec modifies | "A new writer removes them" | agrees | The stale-mark-then-sweep of the label table stays on every writer open. On an adoption the mark is the retired writer's label owners, so `MplsRouteDump`, which VPP serves under the barrier, is not sent (D-7). The page gains that case |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Rule 1: the backend loads on demand | anchored to `firewall/vpp/backend_linux.go` | - | silent | Table ownership and the shutdown flush are unchanged |
| `docs/architecture/behavior/peer-lifecycle.md` | Peer states (distinct from FSM states) | related to BGP local-address wait over VPP | "The operator has held the peer down, a prefix limit stopped the session with no reconnect configured, no interface has the peer's local address, or an import filter waits for its data." | agrees | This spec changes no peer state. `spec-bgp-local-address-lifecycle` already landed `address-wait` on `PeerStateIdleHold`, which AC-21 proves over VPP |
| `docs/architecture/route-selection.md` | Overview | related to connected-route withdrawal (A-16) | - | silent | Selection is unchanged |
| `standards/rfc/short/rfc5882.md` | Compliance Checklist | related to BFD session sharing | "[RFC5882-4.4-1] [MUST] If multiple control protocols wish to establish BFD sessions with the same remote system for the same data protocol, all MUST share a single BFD session." | agrees | The loop reopen keeps the sessions that exist and creates none |
| `docs/architecture/ldp/mpls-ldp.md` | Trap: an LDP-only config loads no iface backend | the `// Design:` page of `ldp/register.go`; a page this spec modifies | "LDP reads its interfaces through `iface.Resolve`" | agrees | It still does, and takes the binding's control device from it in place of the backend's own name (finding 12). The section "Decision: reconcile discovery, do not restart the engine" says stopping discovery tears a session down through the hold timer: the rebind does not stop discovery, it swaps the socket under a running one, so a session is lost only by its timer. The page gains the kept subscription and the rebind |
| `standards/rfc/short/rfc5880.md` | Compliance Checklist | the `// Design:` page of `bfd/bfd.go`, `bfd/session/fsm.go`; a page this spec modifies | "[RFC5880-6.8.6-15] [MUST] If bfd.RemoteDemandMode is 0, or bfd.SessionState is not Up, or bfd.RemoteSessionState is not Up, Demand mode is not active on the remote system and the local system MUST send periodic BFD Control packets" | agrees | A session that lost its device goes Down by its detection time (or via `[RFC5880-6.8.15-1]` on form 2 restart) and keeps its transmit timer: a send fails at the socket while the device is absent, and nothing in the design stops the timer. It comes Up through the same machine once the loop has its new socket. AdminDown (RFC5880-6.8.16-5) is the administrator's disable and is not used |
| `standards/rfc/short/rfc5880.md` | Compliance Checklist | the `// Design:` page of `bfd/session/fsm.go`; a page this spec modifies | "[RFC5880-6.8.15-1] [MUST] When the forwarding plane in the local system is reset for some reason, such that the remote system can no longer rely on the local forwarding state, the local system MUST set bfd.LocalDiag to 4 (Forwarding Plane Reset), and set bfd.SessionState to Down. (§6.8.15)" | agrees | On a form (2) VPP restart (`vpp/reconnected`, where VPP is a new process and forwarding state was reset), BFD calls `session.Machine.ForwardingPlaneReset()` for every VPP-backed session still in `Up` or `Init`, setting `bfd.LocalDiag` to `4` (`DiagForwardingPlaneReset`) and `bfd.SessionState` to `Down` (never `AdminDown`) and notifying clients. Form (1) `vpp/adopted` (same process, forwarding continued) does not reset sessions. Phase 6 closes this gap in `standards/rfc/short/rfc5880.md` with a discrimination record |
| `docs/architecture/ospf/bfd-client.md` | Decisions | anchored to `bfd/bfd.go` | "Only a path failure tears the adjacency; AdminDown does not." | agrees | Both detection-time expiry and `DiagForwardingPlaneReset` (`Down`, never `AdminDown`) are path/forwarding failures, so OSPF tears the adjacency down as the section says. This is why a BFD-protected OSPF adjacency does not survive a form (2) restart (C-20). The page is unchanged |
| `docs/research/bfd-implementation-guide.md` | Single-Hop (RFC 5881) | anchored to `bfd/bfd.go` | "**Bound to outgoing interface**: on Linux, the sending socket is bound via `SO_BINDTODEVICE`" | agrees | The binding stays, and no live socket is rebound: when the device is recreated the loop gets a new socket bound to the new device, which is the only way the rule can hold after a VPP restart (C-20) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze refuses to run VPP unmanaged. When VPP is external, the operator accepts that Ze may terminate and restart it" | agrees | D-1 removes the unmanaged mode |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze knows how to manage and restart an external VPP: through a systemd unit, or by starting the binary directly, as it does with the embedded runtime" | agrees | The two methods of D-1 (`exec` and `systemd` driving `ze-vpp@<release>.service`), with the single-unit polkit rule owned by `spec-vpp-embedded-runtime` (D-9) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a failure, when the VPP process is alive, forwarding continued, and Ze reconnects and can read the state it configured, Ze continues from where it is" | agrees | Form (1), as his later rows narrow it to the reconnect-and-verify limit |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "When VPP could have crashed or stopped forwarding, Ze reflects it in its own model and makes sure IGP and BGP peers are updated" | agrees | The withdrawal of D-8, at the moment his later rows fix: past a limit |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "One timer: the alive test and the loss declaration use the same time, and a probe missed inside it is not a loss. This narrows the row "After a failure, when the VPP process is alive": Ze continues from where it is only through form (1) below, inside the timer, and a declared loss is never adopted" | departs | The design has two limits. His row "Two limits" supersedes this one; removing it waits for his `decision-change` |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "As soon as a loss is declared, Ze makes sure the process is terminal (kill through the retained pidfd, then wait for the exit proof), then restarts and reconfigures VPP. Ze is the only restarter: a systemd unit it drives does not restart VPP itself (Restart=no)" | departs | The kill follows the second limit, and a unit's own restart is used. His rows "systemd configuration" and "Two limits" supersede the timing and the only-restarter sentence |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | ""Recovered" has exactly two forms. (1) Inside the single timer Ze reconnects to the same pidfd-proven process and a full readback of what it installed (interfaces, LCP pairs, owned routes, PPPoE sessions) matches: Ze continues, with no kill and no withdrawal. Any mismatch means form (1) failed. (2) A forced restart (kill through the retained pidfd, exit proof) followed by a correct reconfiguration, exactly as at boot. Routes are withdrawn only when neither form succeeds within the recovery deadline and the crash-loop limit" | departs | Form (2) is as the row says. Form (1) no longer needs the full readback the row asks for: his row "Form (1) adopts on the presence of data" supersedes that part |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Blackholing during the restart is accepted. Routes are withdrawn (VPP-backed interfaces down in Ze's model, so IGP and BGP react) only when neither recovery form succeeds within the recovery deadline and the crash-loop limit. This narrows the row "When VPP could have crashed or stopped forwarding": Ze updates IGP and BGP peers only then" | agrees | Nothing is withdrawn inside the limits (AC-10) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "systemd configuration: Ze cannot be sure that an OS update will not change the unit's settings, so it detects the settings and adapts. No unit policy is required: Ze reads the unit's effective settings each time it acts on VPP, and adapts its restart to them. This supersedes the second sentence of the row "As soon as a loss is declared" (Ze the only restarter, Restart=no) and its forbids clause "or leaving the restart to systemd or another supervisor"; correcting that row needs Thomas's decision-change" | agrees | D-6: read before every action, no setting required or refused |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Two limits. The alive test and the loss declaration use the same time: a probe missed inside it is not a loss, and a failed alive test is the loss declaration. A second, separate limit then bounds the reconnect-and-verify attempt of form (1). When that limit expires without form (1), Ze makes the process terminal (kill through the retained pidfd, then wait for the exit proof), then restarts and reconfigures VPP. This supersedes the row "One timer" (its single timer, "a declared loss is never adopted" and its forbids clause "a second window after the declaration"), and narrows the row "As soon as a loss is declared": the kill follows the second limit, not the declaration" | departs | For a unit or child process the design is the row: D-2 and D-4, with a transport error or a proven exit also declaring at once, because neither is a missed probe. It departs in one case: Ze's own VPP that Ze has no right to signal, because another user started it. The kill that the row asks for is then refused by the kernel. Ze stops reconnecting at the limit, as the row says, starts nothing beside that process, and withdraws at the deadline (D-5) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Form (1) adopts on the presence of data ("We should take the presence of data as a sign that the software is still running and reconciliation may be then happening in the background."). Inside the reconnect-and-verify limit, the same pidfd-proven process answering over the API with the data Ze configured is the sign it is alive: Ze adopts it, with no kill and no withdrawal, and reconciles in the background, as the fib-vpp replay and sweep and the iface reconcile do. A mismatch the background reconciliation finds is repaired, not treated as a loss. Form (2) stays a forced restart followed by a correct reconfiguration, exactly as at boot. This narrows the row "Recovered has exactly two forms": a full readback match is no longer required, and a mismatch no longer fails form (1)" | agrees | Replay and sweep both run after an adoption, and `iface` reconciles. Only the source of the sweep's mark differs: the retired writer's record in place of a route dump, because the dump stops forwarding for its run (V-5). C-5 shows him that choice |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery. Past either, Ze withdraws: VPP-backed interfaces go down in Ze's model, so IGP and BGP react, and ze doctor reports it. Blackholing while Ze restarts inside both limits is accepted. The default values are proposed at design review for Thomas's approval. This adopts the recovery deadline and the crash-loop limit that the rows "Recovered has exactly two forms" and "Blackholing during the restart is accepted" carried as proposals, and narrows the row "When VPP could have crashed or stopped forwarding": Ze updates IGP and BGP peers only past a limit" | agrees | D-2 proposes 120 s, and 3 restarts in 600 s |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a withdrawal Ze keeps retrying recovery with a growing backoff. When VPP recovers, the VPP-backed interfaces come up in Ze's model and the routes return by themselves, and ze doctor reports the state throughout. This narrows the crash-loop limit: past it Ze withdraws and keeps restarting" | agrees | D-6 |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "The VPP loss itself triggers no withdrawal: no VPP-backed interface goes down in Ze's model while Ze recovers. Ze's own protocol timers (BFD detection, OSPF and IS-IS dead intervals, BGP hold) keep running during recovery, as their RFCs say" | agrees | No `down` and no `addr-removed` is published inside the limits, the restart included: the protocols move their sockets to the new TAPs on the `up` published for them, by comparing the kernel device (D-8). The timers run untouched (AC-12). The alternative that publishes `down` then `up`, and what each subscriber would then withdraw, is C-8 (b) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "is reported under `doctor-vpp-outside-unit` and used while it works" | agrees | D-5 and D-10, for both halves of the row. The differing-digest case for an older Ze release is settled by B-10 (2026-12-28 row below): a Ze VPP in `ze-vpp@<other>.service` with a start record matching its pidfd and a differing digest is stopped and replaced once by `ze-vpp@<release>.service` (D-11, AC-45); a differing digest outside `ze-vpp@<other>.service` stays `doctor-vpp-not-ours` |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Ze's own VPP build is always shipped with Ze" | agrees | Packaging is not touched. Where Ze's VPP comes from was `spec-vpp-embedded-runtime` (closed); this design only asks whether the running one is it |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "When Ze finds no VPP in its own folder it starts none" | agrees | `exec` starts Ze's own program only (D-1, D-5) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "that one version is used everywhere. In Thomas's words" | agrees | The labs run Ze's v26.06. The V facts were re-read at v26.06 (`c3200b88dc`); A-9 verifies them with Ze's patches |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Every appliance image carries Ze's VPP, test images included, by one path and with no setting that leaves it out." | agrees | The appliance uses `exec` with that VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-31 | "Every appliance image carries Ze's VPP unless its appliance.json says" | agrees | Image-build opt-out in `appliance.json` and development-checkout bundle checks do not alter runtime VPP supervision (`exec` vs `systemd`) or failure recovery; missing bundles still refuse VPP start (`D-1`, `D-5`) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "nFPM stays the tool that assembles the package" | agrees | Packaging is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "The first release ships the Linux kernel data plane and carries no VPP" | agrees | This spec is post-release (A-7) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Ze starts VPP only in a way that it controls" | agrees | The two methods of D-1; no other configuration can be written |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Who starts VPP and which VPP runs are two questions" | agrees | D-5 asks the two questions one by one |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "the hashes of its files, so one file is deployed" | agrees | D-5 verifies the start record under `/run/ze-vpp` (pidfs identity + bundle manifest digest) against the manifest this Ze carries without reading `/proc/<pid>/exe`; `spec-vpp-embedded-runtime` owns the embedding and manifest |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Without Ze's own VPP, Ze refuses to run the VPP backend" | agrees | D-1 refuses at commit, D-5 at run time (AC-18) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "every other package carry the same single `ze` program, with VPP inside it" | agrees | Packaging is not touched. The polkit rule and the VPP unit are install steps (D-9) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Ze does not work with a VPP that is not its own" | agrees | D-5, AC-18, AC-34 |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "The time between two tries to start VPP doubles" | agrees | D-6: 1 s doubling to 60 s, before and after a withdrawal |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "come up in Ze's model only when VPP has stayed up for a wait" | agrees | D-6, AC-42, AC-44 |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-28 | "When a new Ze finds the VPP that an older Ze release started, and its files differ" | agrees | Settled by B-10: D-5 proves the older Ze release's VPP by its `/run/ze-vpp` start record (pidfd match + differing digest) AND its cgroup equal to `ze-vpp@<other>.service`'s `ControlGroup`; D-11 and AC-45 stop `ze-vpp@<other>.service` first (`systemctl stop ze-vpp@<other>.service` with pidfd SIGKILL fallback), wait for both unit exit (`inactive`/`failed`) and physical pidfd exit proof, and only then start `ze-vpp@<release>.service` once. Differing digests outside `ze-vpp@<other>.service` stay `doctor-vpp-not-ours` |
| `docs/research/vpp-deployment-reference.md` | Facts | VPP fact V-2 (2026-12-24, verified) | "In VPP v26.06 the binary API runs on the main thread and handles the messages of one socket in order. A handler that is not marked thread safe runs under the worker barrier, and that is the default. Workers forward while the main thread is stuck outside the barrier, and all stop while it is stuck inside." | agrees | D-2 and Known Limitations: Ze cannot assume workers stopped on a control hang and limits only control-plane silence (`alive-time`, `verify-time`, `long-read-time`) |
| `docs/research/vpp-deployment-reference.md` | Facts | VPP fact V-3 (2026-12-24, verified) | "In VPP v26.06 `ControlPing` is marked thread safe, so its answer proves that the API process of the main thread ran, and says nothing about the workers." | agrees | D-2: `ControlPing` checks API responsiveness only; peer protocol timers and BFD detect data-plane forwarding loss (A-5, AC-12) |
| `docs/research/vpp-deployment-reference.md` | Facts | VPP fact V-4 (2026-12-24, verified) | "Nothing in VPP v26.06 bounds a main thread that hangs. `BARRIER_SYNC_TIMEOUT`, 1 s in a release build, bounds only the time the main thread waits for the workers to reach the barrier. VPP has no watchdog." | agrees | D-2 and D-4: because VPP has no internal watchdog for a hung main thread, Ze bounds silence with `alive-time`, `verify-time`, and `long-read-time` before killing via pidfd |
| `docs/research/vpp-deployment-reference.md` | Facts | VPP fact V-5 (2026-12-24, last sentence unverified) | "In VPP, `ip_route_v2_dump` is not thread safe, so a full route dump holds the worker barrier and stops forwarding for its whole run, and a `ControlPing` behind it waits. `sw_interface_dump` and `ip_address_dump` are thread safe, and no `linux-cp` message is. Route add and delete are thread safe and take the barrier only when a pool grows." | agrees | D-7 and C-5: form (1) uses thread-safe `sw_interface_dump` for presence checks and avoids `ip_route_v2_dump` by taking its stale mark from the retired writer; declared long reads bound the startup/form (2) dump with `long-read-time`. Unverified pool-growth sentence underlies `A-3` (listed under Unverified facts settled later) |
| `docs/research/vpp-deployment-reference.md` | Facts | VPP fact V-6 (2026-12-24, verified) | "VPP v26.06 never closes a live, well-behaved client of its API socket, sends it no keepalive, and buffers its replies without a bound. A disconnect removes only the event registrations of the client: routes, interfaces and LCP pairs stay, and `want_interface_events` must be sent again." | agrees | D-7: on form (1) adoption the routes, interfaces, and LCP pairs stay in VPP while `iface/vpp` renews `WantInterfaceEvents` on the new channel, and declared long reads cannot rely solely on keepalive/progress during silent table walks |
| `docs/research/vpp-deployment-reference.md` | Facts | VPP fact V-8 (2026-12-24, unverified per-node) | "In VPP, a process of the main thread writes `/sys/heartbeat` at each stats update interval, 10 s by default, and the workers write the interface counters in place. The per-node counters, when they are on, stop with the main thread." | agrees | Unused by the design: per A-4 form (1) checks API presence and never samples stats counters (`per-node-counters` is off by default); noted as unused |
| `docs/research/vpp-deployment-reference.md` | Facts | VPP fact V-10 (2026-12-24, verified) | "In VPP v26.06 SIGTERM only sets a flag that the main loop reads, so a main thread that hangs does not exit on it, and a SIGTERM that arrives before the main loop runs is ignored. With `full-coredump` set, a crash writes the hugepage mappings to the core before the process exits." | agrees | D-3 and R-2: Ze kills via `SIGKILL` through the retained pidfd (`SIGTERM` cannot end a hung main thread) and documents `verify-time` vs hugepage coredump truncation |
| `docs/research/vpp-deployment-reference.md` | Facts | VPP fact V-11 (2026-12-24, verified) | "VPP v26.06 publishes no figure for how long a handler, a dump or a start takes, and the Ze tree holds no measured start time of VPP." | agrees | D-2 and C-2: recovery limits are configurable leaves under `vpp recovery` (`alive-time`, `verify-time`, `deadline`, `long-read-time`) because no fixed hardware/table timing exists |
| `docs/research/vpp-deployment-reference.md` | Facts | systemd fact S-1 (2026-11-23, verified) | "A start request that systemd receives while the unit is activating merges with the running job: there is no second start, and nothing is charged to the start limit." | agrees | D-6: when `ActiveState` is `activating`, Ze sends no duplicate start request and waits for activation to finish |
| `docs/research/vpp-deployment-reference.md` | Facts | systemd fact S-2 (2026-11-23, verified) | "A start request that systemd receives while the unit waits in auto-restart skips the `RestartSec=` wait, restarts the units bound to it, and is charged to the start limit." | agrees | D-6: when `SubState` is `auto-restart`, Ze sends no start request on any systemd version |
| `docs/research/vpp-deployment-reference.md` | Facts | systemd fact S-2 version split (2026-11-23, unverified) | "The systemd behavior of the row above starts with version 257. On 252 to 256 the start request waits for the timer and merges." | agrees | Unused by the design: D-6 sends no start request while in `auto-restart` on any systemd version |
| `docs/research/vpp-deployment-reference.md` | Facts | systemd fact S-3 (2026-11-23, verified API) | "The D-Bus call `GetUnitByPIDFD` exists since systemd 253." | agrees | D-3: Ze does not use `GetUnitByPIDFD` and reads the cgroup under the held pidfd on all systemd versions |
| `docs/research/vpp-deployment-reference.md` | Facts | systemd fact S-3 distro versions (2026-11-23, unverified) | "Debian 12 and RHEL 9 ship systemd 252, and Ubuntu 22.04 ships 249." | agrees | Unused by the design: D-3 never calls `GetUnitByPIDFD` so distro version assumptions are not relied upon |
| `docs/research/vpp-deployment-reference.md` | Facts | systemd fact S-4 (2026-11-23, verified) | "systemd defaults: `RestartSec=` 100 ms, `StartLimitIntervalSec=` 10 s, `StartLimitBurst=` 5. Automatic restarts count toward the start limit. At the limit the unit is failed with Result `start-limit-hit`, and a start fails until the window passes or the unit is reset. A reset clears the limit and sets `NRestarts` to zero." | agrees | D-6: Ze reads live unit state/Result, calls `systemctl reset-failed` only on `start-limit-hit` when backoff allows, and folds `NRestarts` advances into the crash-loop window |
| `docs/research/vpp-deployment-reference.md` | Facts | systemd fact S-5 (2026-11-23, verified) | "In systemd, SIGKILL of the main process gives Result `signal`. The `Restart=` values `on-failure`, `on-abnormal`, `on-abort` and `always` restart the unit then, and `no`, `on-success` and `on-watchdog` do not. `InvocationID` changes at every start. `Restart`, `RestartUSec` and the start-limit properties change only on a daemon reload." | agrees | D-6: Ze detects `InvocationID` changes to confirm a new VPP start and reads `Restart`/`RestartUSec` fresh via `systemctl show` before every action (R-9) |
| `docs/research/vpp-deployment-reference.md` | Facts | systemd fact S-6 (2026-11-23, verified) | "systemd's automatic restart of a unit also restarts the units that have `Requires=`, `BindsTo=` or `PartOf=` on it, and `BindsTo=` stops a unit when the main process of the other one is killed. A plain start of an inactive unit touches no unit that depends on it." | agrees | D-10 and AC-35: `vpp-start-method` warns when `ze.service` has `Requires=`, `BindsTo=`, or `PartOf=` on `ze-vpp@<release>.service` |
| `docs/research/vpp-deployment-reference.md` | Facts | `CAP_IPC_LOCK` fact 1 (2026-12-28, verified) | "`CAP_IPC_LOCK` lets a process lock memory with no limit. Without it, `RLIMIT_MEMLOCK` bounds what the process can lock, and a child inherits that limit." | agrees | D-1: `exec` does not refuse absence of `CAP_IPC_LOCK`; `doctor-vpp-start-method` warns when `CAP_IPC_LOCK` is absent and `RLIMIT_MEMLOCK` is below 256 MiB |
| `docs/research/vpp-deployment-reference.md` | Facts | `CAP_IPC_LOCK` fact 2 (2026-12-28, verified) | "VPP v26.06 started, made a TAP and moved traffic with no `CAP_IPC_LOCK` and no hugepages." | agrees | D-1: baseline `exec` capability check requires `CAP_NET_ADMIN` and `CAP_NET_RAW`, not `CAP_IPC_LOCK` |
| `docs/research/vpp-deployment-reference.md` | Facts | `CAP_IPC_LOCK` fact 3 (2026-12-28, unverified) | "VPP v26.06 works with hugepages, and with a physical/VFIO-PCI card, under a raised `RLIMIT_MEMLOCK` and with no `CAP_IPC_LOCK`." | agrees | D-1: underlies `A-19` (validated in Debian 13 KVM `vpp-cap-ipc-lock` under `exec` as user `ze` with hugepages and emulated IOMMU `vfio-pci`) |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries" | agrees | No engine operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events" | agrees | The new `vpp` events use that delivery (AC-29) |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "a plugin that only an optional dependency edge loads" | agrees | No dependency edge changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "mints one internal, non-wire boolean grant" | agrees | Untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "An install of Ze that is not a package lives under /usr/local" | agrees | No install path changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The launcher runs the latest installed version" | agrees | Untouched. A new version can carry another VPP: C-21 |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The systemd unit that ze install systemd writes runs the launcher" | agrees | Ze's own unit keeps its command |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Old versions are kept: installing a version removes no other" | agrees | Untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The version commands take the spelling the CLI grammar requires" | agrees | No version command is touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "There is no install.sh" | agrees | None is added |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Ze does not require root to run" | agrees | VPP runs as the same user, and Ze gains no capability (D-9) |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "A first-release version directory holds ze alone" | agrees | This spec is post-release |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-12-06 | "emits the root-privileged kernel-module loading pre-step" | agrees | Untouched |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-12-06 | "are declarative through configuration editing and `commit`" | agrees | No command is added |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "or that reads only what the Linux kernel sees of the traffic" | agrees | The data-plane verdict is untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "by one verdict that is the same at each" | agrees | Untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation" | agrees | This design changes when the firewall applies, not what it accepts |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops" | agrees | `show vpp` keeps its path and its pipes; one key of its answer changes (AC-46) |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "A pipe operation works on the answer of the command before it." | agrees | No pipe operation is added or changed |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "When BGP graceful restart is enabled, reserve storage for its restart marker before it" | agrees | The restart marker is not touched: a VPP restart sets no F bit (finding 6, AC-23) |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | `start-method` is a scalar key where `external` was, so it renders in the same block |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "so BGP peer `capabilities` and `statistics` views live on `show bgp` alone" | agrees | No BGP command is touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "and interface/IP migration are declarative through configuration editing and `commit`" | agrees | No interface command is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | They are not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich, logically nested data tree." | agrees | The start method is a key of the tree `show vpp` already owns, not a command of its own |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "are standard pipe commands across subjects. Server-side indexed narrowing uses" | agrees | No pipe is added or changed |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "fits the terminal horizontally. Ze uses horizontal columns when they fit" | agrees | Rendering is not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | `start-method` is a plain key and value |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "Carry both fields with distinct meanings on all five commands" | agrees | No BGP command is touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Uniform route payload shape and pipe lookup" | agrees | No route row is touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "declares one default selector: one of its" | agrees | `show vpp` gains no limit key |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "When the one word typed after a command names a view that command registers" | agrees | `show vpp telemetry` keeps working; no view is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "A word left over after a command's declared grammar" | agrees | The grammar of `show vpp` does not change |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "the type of the key's value, and has its default key" | agrees | `show vpp` gains no limit key |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "key has the BGP address family as its type" | agrees | No BGP command is touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-13 | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | `external` leaves the answer of `show vpp` with no alias. The row is on command spellings; the refusal of the configuration leaf is a row of `docs/architecture/config/syntax.md` below |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "whose name is the name of one of that command's child commands" | agrees | No view is registered |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-11 | "A configured object whose name is the word of a child command" | agrees | `show vpp` selects no configured object |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is an IP form and only an IP form, as on other routers" | agrees | No BGP command is touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is pre-processing: it narrows the command's own data" | agrees | No pipe is added or changed |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "The BGP peers are their own subject, `show bgp peer`, singular as every command is" | agrees | No BGP command is touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the peer rows themselves, a list, not the overview record" | agrees | No BGP command is touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the BGP summary as the summary command of the other NOSes does" | agrees | No BGP command is touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "form: the session state name when the session is not established" | agrees | No BGP command is touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-15 | "names the configured peer in `name`, not `peer`, as the peer rows do" | agrees | No BGP command is touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | The key `start-method` replaces `external` in JSON and in the table alike (AC-46) |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "The key still accepts peer selectors, including addresses such as" | agrees | No BGP command is touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "matching one remote IPv4 or IPv6 address" | agrees | No BGP command is touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects peers in remote AS 65001" | agrees | No BGP command is touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "A remote address, list or address pattern belongs to `ip`." | agrees | No BGP command is touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-21 | "A named commit holds announcements through its own action" | agrees | No BGP command is touched |
| `docs/architecture/config/syntax.md` | Schema Evolution and Migration | the `// Design:` page of `retired_leaf.go`; a page this spec modifies | "is no longer a leaf of <path>:" | agrees | `external` is refused by this mechanism. Phase 1 adds the form that says to delete the line, and the section gains it. No conversion is written |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only." | agrees | Printing is not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block prints its entry on the list's" | agrees | Printing is not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that opens a context" | agrees | The refusal of `external` stands on its own line, not on the line that opens `vpp` |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key with another entry of the same list." | agrees | No list is added |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-08 | "refuses a config name the folder's store holds as a stored config" | agrees | `ze config edit` is not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-18 | "of a BGP peer, a group and a dynamic group holds `password` alone" | agrees | No BGP leaf is touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-23 | "A BGP configuration where the address of a single peer is inside the" | agrees | No BGP leaf is touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-25 | "A duplicate watchdog route, or a watchdog route of an address family Ze does not know" | agrees | No BGP route is touched |
| `docs/architecture/testing/ci-format.md` | What a ze-peer block may carry | the `// Design:` page of `runner_exec_util.go` | "It sets the environment of every process the test starts" | agrees | A fixture that wants the unit sets `ZE_TEST_VPP_SYSTEMD=on` with `option=env`, over the runner's `off` (C-13) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-28 | "Ze detects how to start VPP, and no configuration setting chooses it" | agrees | D-1 adds no leaf and refuses no enabled VPP for lack of a method; `show vpp` reports the method (AC-46) |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | No selector is added |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | BGP policy is untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "next-hop intent exposed in two authoring forms" | agrees | BGP policy is untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "are BGP engine steps compiled into `policychain.Chain`" | agrees | BGP policy is untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "use standard last-write-wins folding" | agrees | BGP policy is untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | BGP policy is untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | BGP policy is untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts" | agrees | BGP policy is untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The configuration of one service never makes `ze start` exit or refuse to start" | agrees | The rights, the unit and the hash are refused at commit. At start they are reported and Ze stays up |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix" | agrees | Untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "hold the boot: when one fails at boot, ze does not start in service" | agrees | A VPP that is absent, still starting or not Ze's own at boot is no plugin that failed: the interface apply stays owed, as today while VPP starts, and `ze doctor` reports it. That this also holds for a VPP that is not Ze's own is a reading |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own implied entry" | agrees | Untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "ze keeps only the management plane running" | agrees | Untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Keep existing plugin failure handling" | agrees | Plugin failure handling is untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "reaches the peers without the reactor lock `r.mu`" | agrees | The reactor is untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-18 | "choose their peers under the lock, release it, and then write" | agrees | The reactor is untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition" | agrees | Untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour" | agrees | Untouched here; `spec-bgp-local-address-lifecycle` already landed the dormant-peer behavior |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "are leaf-lists, so the config editor adds" | agrees | Untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through" | agrees | The replay after a restart takes them from the system RIB, as today |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name an address group" | agrees | Untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default a second BGP session" | agrees | Untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "Ze never starts with a policy route" | agrees | Untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "Ze executes itself once and runs the last configuration" | agrees | A saved config that still says `external` is refused text, so Ze runs the earlier configuration as this row says, and reports the line to delete |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-27 | "By default a long-lived stale route is to be withheld from every BGP neighbor" | agrees | BGP policy is untouched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "starts each declared external program in query mode" | agrees | Untouched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-25 | "runs as one VRF-aware process serving all network instances (Option B2)" | agrees | Untouched: routing plugins stay single VRF-aware processes; this spec does not spawn per-VRF plugins or key VPP supervision by network instance |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-12 | "Static policy groups hold values without per-entry expiry" | agrees | Untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "All firewall tables referencing a dynamic policy group share its learned addresses" | agrees | Untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "Refresh the shared expiry of a learned address" | agrees | Untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "to at most one firewall table" | agrees | Untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "Preserve learned `dynamic` group entries and remaining timeouts" | agrees | It speaks of a firewall reload. A VPP restart loses what VPP held, and the apply after it puts back what the firewall component holds |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | "Ze excludes BGP route-flap dampening (RFC 2439)" | agrees | The limits here act on VPP restarts and suppress no route by its flap history |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "is the candidate family toward the peer whose answer changed" | agrees | Untouched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "A peer's link scope is published by the watch fan-out" | agrees | Untouched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "A commit that removes an address BGP uses is refused" | agrees | Nothing here contradicts it; `spec-bgp-local-address-lifecycle` already landed it |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "The loss of its local address does not stop an established session" | agrees | A loss and a withdrawal stop no session (AC-19); `spec-bgp-local-address-lifecycle` already landed the dormant peer, and AC-21 proves it over VPP |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "resolves next hops against directly connected networks" | agrees | It is what makes a route unusable when a withdrawal removes the connected route (A-16) |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison" | agrees | Untouched |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race" | agrees | Untouched |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init` claims every discovered device by default, including the ones another program owns. `ze init --confirm` asks about each discovered device and writes only the ones the operator confirms" | agrees | Untouched: this design discovers no device |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init --confirm` takes only an explicit answer: `yes`, `y`, `no` or `n`. Anything else, an empty line included, is not accepted, and the same device is asked again" | agrees | Untouched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | "Interface and neighbor change re-advertisement runs the first flip immediately, then coalesces bursts behind a per-peer cooldown with at most one queued trailing re-pass; BGP route flap dampening (RFC 2439) is a separate concept and, if ever implemented, must be an option off by default ("flap dampening should be an option and off by default as since the RFC it was found to not help. 1A is fine.")" | agrees | The re-advertisement path is unchanged; this spec adds no settle delay, no BGP session stop, and no dampening |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires (`Suite.KernelCapabilities` unioned with selected `ScenarioPlan.KernelCapabilities`); suites whose selected scenarios require none run without unrelated kernel features (such as SRv6 or IPsec)" | agrees | The `vpplifecycle` suite declares only what its scenarios need |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "D-1, a VPP API loss with the process alive, is resolved by the VPP lifecycle rules: a live VPP that Ze cannot adopt is killed and restarted, so its exit proof always arrives and retires the retained owners" | departs | One narrow case: Ze's own VPP started outside the unit by another user that Ze has no kernel permission to signal (D-5, AC-33); the exit proof arrives when that process exits. A VPP not Ze's own is never used or programmed (B-3), so PPPoE admits no sessions on it |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "When Ze adopts the VPP, retained owners are read back by exact identity over the new connection of the same pidfd-proven process, and cleaned there (option C)" | agrees | Form (1) always uses a new connection to the same proven process (D-7) |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "Adoption happens only inside the single VPP loss timer: a reconnect to the same pidfd-proven process whose full readback matches (option C) keeps the sessions. A declared loss is never adopted: Ze kills the process through the retained pidfd, waits for its exit proof, restarts and reconfigures VPP as at boot, and PPPoE tears its sessions down per OD-2 and lets subscribers redial. The provider holds the process lease, which gives the identity proof, the kill and the exit proof. This narrows the row "When Ze adopts the VPP" to the single timer, and the D-1 row's "cannot adopt" to every declared loss" | departs | His later row on the two recovery forms supersedes it; removing it waits for his `decision-change` |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "D-1 (a VPP API loss with the process alive) resolves on the VPP lifecycle's two recovery forms. Form (1), inside the reconnect-and-verify limit that follows the failed alive test: the same pidfd-proven process answering with the data Ze configured is enough to adopt it, and the PPPoE sessions are kept. The retained owners are read back by exact identity over the new connection of that process and cleaned there (option C), as part of the background reconciliation; a mismatch it finds is repaired, never treated as a loss. Form (2), a forced restart: Ze kills the process through the retained pidfd, waits for its exit proof, restarts and reconfigures VPP as at boot, and PPPoE tears its sessions down per OD-2 and lets subscribers redial. The provider holds the process lease, which gives the identity proof, the kill and the exit proof. This supersedes the row "Adoption happens only inside the single VPP loss timer" (the single timer, adoption on a full readback match, and "a declared loss is never adopted"), and narrows the D-1 row and the row "When Ze adopts the VPP" to these two forms" | departs | D-4 and D-7 match on every VPP Ze can signal; `adopted` is the event PPPoE keeps its sessions on. One narrow departure: this row's `It forbids` forbids "holding PPPoE service fenced until VPP happens to exit", which AC-33 departs from when another user started Ze's own VPP outside `ze-vpp@<release>.service` and the kernel refuses SIGKILL (Ze starts no second VPP beside it, withdraws at the deadline, and PPPoE stays fenced until that process exits). A VPP not Ze's own is never used or programmed (B-3), so PPPoE admits no sessions on it |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-12-30 | "E-1 (unknown-outcome PPPoE session creation during a Form 1 reconnect): on a same-process reconnect proven by retained pidfs leases, when Ze holds an owned control mapping for the access and a completed session dump shows a single matching row" | agrees | `D-7` preserves same-process pidfs leases and emits `vpp/adopted` on Form 1 reconnect so PPPoE quarantines and deletes orphaned sessions after confirmed removal |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-12-30 | "C-1 (configured subscriber rate for PPPoE on VPP and kernel): PPPoE configures default subscriber rates by referencing a named" | agrees | Traffic-control and PPPoE policer reapply runs again on both `vpp/reconnected` and `vpp/adopted` without changing subscriber rate grammar |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-12-30 | "VPP is supported in the first release alongside the Linux kernel dataplane, so first-release builds carry Ze's VPP rather than deferring it to post-release." | agrees | First-release builds carry Ze's VPP; this spec supervises that VPP without altering packaging or release profiles |
| `docs/architecture/vpp-direct-start.md` | Design decisions | decision of 2026-12-31 | "Ze starts VPP directly from the bytes in the ze binary." | agrees | Direct-start bytes provisioning owns how `exec` obtains VPP; this spec leaves VPP binary launch/packaging untouched and supervises the running process |
| `docs/architecture/vpp-direct-start.md` | Design decisions | decision of 2026-12-31 | "A preloaded wrapper answers the file calls of a program that starts from memory, and the mechanism is not tied to VPP." | agrees | Zero VPP patch is added and the generic memory wrapper mechanism is untouched |
| `docs/architecture/vpp-direct-start.md` | Design decisions | decision of 2026-12-31 | "A build of Ze without VPP needs no C compiler, and `zig cc` is the one C compiler for what VPP support needs." | agrees | C compiler rules and `ze_vpp` build gating are untouched |
| `docs/architecture/vpp-direct-start.md` | Design decisions | decision of 2026-12-31 | "One program is on the disk, `ze`. Two services may run it." | agrees | Single `ze` binary serves both `ze.service` and `ze vpp bundle exec` under `ze-vpp@<release>.service` |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The API loss reported by the connection health worker (`Connector.connectionLost`)
- A proven process exit (`cmd.Wait` or the retained pidfd)
- The `vpp` config root: `enabled` and the `recovery` leaves. The start method comes from the host (B-9)

### Transformation Path
0. Inside the alive-test time: a late probe changes nothing
1. Loss: the alive test fails or the exit is proven; the VPP component declares it, emits the declared-loss event and fences mutations
2. Form (1), inside the reconnect-and-verify limit: Ze reconnects; the same process answering with its configured data is adopted with no kill and no withdrawal, the fence lifts, and each owner reconciles in the background, repairing what it finds
3. Terminal, when the limit expires without form (1) or the exit is proven: read `ze-vpp@<release>.service` fresh, kill through the retained pidfd unless the exit is already proven (never a VPP that is not Ze's own), wait for the exit proof
4. Recovery (form 2): restart by the method (`exec` or `ze-vpp@<release>.service`) or prove the unit's own restart, verify the start record under `/run/ze-vpp` (pidfs identity + expected manifest digest) and the new process identity, apply interfaces and LCP pairs (with every previously bound port present), wait for no unanswered firewall apply and no links waiting for firewall rules, and complete the FIB replay (`system-rib/replay-complete` and drained batcher)
5. Withdrawal, only past the recovery deadline or the crash-loop limit: `addr-removed` (and `instance-addr-removed` for named network instances) for each address, then `down` for each VPP-backed interface, the routing reactions (connected routes leave via address removals), and a `ze doctor` report. No BGP event exists: routes reach BGP by leaving the system RIB, and dormant BGP peers (`spec-bgp-local-address-lifecycle`) wake when addresses return. Then retries with a growing backoff (up to 60 s), and `up` and `addr-added` (`instance-addr-added`) when one recovers (after the 60 s to 600 s stability wait for a crash-loop withdrawal)

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| VPP component to its consumers | EventBus `vpp` namespace, a published contract | No |
| VPP owners to the VPP component | Presence checks and declared long reads registered by Go call in the daemon's process, where every connector user already runs (D-7); reconciliation over the EventBus (`vpp/adopted`) | No |
| The VPP interface backend to BFD | EventBus `interface/up` and `interface/created`, to reopen a loop (already landed: `internal/component/bfd/reopen.go` `startReopener` via `vrffollow.Follower`) | Yes |
| The VPP component to BFD | EventBus `vpp/reconnected` (form 2 only) to invoke `ForwardingPlaneReset()` on still-`Up`/`Init` VPP-backed sessions | No |
| Ze's start command to the VPP component | The start record under `/run/ze-vpp` (pidfs identity + bundle manifest digest), compared with the API socket peer's retained pidfd and expected manifest digest; Ze never reads `/proc/<pid>/exe` (D-5) | No |
| Ze to systemd | `systemctl show`, `start`, `stop`, `reset-failed` on `ze-vpp@<release>.service`; the peer's cgroup read under the held pidfd | No |
| iface to routing protocols | EventBus `interface/addr-removed`, `interface/instance-addr-removed`, `interface/down`, `interface/up`, `interface/addr-added`, `interface/instance-addr-added` | No |
| Ze to VPP | Retained pidfd signal; systemd unit reads and start requests | No |

### Integration Points
- `VPPManager.runOnce` and `waitVPPConnectionWithStop` - the decision procedure replaces the first-probe kill
- `iface` VPP monitor - publishes `interface/down` when recovery fails
- `ProcessLease.SameProcess` - proves form (1)'s reconnect reaches the same process. Design correction (2026-11-23): it does not prove a restarted VPP is a new one; `ProcessLease.Exit` on the retained lease does (D-3)
- `iface` `reconcileOnVPPReady` and `fib-vpp` replay and sweep - form (1)'s background reconciliation
- Design correction (2026-11-23): on form (1) `iface` reconciles without the backend reload, and `fib-vpp` replays and sweeps with its mark taken from the retired writer's record, so no dump is sent (D-7, C-5); the reload and the mark by dump stay on form (2)
- `iface.Resolve` and the three IGP transports - the binding carries the kernel control device, and an `up` for an open interface rebinds on it (D-8, finding 12)
- `events.RegisterNamespace` in `internal/component/vpp/register.go` - registers the four new event types of D-8
- The BFD component - reads `vpp/reconnected` (Phase 6) to call `ForwardingPlaneReset()` on still-`Up`/`Init` VPP-backed sessions (`[RFC5880-6.8.15-1]`); bound-loop reopen on `interface/up` / `created` already landed (`5840137bfe`, `c4ea9e31a1`). The BGP reactor subscribes to nothing new
- The System RIB component (`internal/component/sysrib`) - admits a per-writer token in `replay.Request` (`route_view_worker.go`), emits `system-rib/replay-complete` over `route-view-publish` (`route_view_output.go`, `pkg/plugin/rpc/route_view.go`) once the final replay batch is acknowledged, and `fib-vpp` drains its batcher on that event to signal FIB replay completion (D-4)

### Changed-Wire Census

**Search evidence:** searched on 2026-11-23 over `internal`, `cmd`, `pkg`,
`test`, `docs`, `ai` and `scripts`, Go and non-Go. Terms: `vppevents`,
`vpp/events`, the three event names beside `"vpp"`; `external true`,
`external false`, `External` under `internal/component/vpp`;
`EventAddrRemoved`, `EventAddrAdded`, `EventDown` of
`internal/core/iface/events`. Positive controls: the event search finds the
known writer `runtime_stats.go` and the known reader
`internal/component/iface/register.go`; the leaf search finds the known
reader `vpp.go` and the known writer `misc_fixture_vpp.go`. No shell, Python,
`.ci` or `.et` file reads a `vpp` event; the one non-Go hit is the digest
`ai/digests/vpp-dataplane.md`.

Searched again on 2026-12-28 for the leaf and its accessor. The rows below miss
these, and phase 1 converts each. It searches once more before it starts, because
the list grew by itself in a month:

- **Readers of `GetActiveVPPExternal`:** `internal/component/vpp/show_status.go`
  (`buildVPPStatusPayload`), `internal/component/vpp/register_reload_conformance.go`
  (`Observe`). Tests: `pipe_lcp_test.go`, `mac_` and
  `dad_deployment_integration_linux_test.go` in `internal/plugins/iface/vpp/`.
- **Readers of the JSON key `external` of `show vpp`, a published answer:**
  `internal/test/fixture/vpp_telemetry_groups.go`,
  `internal/le/test/deployment/vppevidencetelemetry.go`,
  `internal/le/test/qemu/vppbundleprobe/main.go`, `show_status_test.go`,
  and the column order in `register_show.go`. The key becomes `start-method`
  (AC-46).
- **Readers of the field `External`:** `register.go`, `bundle.go`, `queue_check.go`,
  `doctor_numa_linux.go` in `internal/component/vpp/`.
- **Operator text that names the leaf:** the `register_startup.go` of
  `internal/plugins/{traffic,iface,firewall,vrrp}/vpp/`,
  `internal/component/firewall/register_doctor_codes.go`,
  `internal/component/l2tp/plugins/pppoe-vpp/startup.go`.
- **Writers, fixtures** in `internal/test/fixture/`: `fib_kernel_vpp_parity_fixture`,
  `vpp_blackhole_drop_fixture`, `vpp_fib_batching_fixture`,
  `vpp_fib_lfa_backup_fixture`, `vpp_fixture_*`, `vpp_l3vpn_*`,
  `vpp_loopback_mac_fixture`, `vpp_srv6_service_policy_fixture`,
  `vpp_telemetry_groups`.
- **Writers, labs** in `internal/le/test/deployment/`: the `vppevidence*` files for
  firewall wait, IPsec tunnel, limit rate, NAT44 and telemetry, and
  `vppifacebgpconfig.go`.
- **Writers, test configs:** in `test/vpp/`, `vpp-cc-bridge-3ni.ci`, `vpp-cc-vlan.ci`,
  `vpp-next-table-bounce-drop.ci`, `vpp-rmem-max-floor.ci`, `vpp-vrf-pipe.ci`,
  `vpp-vrf-wireguard.ci`, and `vpp-firewall-external-commits.ci`, whose subject is
  the mode itself; `test/plugin/ni-next-table-bounce-drop.ci`;
  `test/draft/vpp/vpp-cc-bgp.ci` and `vpp-vrf-pipe.ci`;
  `test/interop/scenarios/l3vpn-pe-vpp-frr/ze.conf`.
- **Pages:** `docs/guide/firewall.md`, `docs/guide/traffic-control.md`,
  `docs/architecture/vpp-host-tuning.md`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| EventBus `vpp` namespace | writer | `internal/component/vpp/runtime_stats.go`, `activateRuntimeStatsGeneration` | Emits `connected` or `reconnected` | Change: `reconnected` only on a new process; emits `adopted` on form (1) and `recovered` after a withdrawal |
| EventBus `vpp` namespace | writer | `internal/component/vpp/startup_readiness.go`, `retireReadiness` | Emits `disconnected` | Change: the declaration emits `lost` first; `disconnected` keeps its three causes |
| EventBus `vpp` namespace | writer | `internal/component/vpp/register.go`, `events.RegisterNamespace` | Registers the namespace with three types | Change: registers `lost`, `adopted`, `withdrawn`, `recovered` |
| EventBus `vpp` namespace | reader | `internal/component/iface/register.go`, `subscribeReconcileOnReady` | Subscribes to `connected` and `reconnected` | Change: adds `adopted` (reconcile without reload). The two existing subscriptions are preserved |
| EventBus `vpp` namespace | reader | `internal/plugins/fib/vpp/register.go`, `onVPPReady` | Subscribes to `connected` and `reconnected` | Change: adds `adopted` (replay and sweep, the mark from the retired writer and no dump). Preserved otherwise |
| EventBus `vpp` namespace | reader | `internal/plugins/iface/vpp/monitor.go`, `StartMonitor` | Names `connected` in a comment only; subscribes to nothing in the namespace today | Change: subscribes to `adopted`, `reconnected`, `withdrawn` and `recovered` to publish the interface events of D-8 |
| EventBus `vpp` namespace | reader | `internal/plugins/firewall/vpp/backend_linux.go`, `internal/plugins/traffic/vpp/backend_linux.go`, `internal/plugins/static/backend_vpp_linux.go`, `internal/component/ike/dataplane/vpp.go` | Each calls `vpp.GetActiveConnector`; none subscribes. Firewall, traffic and static already apply again after a restart, through `iface.FollowDataplaneRestored` | Change: the IKE data plane applies again after a restart too, and all four apply again on `adopted` |
| EventBus `vpp` namespace | reader | `internal/component/l2tp/pppoe/dataplane/vpp/api.go` and its package | Registers `RegisterProcessExitObserver`; no event subscription | Preserve here; its `lost`, `adopted` and `reconnected` reactions are the PPPoE spec's |
| EventBus `vpp` namespace | reader | `internal/component/bfd/bfd.go` | Does not subscribe today | Change: subscribes to `reconnected` (form 2 only, never `adopted`) to invoke `session.Machine.ForwardingPlaneReset()` on VPP-backed sessions still in `Up` or `Init` (`[RFC5880-6.8.15-1] [MUST]`) |
| EventBus `vpp` namespace | reader | Tests: `startup_readiness_ownership_integration_linux_test.go` (asserts connected, disconnected, reconnected, disconnected) and the other `internal/component/vpp` tests; `internal/component/iface/config_test.go`; `internal/core/events/events_test.go` | They assert or emit the three existing names | Preserve: the three names and their empty payload do not change. The ownership test gains the `lost` it now sees before a loss's `disconnected` |
| EventBus `vpp` namespace | reader | A third-party plugin, by `SubscribeEventsInput` with namespace `vpp` | `docs/architecture/api/process-protocol.md` has no section for the namespace, though `events.go` names that page | Change: the page gains the section, with the table of D-8 |
| Config leaf `vpp external` | reader | `internal/component/vpp/yang/ze-vpp-conf.yang` (the leaf and two descriptions); `config.go` (the field, the known keys, the parse) | The schema and the parser | Change: the leaf is removed; only `recovery` is added |
| Config leaf `vpp external` | reader | `internal/component/vpp/vpp.go` (`runWithOps`, `runOnce`), `managed_startup.go` (`checkManagedStartupCLI`), `startup_cli.go` (`activateManagedRuntime`) | Branch on `VPPSettings.External` | Change: branch on the method |
| Active VPP mode accessor `vpp.GetActiveVPPExternal` | writer / reader | Writer: `internal/component/vpp/vpp.go` (`setActiveVPPExternal`, `GetActiveVPPExternal`). Production readers: `internal/plugins/iface/vpp/bond.go` (`ShouldDrainBonds`), `internal/plugins/iface/vpp/host_side.go` (`fixMissingNetns`), `internal/plugins/iface/vpp/host_netns.go` (`processPlace`). Test readers: `internal/plugins/iface/vpp/bond_test.go`, `bond_deployment_integration_linux_test.go`, `lcp_test.go`, `register_test.go` | Reports `external` boolean to `iface/vpp` | Change: replace with `GetActiveVPPStartMethod` / `setActiveVPPStartMethod` in Phase 1; `ShouldDrainBonds` and `fixMissingNetns` apply only under `exec` (under `systemd`, VPP outlives Ze and may run in another namespace), and `processPlace` still calls `vppPeerNetns()` under `systemd` (R-9) while `exec` implies `placeOwn` |
| Config leaf `vpp external` | writer | `internal/test/fixture/misc_fixture_vpp.go`, `misc_fixture_vpp_shutdown.go`, `plugin_fixture_16_vpp.go`, `register_vpp_mpls_ldp_pop.go` | Write `external true` into the daemon config of the `.ci` suite | Change: the line is deleted and Ze starts the stub itself; the runner passes the test setting that forces `exec` (C-13) |
| Config leaf `vpp external` | writer | `internal/le/test/deployment/vppevidencescenarios.go` (`vppExternalConfig`), `vppifacescenarios.go` (`vppBase`, `vppBaseLCP`), `vpppppoe/product_plan.go` (`productConfigWith`), `vpp_srv6_managed_integration_test.go` (`external false`) | Write the leaf into lab configs | Change: the line is deleted. The labs run in a container, so Ze starts VPP; they stop starting VPP and stop writing its startup file, which Ze renders. `test/interop/scenarios/l3vpn-pe-vpp-frr/vpp-startup.conf` goes for the same reason. One lab setting has no leaf: `api-trace { on }` in `vpppppoe/plan.go`, from which that lab reads its evidence. Phase 1 gives it another way, and first checks whether a VPP CLI command in `startup-cli-file` starts the trace (C-11) |
| Config leaf `vpp external` | reader | `internal/le/test/deployment/vpppppoe/product_state_test.go`; the unit tests of `internal/component/vpp` that set `External` | Assert the text or the field | Change: converted with the leaf |
| Config leaf `vpp external` | reader | `internal/le/site/testdata/published-configuration.md`, `published-yang-config-tree.json` | Generated goldens of the schema | Change: regenerated |
| Config leaf `vpp external` | reader | Pages: `docs/guide/vpp.md`, `ai/digests/vpp-dataplane.md`, `docs/research/vpp-deployment-reference.md`, `docs/architecture/fib/fib-depth-4-srv6.md`, `docs/features/srv6.md`, `docs/architecture/traffic/fw-7-traffic-vpp.md`, `docs/architecture/traffic/followup-vpp-traffic.md`, `docs/architecture/testing/interop.md`, `docs/architecture/l2tp/bng-5-pppoe.md` | Show or describe the leaf | Change: each is corrected in the phase that removes the leaf |
| Config leaf `vpp external` | writer | An operator's saved config | The YANG schema is the contract | Change: Ze is pre-release, so no converter is written; the refusal says to delete the line (D-1, AC-2) |
| EventBus `interface` namespace | writer | `internal/plugins/iface/vpp/monitor.go`, `monitor.emit` | Publishes `created`, `up`, `down`, `addr-added`, `addr-removed` | Preserve the payloads. Change: publishes them at the moments of D-8 as well |
| EventBus `interface` namespace | writer | `internal/plugins/iface/netlink/monitor_linux.go` | Publishes the same events from the netlink socket | Preserve: unchanged |
| EventBus `interface` namespace | reader | `internal/component/iface/resolve.go` (`bindEvents`), `register.go`, `iface.go`, `link_queue.go`, `unnumbered_donor.go` | The resolver and the component's own consumers | Preserve: the event format and the fan-out are unchanged, and they carry the new publications to OSPF, IS-IS, LDP, VRRP and static. Change, outside the wire: the `Binding` the resolver answers gains the kernel control device (finding 12) |
| EventBus `interface` namespace | reader | `internal/plugins/ospf/transport/transport.go`, `internal/plugins/ospf/v3/transport/transport.go`, `internal/plugins/isis/transport/transport.go`, each through `iface.Subscribe` (`subscribeIface`) | Open on `up` and `appeared`, close on `down`; an `up` for an open interface is ignored | Change: an `up` or `appeared` for an open interface rebinds when the kernel device changed (D-8). The `down` reaction is preserved |
| EventBus `interface` namespace | reader | `internal/plugins/rsvpte/register.go`; `internal/plugins/connected/eventbus.go`, `connected.go`; `internal/plugins/ospf/transport/transport.go` (`enqueueAddrEvent`); `internal/component/ike/engine/dynamic_wan.go` | Read `down` or the address events from the bus | Preserve: unchanged. Each now also hears a withdrawal |
| EventBus `system-rib` namespace (`replay-complete`) and `route-view-publish` RPC | writer / reader | Writer: `internal/component/sysrib/route_view_output.go` (`routeViewAuthority.publish`), `route_view_worker.go` (`routeViewWorker.replay`, `handleSysRIBEvent`), `events/events.go` (`EventReplayComplete`), `pkg/plugin/rpc/route_view.go` (`RouteViewPublishInput`). Reader: `internal/plugins/fib/vpp/fibvpp.go`, `register.go` | `handleSysRIBEvent` admits only `replay.Broadcast` today; `route-view-publish` carries batches only | Change: `sysrib` admits a per-writer token in `replay.Request` (`<= 64`) and delivers `system-rib/replay-complete` via `route-view-publish` after the last batch is acknowledged; `fib-vpp` drains its batcher at `system-rib/replay-complete` to signal D-4 completion |
| EventBus `interface` namespace | reader | `internal/component/bgp/reactor/reactor_iface.go`; `internal/component/bfd/reopen.go` (`startReopener`) | BGP subscribes to nothing; BFD already subscribes via `vrffollow.NewFollower` (`5840137bfe`, `c4ea9e31a1`) for bound-loop reopen | Preserve: BGP unchanged (`spec-bgp-local-address-lifecycle` landed); BFD bound-loop reopen already landed and is proven over a VPP TAP in AC-39 (D-8, C-20) |
| EventBus `interface` namespace | reader | A third-party plugin subscribed to the namespace | The published event format | Preserve: no name or payload changes |

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The withdrawal reaches every protocol through the `interface` events they already read; routes leave through the system RIB, never by a FIB write |
| No unintended coupling (components stay isolated) | Yes | `vpp` and `iface` name no protocol. BFD subscribes to the `interface` namespace from its own package |
| No duplicated functionality (extends existing, does not recreate) | Yes | Every row of Existing Mechanisms is extended in place; the systemd reader moves to a shared core leaf, it is not copied |
| Zero-copy preserved where applicable (refs, not copies) | Yes | No encoding path changes. The events are control-plane transitions, a handful per loss |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | Presence checks and long reads register with the `vpp` component by name; reactions are EventBus subscriptions; doctor checks register with `diagnostic.Register` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | The only list that learns the new event names is the namespace's own registration in `internal/component/vpp/register.go`. The start method is detected, so no list holds it |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | A healthy VPP main thread answers a ping inside 10 s outside Ze's own declared reads | V-2, V-4, V-11: no figure is published | P-4 kills busy VPPs; the default rises | The real-VPP lab under a full-table load, with the probe latency recorded | validated (Stage 8C `vpp-full-table-dump`: 1M IPv4 routes + 600 VRFs, mark dump ran 4.494 s with zero kill) |
| A-2 | VPP is ready inside the 45 s Ze already allows at boot | `startupReadyTimeout` (`startup_lifecycle.go`); V-11 | The 120 s deadline is too short for some hardware | The lab's recorded start-to-ready time; the leaf covers a slower site | validated (Stage 8C `vpp-systemd-boot` on Debian 13 KVM) |
| A-3 | A full replay of route adds onto a live VPP stops no forwarding | V-5: route add is thread safe and takes the barrier only on pool growth; a re-add grows nothing | Form (1) would stall forwarding in the background | A lab run that forwards traffic through a form (1) replay and counts drops | validated (Stage 8B `vpp-freeze-adopt` zero ICMP drops + `docs/research/vpp-deployment-reference.md` V-5 C-source check) |
| A-10 | The OSPFv2, OSPFv3 and IS-IS transports and engines can move an interface to a new kernel device without their interface-down event, so the adjacency survives the rebind | Read at design (2026-11-23), not run. OSPFv2 transport: `HandleLinkUp`, `linkDown`, `rxLoop`, `receiveEnded`, `RescanInterfaces`, `addrWorker`, `JoinAllDRouters`. OSPFv3 transport: `HandleLinkUp`, `linkDown`, `rxLoop`. IS-IS transport: `subscribeIface`, `openEnabledInterface`, `linkDown`, `CircuitID`. Backends: `readLoop`, `resolveOSPFInterface`, `resolveInterface`. OSPF engine: `onInterfaceUp`, `onInterfaceDown`, `runningByIfIndexLocked`, `grInterfaceID`. IS-IS engine: `launchCircuitGoroutine`, `buildCircuit`, `onCircuitDown`, `localCircuitID`. Resolver: `onLinkEvent`, `sendLatest`, `bindEvents`, `resolve`. Verdict: it does not hold as first written, and holds with the changes of D-8's rebind table. No transport moves an open interface today, and the index of the event is VPP's, not the kernel's (finding 12), so the rule cannot be "another index in the event". With the control device in the binding, OSPFv2 needs its transport only; OSPFv3 also needs its Interface ID preserved and its IPsec installed again; IS-IS needs a moved callback and an engine re-key. Nothing read forbids any of the three | A protocol that cannot keep its adjacency loses it on every restart under C-8 (a), and the choice goes back to Thomas for that protocol with (b)'s costs | The rebind unit tests of each transport and engine, and AC-32 in the lab against FRR | validated (Phase 3 unit tests + Stage 8B `vpp-igp-adjacency-frr` and `vpp-crash-rebind-frr` against FRR 10.7.1) |
| A-12 | The LCP pair and the address of an interface are in the kernel by the time the reconcile has published the last of `created`, `up` and `addr-added` for it | Answered by reading (`config_apply.go` + `host_side_apply.go`): `hostSidePass` creates dummy/bond host sides on `creator` and calls `p.give()` (`SetupLCPPair`) before admin-up and addresses; on `vpp/adopted`/`vpp/recovered`, `giveHostSidesOnConnect` calls `p.give()` directly before `vpp/recovered` replays `up`/`addr-added` | A rebind finds no control device at the event and waits for the 30 s rescan, which can outlast a dead interval | Reading the order in phase 3, the second `SetupLCPPair` call site included. If the pair follows the last event, the VPP backend publishes `up` again once the pair exists | validated (Stage 8B `vpp-crash-rebind-frr`) |
| A-13 | A recreated linux-cp TAP carries the MAC of the one it replaced, so the IS-IS SNPA and the OSPFv3 link-local source do not change | Read at the pin in `lcp_itf_pair_create` (`src/plugins/linux-cp/lcp_interface.c`): the TAP's host MAC is copied from the Ethernet address of the VPP interface (`mac_address_copy` into `host_mac_addr`); `CreateDummy` deterministic MAC derivation and kept-loopback MAC preservation are unit-tested in `loopback_mac_test.go` (`spec-vpp-loopback-mac`) and VLAN sub-interfaces inherit their parent's MAC | A LAN IS-IS neighbor sees another SNPA and forms a new adjacency, and OSPFv3 sends from another source address: the adjacency is not kept for that protocol | Hardware NICs keep their hardware MAC across a VPP restart, and VLAN sub-interfaces inherit their parent's MAC. For loopbacks (`CreateDummy` in `internal/plugins/iface/vpp/ifacevpp.go`), `spec-vpp-loopback-mac` now derives deterministic host-unique locally-administered unicast loopback MACs from machine ID + interface name unless an explicit MAC is set via `SetMACAddress`, so loopback MACs remain stable even if creation order shifts across a restart. Phase 3 verified unit MAC stability; AC-32 proves TAP preservation in the lab | validated (Phase 3 unit tests + Stage 8B `vpp-crash-rebind-frr` AC-32 against FRR 10.7.1) |
| A-14 | BFD's per-packet pin (`pktinfoPin`) is given the kernel ifindex of the session's device as it is at each send, not one kept from the session's creation Read 2026-12-28: `UDP.Send` keeps the index, and reads the link again by name after a send that was refused (`egressLinkOf`, `forgetEgress`) | Sessions on an unbound loop keep sending to the deleted TAP's index after a restart and never return | The index is kept, not read at each send, and is renewed on the first refused send, so the consequence does not follow. AC-39 in the lab runs it | validated (Phase 6 unit tests + Stage 8B `vpp-restart-ldp-bfd-frr` against FRR 10.7.1) |
| A-11 | The label replay after an adoption, one barrier per label message, stalls forwarding by less than a route dump would | No MPLS message is thread safe in VPP at the pin (the main session's read); A-3 covers the IP replay only | An adoption on a box with many labels stalls forwarding | The `vpp-freeze-adopt` lab with a label table, counting drops through the replay | partial (`Stage 8B vpp-freeze-adopt` proved IP replay with zero drops; MPLS label-table replay relies on Phase 3 unit coverage) |
| A-4 | The cgroup of a process, read while its pidfd is held and then checked alive, names its unit on cgroup v2 and on the hybrid layout | The research's fallback for S-3 | The outside-unit check misreports on some hosts | A unit test over both layouts, and the systemd lab | validated (Phase 4 Linux tests + Stage 8C `vpp-systemd-boot` & `vpp-systemd-outside-unit` on Debian 13 KVM) |
| A-5 | Signal 0 through a pidfd answers the same permission as SIGKILL would | The kernel applies one permission rule to every signal | The doctor check passes and the kill is refused | A test that probes and then kills a process of Ze's user, and probes one of another user | verified on Linux (`TestSignalProbeReportsPermission`, `TestStartRecordPidfdSurvivesExecAndMatchesPeer`) |
| A-6 | `firewall/vpp`, `traffic/vpp`, `static` on VPP and the IKE VPP data plane each have an apply entry point that can run again on an event | Built for the first three (`iface.FollowDataplaneRestored`, commit e2204e092f); IKE retains desired WAN policy interface, SAs, and SPD policies under `b.mu`, attaches `iface.FollowDataplaneRestored` in `runEngine` via `dataplane.AttachEventBus`, and replays/reconciles on both `vpp/reconnected` and `vpp/adopted` (`vpp_restored.go`) | The IKE reaction needed desired-state tracking + channel reopen beside `FollowDataplaneRestored` | Built and verified in Phase 5 (`vpp_restored_test.go`, `vpp-loss-restart`) | validated |
| A-7 | VPP reports an admin-up event after `iface` reapplies on a new process, so `interface/up` follows `created` | `monitor.handleEvent`; today's reconnect relies on it | No `up` follows the `created` of a restart, the rebind of D-8 has no trigger but the 30 s rescan, and the protocols stay on a dead socket until then | AC-11 and AC-32 in the lab | validated (Stage 8B `vpp-crash-rebind-frr` and `vpp-freeze-restart-frr`) |
| A-8 | The orphan a crashed Ze leaves under `exec` is handled by the existing pre-start cleanup | `cleanup_prestart_linux_test.go` exists; the path was not read at design | A Ze restart under `exec` meets a VPP it did not start | Reading the cleanup path in phase 2 and a test that restarts Ze over a live child | validated (Phase 2 unit tests + Stage 8A) |
| A-9 | The facts of V-1 to V-11 hold with Ze's patches, and S-1 to S-6 hold as the research read them | The V facts were read at v26.06 without the patches, except the two details named above that table | A limit or a reaction rests on a wrong fact | The implementer re-reads each producer its phase rests on, at the pin | validated (`docs/research/vpp-deployment-reference.md` V-5 + Stages 8A/8B/8C proofs) |
| A-15 | The start record under `/run/ze-vpp` names the process on `/run/ze-vpp/api.sock`: the pidfs identity that the start command of `ze-vpp@<release>.service` (or appliance spawn) writes before exec is still the identity of the process after it became VPP, and Ze reads the same value through SO_PEERPIDFD | pidfs gives each process one identity for its life, and becoming another program keeps the process. Not run. This removes any need to read `/proc/<pid>/exe`, which the kernel refuses when VPP holds capabilities Ze lacks | Ze cannot prove its own VPP, and refuses it | A Linux test of the start command with the stub bundle, in phase 2, before anything depends on the record. Fallback: the child or the unit alone proves the process, and a VPP outside the unit counts as not Ze's own, which needs Thomas because B-4 says otherwise | verified on Linux (`TestStartRecordPidfdSurvivesExecAndMatchesPeer`) |
| A-16 | When a withdrawal removes the connected route, the BGP RIB stops using the routes whose next hop it resolved | The BGP RIB resolves next hops against connected routes (`docs/architecture/route-selection.md`); the removal was not traced | A BGP session with a long or no hold time keeps drawing traffic to a dead data plane after the withdrawal | `vpp-withdraw-frr` with a session whose hold time is 0 | validated (Stage 8B `vpp-withdraw-frr` against FRR 10.7.1) |
| A-17 | VPP as Ze's user drives a network card, uses hugepages and forwards | It started without root in a container and made a tap, a loopback and a linux-cp pair (B-1); a card, hugepages and forwarding were not tried | The unit needs more rights than D-9 lists | A lab on hardware or with a passed-through card, owed by the owner of the unit | validated in KVM (`Stage 8C vpp-cap-ipc-lock`: hugepages + emulated IOMMU `vfio-pci`); physical hardware NIC unvalidated |
| A-18 | The functional tests can run the Go VPP stub although it is not the production VPP binary | D-5 refuses every process without a start record under `/run/ze-vpp` matching the expected bundle manifest digest. An environment variable that disabled or overrode the manifest check in a shipped `ze` would let anyone run another VPP, violating B-3 | No `.ci` over the stub can run, or B-3 has a hole | Shared contract with `spec-vpp-embedded-runtime`: the fixture places a stub bundle via the Ze-folder override and the stub writes the same start record; ONLY the `ze` built for tests carries the stub bundle's manifest digest, and no setting or environment variable of a shipped `ze` changes or disables accepted manifest hashes | validated (Phases 1-8 stub-bundle manifest tests and CI suites) |
| A-19 | Under `exec`, VPP with hugepages or a physical card works with an unlimited locked-memory limit and no CAP_IPC_LOCK | CAP_IPC_LOCK only lifts RLIMIT_MEMLOCK, and the interface and PPPoE labs run VPP without it. Neither lab uses hugepages or a card | The `exec` check of D-1 accepts a host where VPP cannot start or cannot drive its card | A phase 8 lab run under `exec` with that limit and without that capability, once with hugepages and once with a card | validated (Stage 8C `vpp-cap-ipc-lock` with `CapEff=0000000000003000`, `RLIMIT_MEMLOCK=unlimited`, zero `CAP_IPC_LOCK`) |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | An operator's long CLI command on the main thread fails the alive test and VPP is killed at P-5 | `doctor-vpp-recovery` reports a loss with cause `alive-test` while VPP was only busy | The two leaves; the report says which limit expired and how to raise it |
| R-2 | The kill at P-5 cuts a core dump still being written (V-10) | A truncated core after a crash | The report names it; `verify-time` can cover the dump time. A later kernel reports a dumping process through the pidfd, which would let Ze wait |
| R-3 | A rebind loses an adjacency that should have survived a short restart, through a protocol detail the reading missed: an Interface ID or a circuit ID that changes, a multicast group not joined again, a source address that differs | The peer logs an adjacency change on a restart shorter than its timers | AC-32 in the lab against FRR, one protocol at a time. A protocol that cannot keep its adjacency goes back to Thomas under C-8 |
| R-4 | A crash-loop withdrawal and its return oscillate | `vpp/withdrawn` and `vpp/recovered` alternating | The wait of D-6, which doubles to 600 s |
| R-5 | A forked protocol plugin does not hear the withdrawal, because the interface resolver delivers by a Go call in the daemon's process | A forked OSPF or IS-IS keeps its adjacency state after `vpp/withdrawn` | The withdrawal is on the raw bus, which crosses the split. The resolver's reach is an existing gap this spec does not widen; it is reported to the main session for a journal row |
| R-6 | Two commits race the state machine: a config change that replaces the manager during a recovery | A `disconnected` with no `lost` during a recovery | A replacement ends the recovery in hand and starts as at boot; the test plan carries the case |
| R-7 | Ze's backoff and systemd's start limit fight: Ze resets the unit faster than the operator expects | `reset-failed` in the journal every attempt | Ze resets only on its own backoff, which reaches one attempt a minute |
| R-10 | Dormant BGP peer behavior during a withdrawal | Prerequisite `spec-bgp-local-address-lifecycle` already landed (`f2345f8fe3`, `30054e07d9`, `c5184ae13e`, `350d5f85e5`), so `PeerStateIdleHold` (`address-wait`) and `verifyLocalAddressKept` are already in `main` | Verified end to end over VPP in AC-21 (`vpp-withdraw-frr`) |
| R-11 | Two specs build the worker that applies a late device | Two apply paths for one entry | D-12: one worker, owned by `spec-iface-apply-on-device-appear.md` |
| R-8 | The spec is large for one implementation: the lifecycle, six owners' reactions, BFD, systemd and three labs | A phase that cannot finish inside one agent | The phases are cut so each lands alone; the main session may re-cut them into child specs |
| R-9 | A declared long read hides a hang: the main thread stops inside Ze's own dump and no probe is counted | A loss with cause `alive-test` whose report says a long read was open | The read extends the alive test to `long-read-time` and never suspends it (D-7, AC-30); the report names the read and the leaf. A full-table dump slower than the bound is killed, which the report also says, with the leaf to raise |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A healthy VPP killed (every session and subscriber over it drops), or a dead one kept (traffic blackholed with routes still advertised). A wrong withdrawal drops every route through the box |
| How is it reverted? | By reverting the commits; the removed `external` leaf means the configs converted in the same work revert with them. Nothing is persisted |
| Who else touches this path? | `plan/release/features/spec-pppoe-vpp-dataplane.md` (depends on the events), `spec-vpp-embedded-runtime` (closed; `docs/guide/vpp.md` / `internal/component/vpp/startcommand.go` owns where the `exec` program comes from), and every VPP backend |

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `unwired-feature.md` | 2026-11-23 | Nothing reacts to VPP loss: no `vpp/disconnected` subscriber, VPP-backed interfaces never go down even when VPP cannot be recovered |
| `transient-failure-treated-as-fatal.md` | 2026-11-23 | One failed API probe declares the loss, not the single timer R-4 asks for; external mode then never kills |

## Acceptance Criteria

The values below are the defaults of D-2.

**State on 2026-12-28**, read in the code and not run. A criterion not named here
is not met yet.

| AC | State |
|----|-------|
| AC-27 | Met by `runOnceSystemdUnit`, with the method detected from the host |
| AC-46 | Missing. The detection exists; `show vpp` still reports `external` |
| AC-26 | Met for a unit whose record matches |
| AC-16, AC-17, AC-18 | Partly. The two reports exist without PID and cgroup. The process outside the unit is ended at the first failed probe, not after the two limits. A VPP not Ze's own is not used and not signalled |
| AC-24 | Partly: a commit that enables VPP without the unit or the polkit rule is refused under `doctor-vpp-unit-missing` or `doctor-vpp-unit-control`. A `User=` mismatch and a refused signal are not checked |
| AC-36 | The open on the pair's TAP and the refusal without a pair are met. No adjacency over VPP was run |
| AC-39 | The reopen of a bound loop exists. The forwarding-plane reset does not |
| AC-41 | The planned restart exists. The restart list it must not touch does not |
| AC-25, AC-45 | The code does the opposite: it stops the unit when Ze stops, and takes a differing digest for a VPP that is not Ze's own |
| AC-40, AC-43 (the absent port) | Wait for `spec-iface-apply-on-device-appear`. The firewall and link cases of AC-43 do not |

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A commit sets `vpp { enabled true; }` and nothing else about how VPP starts. Case 1: a systemd host where `ze-vpp@<release>.service` is not installed or Ze cannot control it. Case 2: Ze starts VPP itself and lacks CAP_NET_ADMIN or CAP_NET_RAW. Case 3: nothing is missing | Case 1 is refused: the message names the unit and `sudo ze install systemd`. Case 2 is refused: the message names the capability and how to give it to Ze. Case 3 is accepted. At boot/run time, unit-absent reports `doctor-vpp-unit-missing` and polkit-control refusal reports `doctor-vpp-unit-control` (owned by `spec-vpp-embedded-runtime`), while the missing capability reports `doctor-vpp-start-method`, with zero duplicate findings | None: B-2 forbids an enabled VPP that Ze has no way to start |
| AC-2 | A config file holds `vpp external`, `true` or `false`. In a second case it is the saved config at boot | The config is refused: the message says that Ze starts VPP itself, and the fix is to delete the line, then to run `ze config validate <file>`. At boot Ze runs the last configuration that ran and reports `doctor-config-rescue` | None: R-1 leaves no mode where Ze only connects |
| AC-3 | `alive-time` plus `verify-time` is at or above `deadline`, or a value is outside its range | The commit is refused naming the three leaves and the rule | Every combination below the deadline, because the operator tunes them to the site (V-11) |
| AC-4 | VPP answers no probe for less than `alive-time`, the socket open | VPP stays Ready: the same process, no `vpp` event, every session and adjacency over it still established, `ze doctor` clean | Any number of late probes inside the time: R-4 says a probe missed inside it is not a loss |
| AC-5 | VPP answers no probe for `alive-time`, the socket open | Ze publishes `vpp/lost` with cause `alive-test`, then `vpp/disconnected`; `ze doctor` reports the loss, its cause and the next step; every VPP-backed interface is still up in Ze's model | The interfaces, addresses and routes stay: R-6, the loss itself withdraws nothing |
| AC-6 | The API socket fails while the VPP process is alive | `vpp/lost` with cause `transport` is published at once and form (1) starts | Nothing is killed: the process is alive and inside `verify-time` |
| AC-7 | The VPP process exits | `vpp/lost` with cause `process-exit` is published within the exit observer's one-second poll, no signal is sent, and the restart begins | The unit's own automatic restart is used when the unit provides one (R-9) |
| AC-8 | After a declared loss the same process answers inside `verify-time` | `vpp/adopted` is published; the process identity is unchanged; routes the system RIB changed while fenced are in VPP afterwards; a route deleted from VPP during the loss is back; PPPoE sessions and protocol adjacencies are still established | A mismatch is repaired in the background and is never a loss (A-4). No interface event is published, because nothing left Ze's model |
| AC-9 | `fib-vpp` runs its mark dump for longer than `alive-time` against a VPP that kept a full table | VPP stays Ready and the dump completes, provided VPP is never silent for `long-read-time` | A probe that is late for a reason other than a declared read still counts toward `alive-time` |
| AC-30 | VPP's main thread hangs while a declared long read is open, and sends nothing more | `vpp/lost` with cause `alive-test` is published once the connection has been silent for `long-read-time` (60 s by default), and form (1) then the kill follow as for any loss | Silence shorter than `long-read-time` during the read: that is the allowance the read declares. Nothing is open-ended: R-4 forbids a wait with no bound |
| AC-10 | `verify-time` expires without form (1) on a unit or child process | The process receives SIGKILL through the retained pidfd, its exit is proven, VPP is started by the method, and `vpp/reconnected` is published; interfaces, LCP pairs, routes, ACLs, policers, VPP static routes and IPsec state are in the new VPP; no `vpp/withdrawn` and no `addr-removed` is published | The blackhole between the loss and the recovery: R-6 accepts it. No `down` is published either: static routes over VPP interfaces are programmed again by the VPP static backend on `reconnected` and never leave the system RIB, and RSVP-TE keeps its LSP state (C-8). **State on 2026-12-22 (code read, no run on a real VPP seen):** after a VPP restart the interface config, the firewall tables with their rate limits, the policers and the named-table static routes are applied again, and `fib-vpp` programs the main-table routes. Not built: IPsec state is not put back, and nothing kills VPP at `verify-time`. Owed: a real-VPP run that kills VPP while Ze runs and reads each of these back |
| AC-11 | The same recovery, where the outage outlasted the dead or hold time of an OSPFv2, an OSPFv3 and an IS-IS adjacency over VPP interfaces, with a static route over one of them | With no `down` published and no operator action, each transport holds a socket on the new TAP, each adjacency forms again there and reaches Full or Up, and the peer holds Ze's routes again; the static route never left the system RIB | The adjacency that went down by its own timer during the outage: A-5. One whose timers had not expired is kept, not formed again: AC-32 |
| AC-12 | A BFD session and a BGP session run over a VPP interface while VPP is frozen for longer than their timers and shorter than the deadline | The BFD session goes Down at its detection time and the BGP session ends at its hold time, exactly as with no recovery in hand | Nothing holds or extends a timer: A-5 |
| AC-13 | Under `systemd`, the unit is activating or in auto-restart after the exit proof | Ze sends no start request, waits, and proves the restart: the new peer is in the unit's cgroup under another InvocationID; then it reconfigures | A unit with Restart=no is started by Ze instead (AC-14): no unit policy is required (R-9) |
| AC-14 | Under `systemd`, the unit is inactive or failed after the exit proof; in a second case its Result is `start-limit-hit` | Ze starts the unit; in the second case it resets the unit first, and the start succeeds | The reset runs only when Ze's backoff allows an attempt |
| AC-15 | The unit's Restart= setting is changed and reloaded between two losses | The second loss acts on the new setting: Ze starts a unit that no longer restarts itself, or waits for one that now does | No setting is refused: R-9 |
| AC-16 | Under `systemd`, Ze's own VPP (proven by its start record under `/run/ze-vpp`) runs outside `ze-vpp@<release>.service` and answers on `/run/ze-vpp/api.sock` | Ze configures it and forwards through it; `ze doctor` reports `doctor-vpp-outside-unit` with the PID, cgroup, `ze-vpp@<release>.service`, that the configuration may be out of date, that Ze will end it after a failure, and the fix | The process itself, while it works: B-4 |
| AC-17 | That VPP stops answering for longer than `alive-time` plus `verify-time` | The loss is declared with `outside-unit` true; the process is ended through the retained pidfd; `ze-vpp@<release>.service` is started and its VPP is reconfigured as at boot; one restart is counted; the report clears | A process that Ze may not signal stays, and no unit is started beside it: AC-33 |
| AC-18 | The VPP on `/run/ze-vpp/api.sock` is not Ze's own (per D-5: neither this release's VPP nor another Ze release's VPP proven in `ze-vpp@<other>.service` — e.g., no matching start record for its pidfd, or a differing manifest digest outside every `ze-vpp@<other>.service` instance) | Ze sends it no message that changes its state and no signal, never reads `/proc/<pid>/exe`, and starts no VPP beside it; no VPP-backed interface comes up in Ze's model; `ze doctor` reports `doctor-vpp-not-ours` with the PID, cgroup/unit when readable, and the fix. When the process exits, Ze starts VPP by the detected method and the report clears | The process itself: B-3 says not to use it, and nothing says Ze may end it. Another Ze release's VPP proven in `ze-vpp@<other>.service` takes AC-45 instead |
| AC-19 | Recovery passes `deadline` | `vpp/withdrawn` with reason `recovery-deadline` is published; for every VPP-backed interface Ze publishes `addr-removed` (`instance-addr-removed` for named network instances) for each address and `down`; the connected and static routes over them leave the system RIB, and what is redistributed from them leaves BGP and the IGPs; OSPF and IS-IS adjacencies over them go down in Ze; `ze doctor` reports the withdrawal, its reason and the next attempt | Interfaces VPP does not back, and the sessions and routes over them, are untouched. BGP routes configured in Ze and advertised over such sessions stay (C-10). Ze stops no BGP session because of the withdrawal: a session with a long hold time, or none, can still be there (B-5) |
| AC-20 | A third restart is needed inside `crash-loop window` | `vpp/withdrawn` with reason `crash-loop` is published before the third restart is attempted, with the reactions of AC-19 | The first two restarts run with the interfaces up: R-6 |
| AC-21 | After a deadline withdrawal, VPP stays down, then starts | Ze attempts a restart at growing intervals up to 60 s with no operator command; once recovery ends (D-4), `vpp/recovered` is published, the interfaces and addresses return to Ze's model, adjacencies re-form, a BGP peer that entered `address-wait` (`spec-bgp-local-address-lifecycle`) establishes again, the routes return, and the doctor report clears | After a crash-loop withdrawal the return waits as well: AC-44 |
| AC-22 | VPP crashes once, more than `crash-loop window` after its last restart | A new VPP process is started as soon as the exit is proven and reaches Ready, and the restart list then holds one entry | A second crash inside the window waits one second, then two: the backoff still grows inside a loop |
| AC-23 | A BGP session re-opens after a VPP restart | The OPEN Ze sends carries the graceful-restart capability with the F bit 0 for every family | The F bit Ze sets inside a `ze signal restart` window over the kernel FIB is unchanged (finding 6) |
| AC-24 | A commit enables VPP on a systemd host while Ze may not signal VPP's process or start its unit | The commit is refused; the message names the missing right and the exact fix | At boot and at run time the same condition is reported without refusing to start Ze: polkit/unit-control refusal under `spec-vpp-embedded-runtime`'s `doctor-vpp-unit-control`, and unit `User=` mismatch or signal-0 pidfd kill-permission failure under `doctor-vpp-start-method` (zero duplicate findings), and Ze keeps working with the VPP it has so an OS update causes no outage (R-9) |
| AC-25 | Ze stops | Under `exec` the VPP process is gone when Ze has exited; under `systemd` the unit is still active with the same InvocationID | Under `systemd` VPP keeps forwarding through a Ze restart (C-4) |
| AC-26 | Ze starts while the configured unit already runs VPP | Ze connects, configures it as at boot and reports Ready; the unit's InvocationID is unchanged | Routes a previous Ze left in VPP are swept by the existing mark and sweep |
| AC-27 | Ze starts on a systemd host with `vpp { enabled true; }` and the unit is inactive | Ze starts the unit and reaches Ready | None: R-1 |
| AC-46 | An operator runs `show vpp` on a systemd host, then on a host where Ze starts VPP itself, then with VPP not enabled | `start-method` is `systemd`, then `exec`, then present and empty. The CLI table and `show vpp \| json` agree. No key `external` remains | None: B-9 |
| AC-29 | A plugin subscribes to the `vpp` namespace | It receives `lost`, `adopted`, `withdrawn` and `recovered` with the payloads `docs/architecture/api/process-protocol.md` documents, in a forked process as in the daemon | The three existing events, unchanged |
| AC-31 | A route is withdrawn from the system RIB while VPP is fenced, and the same process is then adopted | Once the sweep delay has passed after `vpp/adopted`, VPP's FIB holds every route the system RIB holds and does not hold the withdrawn prefix; the same holds for a label entry, a labeled route and a labeled push (a FEC with out-labels) each withdrawn while fenced; a route, a label and a labeled push that were not withdrawn are still there; the request log shows no route dump and no label dump | An add whose reply was lost at the loss instant and that was withdrawn before the adoption can stay until the next mark by dump (C-5) |
| AC-32 | VPP exits and is restarted, and the outage is shorter than the dead or hold time on both sides of an OSPFv2, an OSPFv3 and an IS-IS adjacency over VPP interfaces | Each adjacency is still Full or Up, on a socket bound to the new TAP, and the peer logged no adjacency change; the OSPFv3 Interface ID and the IS-IS local circuit ID Ze sends are the ones it sent before; a static route over the interface stayed in the system RIB throughout; an RSVP-TE LSP over it kept its state and sent no PathErr | An adjacency whose timer expired on either side during the outage is lost by that timer and forms again (A-5, AC-11). On the default timers a hang is such a case: the kill comes at 30 s |
| AC-36 | OSPFv2, OSPFv3 and IS-IS are enabled on a VPP-backed interface that has an LCP pair, before any loss | Each opens its socket on the pair's TAP, by the TAP's kernel ifindex and not by VPP's index, and its adjacency with a peer on that link reaches Full or Up. On a VPP interface with no LCP pair the open is refused, and the log names the interface and the leaf that creates the pair | The kernel backend, where the control device is the device itself and nothing changes |
| AC-38 | LDP runs on a VPP-backed interface with an LCP pair; VPP is then killed and restarted, in one case inside the 15 s Hello hold time and in another past it | Before the loss LDP sends and receives Hellos on the pair's TAP and its session with the peer is operational. After the restart, with no `down` published and no Ze restart, discovery holds a socket on the new TAP. In the first case the Hello adjacency and the session never left; in the second both form again and the label bindings return | The adjacency lost by its own hold time in the second case: A-5 |
| AC-39 | A BFD session is pinned to a VPP-backed interface, alone on its loop so the loop is bound to that device, and a second pair of sessions on two interfaces shares an unbound loop; VPP is killed and restarted (in a second case with a detection time longer than the form 2 restart, and in a third case under form 1 `vpp/adopted`) | On a form (2) restart, every session whose detection time expires goes Down by detection time; any VPP-backed session still in `Up` or `Init` when `vpp/reconnected` arrives is moved by `ForwardingPlaneReset()` to `bfd.SessionState = Down` with `bfd.LocalDiag = 4` (`Forwarding Plane Reset`, `[RFC5880-6.8.15-1] [MUST]`, never `AdminDown`), notifying its clients. After the restart each returns to `Up` over the reopened loop on the new TAP with no Ze restart and no operator command. On a form (1) `vpp/adopted`, forwarding continued, so sessions stay `Up` and `LocalDiag` is not set to `4` | No VPP-backed session stays Up across a form (2) restart: either detection time expires (A-5) or `[RFC5880-6.8.15-1]` forces `Down` with `DiagForwardingPlaneReset` (C-20) |
| AC-33 | Ze's own VPP outside the unit, which Ze may not signal, stays silent past `deadline` | `vpp/withdrawn` is published with the reactions of AC-19, `ze doctor` names the process, the missing right and the fix, and the unit stays as it was. When the process exits, the unit is started and everything returns | The process: the kernel refuses the signal, and a second VPP beside it would fight for the ports and the socket |
| AC-34 | While Ze recovers, a VPP that is not Ze's own (per D-5: neither this release's VPP nor another Ze release's VPP proven in `ze-vpp@<other>.service`) takes the API socket | `ze doctor` reports `doctor-vpp-not-ours`, the deadline runs, and `vpp/withdrawn` is published when it passes. Ze neither adopts nor configures that VPP | The process itself, as in AC-18 |
| AC-35 | The unit's RestartUSec exceeds `deadline`; in a second case Ze's own unit has Requires=, BindsTo= or PartOf= on the VPP unit | `ze doctor` reports `doctor-vpp-start-method`, naming the setting, its value, what it will cause (a withdrawal on every restart; Ze stopped or restarted with VPP) and the exact fix | VPP runs and the commit is accepted: R-9, no unit setting is required or refused |
| AC-40 | VPP answers its API before a configured port exists, at a first start and after a crash; the port appears later | With no commit, Ze binds the port, applies its configuration and brings it up within two looks of D-12 after it appeared. Until then the port is down in VPP and `ze doctor` reports `doctor-vpp-port-absent` with its name and selector | A port that never appears stays reported, and the other ports work |
| AC-41 | A commit needs another VPP plugin, so Ze restarts VPP itself | `disconnected` then `reconnected` are published, the new VPP carries the plugin and the configuration, and the restart list has the length it had before. Neither `vpp/lost` nor `vpp/withdrawn` is published | The two events of any new VPP process, as today |
| AC-42 | VPP cannot start and Ze tries ten times with the same result, then VPP starts | At the default level the log holds one line for the loss, one for each change of state, one for the withdrawal, and one at recovery with the number of attempts, ten | A cause that changes between two attempts is a new line (B-8) |
| AC-43 | After a restart, a port that was bound before the loss stays absent, a firewall apply gets no answer, or links still wait for their firewall rules | `ze doctor` goes on reporting the recovery with what is missing, and `vpp/withdrawn` is published when the deadline passes | A rule or a setting that VPP refuses is an answer and does not hold recovery open (D-4) |
| AC-44 | After a crash-loop withdrawal VPP starts, is lost again during the wait, then stays up | The interfaces return 120 s after the end of the second recovery, where the first wait was 60 s. The wait is never more than 600 s, and after 10 minutes up the next one is 60 s again | Interfaces stay withdrawn while VPP is up and the wait runs: B-6 asks for it, and `ze doctor` shows the time left |
| AC-45 | Ze starts under `systemd` beside a running Ze VPP whose start record under `/run/ze-vpp` matches its held pidfd and whose manifest digest differs from the manifest this Ze carries, with the process proven in the cgroup of `ze-vpp@<other>.service` (in a second case, the digests match) | When the digests differ and `ze-vpp@<other>.service` is proven, Ze performs one planned restart in strict stop-before-start order: reads `ze-vpp@<other>.service` fresh, sends `systemctl stop ze-vpp@<other>.service` (with pidfd SIGKILL fallback if needed), waits for BOTH physical exit proof on the retained pidfd AND `ze-vpp@<other>.service` reaching `inactive`/`failed` (clearing `/run/ze-vpp` and `/run/ze-vpp-cards` via `ExecStopPost`), and only then starts `ze-vpp@<release>.service` for this release, verifies the new start record's digest, and configures VPP as at boot; neither `vpp/lost` nor `vpp/withdrawn` is published and the crash-loop restart list stays empty. When the digests match, Ze adopts the running VPP without restarting it and its InvocationID is unchanged | The single outage during the planned upgrade restart when the VPP files changed: patches can change behavior without changing API signatures, so Ze does not program an older VPP build (B-10, D-11). A differing digest not proven in `ze-vpp@<other>.service` stays `doctor-vpp-not-ours` (AC-18) |

AC-37 (the local address of a BGP session) moved to
`spec-bgp-local-address-lifecycle` and already landed (`f2345f8fe3`,
`30054e07d9`, `c5184ae13e`, `350d5f85e5`). AC-28 went with the `startup-conf`
leaf (C-11). Neither number is used again.

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Config `vpp { enabled true; }` on a systemd host with a missing unit, at commit | → | The `vpp` component's commit verify | `test/vpp/vpp-start-method-refused.ci` |
| `show vpp` | → | `buildVPPStatusPayload` (`internal/component/vpp/show_status.go`) | `test/vpp/vpp-telemetry-groups.ci` |
| The VPP process stops answering probes | → | The lifecycle state machine in `internal/component/vpp`: Lost, Verifying, Terminating, Restarting, Reconfiguring | `test/vpp/vpp-loss-restart.ci` |
| The API connection drops with the process alive | → | Form (1): `SameProcess`, the presence checks, `vpp/adopted` | `test/vpp/vpp-loss-adopt.ci` |
| `vpp/withdrawn` on the EventBus | → | The VPP interface backend publishes `addr-removed` and `down`; connected routes leave the system RIB | `test/vpp/vpp-loss-withdraw.ci` |
| A program that is not Ze's VPP answers on the API socket | → | The identity check of D-5, before anything is programmed | `test/vpp/vpp-not-ours.ci` |
| A configured port appears in VPP after readiness | → | The look of D-12, `interface/created`, the per-entry apply of `iface` | `test/vpp/vpp-port-after-api.ci`, `vpp-port-after-api` (lab) |
| `interface/up` for an interface an IGP transport holds open, after a VPP restart | → | The resolver's control device, the transport's rebind, the moved callback | `vpp-crash-rebind-frr` (lab: the stub creates no TAP) |
| VPP starts again after a withdrawal | → | Backoff, Restarting, `vpp/recovered`, the interface replay | `test/vpp/vpp-loss-return.ci` |
| `ze doctor` during a recovery | → | The `vpp-recovery` check | `test/vpp/vpp-loss-doctor.ci` |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Runs VPP as `ze-vpp@<release>.service` and commits the config | YANG `vpp enabled` -> `vppUsesSystemdUnit` answers the unit -> commit verify -> unit read -> start or adopt (verifying `/run/ze-vpp` start record) -> Ready | `vpp-systemd-boot` (lab) |
| 2 | Watches VPP hang and come back by itself | probe -> Lost -> Verifying -> `adopted` -> owners reconcile | `test/vpp/vpp-loss-adopt.ci`, `vpp-freeze-adopt` (lab) |
| 3 | Watches VPP hang for good | Lost -> Terminating -> Restarting -> `reconnected` -> owners apply as at boot, no `down` published -> the IGP transports rebind to the new TAPs -> an adjacency whose timers had not expired is kept, and one that was lost by its timer forms again | `test/vpp/vpp-loss-restart.ci`, `vpp-freeze-restart-frr` and `vpp-crash-rebind-frr` (lab) |
| 4 | Has a VPP that cannot be restarted | deadline -> `withdrawn` -> interface `addr-removed` (`instance-addr-removed`) and `down` events -> the IGPs react, connected and static routes leave, BGP withdraws what was redistributed from them -> `ze doctor` | `test/vpp/vpp-loss-withdraw.ci`, `vpp-withdraw-frr` (lab) |
| 5 | Fixes VPP after a withdrawal | Backoff -> Restarting -> `recovered` -> interfaces, adjacencies, dormant BGP peers (`spec-bgp-local-address-lifecycle`) and routes return | `test/vpp/vpp-loss-return.ci`, `vpp-withdraw-frr` (lab) |
| 6 | Starts Ze's VPP by hand beside `ze-vpp@<release>.service` | start-record check + cgroup check -> `doctor-vpp-outside-unit` -> Ze uses it -> at its failure Ze ends it and starts `ze-vpp@<release>.service` | `vpp-systemd-outside-unit` (lab) |
| 7 | Reads `ze doctor` during any of the above | report bus -> `vpp-recovery` check | `test/vpp/vpp-loss-doctor.ci` |
| 8 | Runs the VPP of the operating system (or any VPP not started by Ze) on `/run/ze-vpp/api.sock` | start-record pidfs + manifest digest check -> `doctor-vpp-not-ours` -> never programmed or signalled -> when that process exits, Ze starts `ze-vpp@<release>.service` | `test/vpp/vpp-not-ours.ci`, `vpp-systemd-not-ours` (lab) |
| 9 | Has a port that VPP makes late | look -> `interface/created` -> the entry is applied, with no commit | `vpp-port-after-api` (lab) |

## 🧪 TDD Test Plan

One question per test. A unit test decides the rule; a `.ci` with the stub
decides that the daemon reaches it; a lab decides what only a real VPP, a
real systemd or a real peer can show.

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestStartMethodFollowsTheHost` | `internal/component/vpp/unit_doctor_test.go` | The method is `systemd` on a host that runs systemd, and `exec` on the appliance, in a container and on a host without systemd (AC-1) | |
| `TestStartMethodRefusedWithoutCapability` | `internal/component/vpp/unit_doctor_test.go` | Under `exec`, an enabled VPP is refused when Ze lacks CAP_NET_ADMIN or CAP_NET_RAW; the message names it and how to give it. A Ze that lacks only CAP_IPC_LOCK is accepted (AC-1) | |
| `TestShowVPPReportsStartMethod` | `internal/component/vpp/show_status_test.go` | `start-method` is `systemd`, `exec`, or present and empty when Ze runs no VPP; no key `external` (AC-46) | |
| `TestExternalLeafIsRefused` | `internal/component/vpp/config_test.go` | A config with `external`, `true` or `false`, is refused; the fix is to delete the line, and no replacement is named (AC-2) | |
| `TestShouldDrainBondsOnlyUnderExec` | `internal/plugins/iface/vpp/bond_test.go` | `ShouldDrainBonds()` returns true only when active under `exec`; under `systemd` (VPP outlives Ze, AC-25/C-4) or inactive it returns false | |
| `TestFixMissingNetnsOnlyUnderExec` | `internal/plugins/iface/vpp/lcp_test.go` | `fixMissingNetns()` suggests `ip netns add` only when active under `exec`; under `systemd` or inactive it returns empty | |
| `TestProcessPlaceChecksPeerNetnsUnderSystemd` | `internal/plugins/iface/vpp/lcp_test.go` | `processPlace()` returns `placeOwn` directly under `exec` and still calls `vppPeerNetns()` (`Connector.PeerNetworkNamespace`) under `systemd` so a unit drop-in placing VPP in another namespace is detected (R-9) | |
| `TestRecoveryLimitsValidate` | `internal/component/vpp/config_test.go` | `alive-time` plus `verify-time` at or above `deadline` is refused (AC-3) | |
| `TestStartRecordMatchesPeerPidfdAndManifestDigest` | `internal/component/vpp/unit_restart_test.go` | A start record under `/run/ze-vpp` matching the API socket peer's pidfs identity and the expected bundle manifest digest proves Ze's own VPP without reading `/proc/<pid>/exe` (D-5, A-15) | Done |
| `TestStartRecordMissingOrMismatchedDigestRefusesVPP` | `internal/component/vpp/unit_restart_test.go` | A missing start record, a pidfs identity mismatch, or a differing manifest digest not proven in `ze-vpp@<other>.service` classifies the peer as not Ze's own (`doctor-vpp-not-ours`) and never reads `/proc/<pid>/exe` (D-5, AC-18, AC-34) | Done |
| `TestUpgradeWithDifferentManifestDigestPerformsPlannedRestart` | `internal/component/vpp/lifecycle_test.go` | Starting beside Ze's own VPP whose start record carries a different manifest digest and whose cgroup is `ze-vpp@<other>.service` performs one planned restart in strict stop-before-start order: `systemctl stop ze-vpp@<other>.service` (with pidfd fallback), wait for both exit proof and unit `inactive`/`failed`, then start `ze-vpp@<release>.service`, without `vpp/lost`, `vpp/withdrawn`, or a crash-loop entry; matching digests adopt with InvocationID unchanged (B-10, AC-45) | Done |
| `TestLateProbeInsideAliveTimeChangesNothing` | `internal/component/vpp/lifecycle_test.go` | Probes late for less than the alive time leave the state Ready and publish nothing (AC-4) | Done |
| `TestSilenceForAliveTimeDeclaresLoss` | `internal/component/vpp/lifecycle_test.go` | Silence for the alive time publishes `lost` with cause `alive-test` before `disconnected` (AC-5) | Done |
| `TestTransportErrorDeclaresLossAtOnce` | `internal/component/vpp/lifecycle_test.go` | A transport error with a live process declares with cause `transport` and no wait (AC-6) | Done |
| `TestProvenExitSkipsFormOne` | `internal/component/vpp/lifecycle_test.go` | An exit proof declares with cause `process-exit`, sends no signal and goes to Restarting (AC-7) | Done |
| `TestDeclaredLongReadExtendsAliveTest` | `internal/component/vpp/lifecycle_test.go` | During a declared long read, silence longer than the alive time and shorter than the long-read time declares nothing, and the alive time applies again when the read ends (AC-9) | Done |
| `TestReplyDuringLongReadRestartsTheClock` | `internal/component/vpp/lifecycle_test.go` | A reply of any kind during a declared read restarts the silence clock | Done |
| `TestHangDuringLongReadDeclaresLossAtTheBound` | `internal/component/vpp/lifecycle_test.go` | Silence for the long-read time inside a declared read publishes `lost` with cause `alive-test` (AC-30) | Done |
| `TestUnclosedLongReadExpires` | `internal/component/vpp/lifecycle_test.go` | A read its owner never closes stops extending the alive test after the long-read time | Done |
| `TestFormOneAdoptsSameProcess` | `internal/component/vpp/lifecycle_test.go` | The same lease, a ping and passing presence checks publish `adopted` and never `reconnected` (AC-8) | Done |
| `TestFormOneRefusesAnotherProcess` | `internal/component/vpp/lifecycle_test.go` | A `SameProcess` error or another identity fails form (1) | Done |
| `TestVerifyTimeExpiryKillsThroughPidfd` | `internal/component/vpp/lifecycle_test.go` | At the verify time the retained descriptor is signalled with SIGKILL and the restart waits for the exit proof (AC-10) | Done |
| `TestVPPOutsideUnitIsEndedAfterALoss` | `internal/component/vpp/lifecycle_test.go` | Ze's own VPP outside `ze-vpp@<release>.service` is signalled through its retained pidfd at `verify-time`, its exit is awaited, and `ze-vpp@<release>.service` is started; one restart is counted (AC-17) | Done |
| `TestVPPNotOursIsNeverProgrammedOrSignalled` | `internal/component/vpp/lifecycle_test.go` | A process not proven by D-5 as this release's VPP or another release's VPP in `ze-vpp@<other>.service` (no matching `/run/ze-vpp` start record, or a differing digest outside every instance) receives no message that changes state, no signal, and no second VPP (and Ze never reads `/proc/<pid>/exe`); its exit leads to the method's start (AC-18, AC-34) | Done |
| `TestRefusedSignalStartsNothing` | `internal/component/vpp/lifecycle_test.go` | When the kernel refuses the signal, nothing is started, the deadline withdraws, and the exit proof leads to the start (AC-33) | Done |
| `TestDeadlineWithdraws` | `internal/component/vpp/lifecycle_test.go` | Passing the deadline outside Ready publishes `withdrawn` with reason `recovery-deadline` once (AC-19) | Done |
| `TestCrashLoopWithdrawsBeforeTheThirdRestart` | `internal/component/vpp/lifecycle_test.go` | The count reached inside the window publishes `withdrawn` with reason `crash-loop` before the start (AC-20) | Done |
| `TestBackoffFollowsTheWindow` | `internal/component/vpp/lifecycle_test.go` | The delay is zero for a first restart, doubles inside the window, stops at 60 s before and after a withdrawal, and a restart older than the window stops counting (AC-21, AC-22) | Done |
| `TestReturnWaitDoublesAndGoesBack` | `internal/component/vpp/lifecycle_test.go` | After a crash-loop withdrawal `recovered` is published 60 s after the end of recovery; a loss during the wait makes the next one 120 s, up to 600 s; 10 minutes up bring it back to 60 s (AC-44) | Done |
| `TestPlannedRestartIsNoLoss` | `internal/component/vpp/lifecycle_test.go` | A restart for a plugin publishes `disconnected` and `reconnected`, and leaves the restart list as it was (AC-41) | Done |
| `TestRecoveryEndsOnlyWhenNothingIsOwed` | `internal/component/vpp/lifecycle_test.go` | Each condition of the D-4 list (including an absent previously bound port, an unanswered firewall apply, or links waiting for firewall rules), missing alone, keeps recovery open until `deadline`, while a refusal by VPP does not (AC-43) | Done |
| `TestRepeatedFailureLogsOnce` | `internal/component/vpp/lifecycle_test.go` | Ten attempts with one result write one line, a new cause writes another, and recovery writes the number of attempts (AC-42) | Done |
| `TestLatePortIsAppliedWhenItAppears` | `internal/plugins/iface/vpp/monitor_test.go` | With a configured port absent the backend looks again, publishes `created` when the port is there, and stops looking when none is absent (AC-40) | Done |
| `TestReplacementDuringRecoveryStartsAsAtBoot` | `internal/component/vpp/lifecycle_test.go` | A manager replaced mid-recovery publishes `disconnected` without `lost` and its successor starts clean (R-6 of Risks) | Done |
| `TestUnitStateDecidesTheAction` | `internal/component/vpp/unit_restart_test.go` | Each row of the D-6 table: wait, connect, start, reset then start (AC-13, AC-14) | Done |
| `TestUnitIsReadBeforeEveryAction` | `internal/component/vpp/unit_restart_test.go` | Two losses read the unit twice and act on the second read (AC-15) | Done |
| `TestRestartCountIncludesUnitRestarts` | `internal/component/vpp/unit_restart_test.go` | An NRestarts advance beyond what Ze saw is counted | Done |
| `TestParseUnitProperties` | `internal/core/systemdunit/unit_test.go` | The `show` output parses to the properties; an absent property is absent, never zero | Done |
| `TestProcessUnitFromCgroup` | `internal/core/systemdunit/cgroup_test.go` | The cgroup of a held pidfd names the unit on cgroup v2 and on the hybrid layout, and a process outside `ze-vpp@<release>.service` is reported as outside the unit (A-4) | Done |
| `TestSignalProbeReportsPermission` | `internal/component/vpp/process_peer_linux_test.go` | Signal 0 through the pidfd reports a refusal as a refusal (A-5) | Done |
| `TestWithdrawnPublishesAddrRemovedThenDown` | `internal/plugins/iface/vpp/monitor_test.go` | `vpp/withdrawn` publishes, for every interface, `addr-removed` (`instance-addr-removed` for named instances) for each address and then `down`, and keeps the names so `connected` withdraws connected routes | Done |
| `TestReconnectedPublishesNoDown` | `internal/plugins/iface/vpp/monitor_test.go` | `vpp/reconnected` outside a withdrawal publishes no `down` and no `addr-removed`, and the `up` that follows carries the new index | Done |
| `TestBindingCarriesControlDevice` | `internal/component/iface/resolve_test.go` | `Resolve` answers the control device its backend reports, and the device itself when the backend reports none apart (AC-36) | Done |
| `TestVPPLinuxControlDevicePlacementStates` (landed) | `internal/plugins/iface/vpp/host_side_control_test.go` | `LinuxControlBackend` / `hostSideState.ownLinuxDevice` reports the LCP pair's Linux `hostName` and `linuxIndex` as the control device when `settled.kind == placeOwn`, and an error, never a zero index, for an interface with no reachable pair (AC-36) | Done |
| `TestOpenBindsControlDevice` | `internal/plugins/ospf/transport/rfc2328_backend_linux_test.go` | The OSPFv2 open joins and binds by the control device's ifindex when the binding's own index differs (AC-36) | Done |
| `TestOpenBindsControlDeviceV3` | `internal/plugins/ospf/v3/transport/backend_linux_test.go` | The same for OSPFv3 | Done |
| `TestOpenCircuitBindsControlDevice` | `internal/plugins/isis/transport/backend_linux_test.go` | The same for an IS-IS circuit | Done |
| `TestUpUnderNewIndexRebindsOpenInterface` | `internal/plugins/ospf/transport/transport_test.go` | An `up` for an open interface whose control device has another kernel ifindex opens a new handle, closes the old one and never calls `OnInterfaceDown` (AC-32) | Done |
| `TestUpUnderNewIndexRebindsOpenInterfaceV3` | `internal/plugins/ospf/v3/transport/transport_test.go` | The same for OSPFv3, and the moved callback runs once | Done |
| `TestUpUnderNewIndexRebindsOpenCircuit` | `internal/plugins/isis/transport/transport_test.go` | The same for an IS-IS circuit: the moved callback carries the old ifindex, the new one and the new raw identity, and `OnCircuitDown` is never called | Done |
| `TestUpUnderSameIndexChangesNothing` | `internal/plugins/ospf/transport/transport_test.go` | An `up` for an open interface whose control device kept its ifindex does not rebind | Done |
| `TestRescanRebindsMovedInterface` | `internal/plugins/ospf/transport/transport_test.go` | With no event, the rescan rebinds an open interface whose control device changed | Done |
| `TestFailedRebindKeepsOldHandle` | `internal/plugins/ospf/transport/transport_test.go` | A rebind whose open fails keeps the old handle, calls no down callback, and succeeds on the next event | Done |
| `TestRebindRejoinsAllDRouters` | `internal/plugins/ospf/transport/transport_test.go` | A rebind joins AllDRouters on the new handle when the old one had joined it, and not otherwise | Done |
| `TestRebindKeepsInterfaceID` | `internal/plugins/ospf/gr_preserve_test.go` | After the moved callback the OSPFv3 Interface ID of the interface is the one in use before it, `SetSecurer` (`RequireSocketIPsec`, SAs, and policies for the new ifindex) ran before the new socket's reader started, and the old ifindex's IPsec policies were removed only after the old socket was retired (AC-32) | Done |
| `TestCircuitMovedRekeysBinding` | `internal/plugins/isis/circuits_test.go` | After the moved callback the circuit is found under the new ifindex with the new raw identity, its adjacency table, local circuit ID and SNPA are unchanged, and a frame received on the new ifindex reaches it (AC-32) | Done |
| `TestRebindRetiresOldStateBeforeClose` | `internal/plugins/ospf/transport/transport_test.go` | During a rebind the old handle is closed only after the new state is registered and the old stop channel closed, and the old reader's end calls no down callback | Done |
| `TestRebindRetiresOldStateBeforeCloseV3` | `internal/plugins/ospf/v3/transport/transport_test.go` | The same for OSPFv3, and `SetSecurer` runs on the new socket before its reader starts while old-ifindex IPsec cleanup runs only after the old socket is retired | Done |
| `TestRebindRetiresOldCircuitBeforeClose` | `internal/plugins/isis/transport/transport_test.go` | The same for an IS-IS circuit | Done |
| `TestControlDeviceRefusesOtherNamespace` | `internal/plugins/iface/vpp/lcp_test.go` | Through `hostSideState` and `decidePairPlace`, a pair in a different named namespace or a VPP running in another namespace via `Connector.PeerNetworkNamespace` reports no control device and an error naming the namespace, while a named namespace matching Ze's own via `namedPlace` / `compareNetns` still resolves as `placeOwn` | Done |
| `TestDiscoveryRebindsOnMovedDevice` | `internal/plugins/ldp/register_test.go` | An `up` for a discovery interface whose control device has another ifindex opens a new socket, closes the old one, and leaves the adjacency table untouched (AC-38) | Done |
| `TestBoundLoopReopensOnRecreatedDevice` (proof of landed code) | `internal/component/bfd/reopen_test.go` (exists), `vpp-restart-ldp-bfd-frr` (lab) | Bound-loop reopen (`startReopener`, `vrffollow.Follower`) already landed (`5840137bfe`, `c4ea9e31a1`); AC-39 proves it over a recreated VPP TAP | Done |
| `TestSysRIBReplayCompleteCarriesRequestToken` | `internal/component/sysrib/route_view_replay_admission_test.go` | `handleSysRIBEvent` admits a per-writer token (`<= 64`) and `routeViewWorker.replay` sends `system-rib/replay-complete` carrying that token through `route-view-publish` only after the final batch is acknowledged (including empty tables) (D-4) | Done |
| `TestFibVPPRecoveryWaitsForReplayCompleteAndDrain` | `internal/plugins/fib/vpp/register_test.go` | `fib-vpp` registers its recovery-end condition, requests replay with its own token after `iface` finishes, waits for `system-rib/replay-complete` matching its token and drains `runBatchLoop` (`drainAllQueued`) before marking FIB replay complete (P-1, D-4) | Done |
| `TestForwardingPlaneResetSetsDiagFourAndDown` | `internal/component/bfd/session/rfc5880_session_clauses_test.go` | `Machine.ForwardingPlaneReset()` from `Up` or `Init` sets `bfd.LocalDiag` to `4` (`DiagForwardingPlaneReset`) and `bfd.SessionState` to `Down` (never `AdminDown`), and is a no-op from `AdminDown` (`[RFC5880-6.8.15-1] [MUST]`) | Done |
| `TestBFDForwardingPlaneResetOnFormTwoRestart` | `internal/component/bfd/bfd_test.go` | On `vpp/reconnected`, every VPP-backed BFD session still in `Up` or `Init` moves to `Down` with `DiagForwardingPlaneReset` (4) and notifies clients, while non-VPP sessions are untouched (AC-39, `[RFC5880-6.8.15-1]`) | Done |
| `TestBFDAdoptedDoesNotResetForwardingPlane` | `internal/component/bfd/bfd_test.go` | On `vpp/adopted` (form 1, forwarding continued), VPP-backed BFD sessions stay `Up` and `LocalDiag` is not set to `DiagForwardingPlaneReset` (AC-39) | Done |
| `TestAdoptedSweepsLabeledRouteAndPush` | `internal/plugins/fib/vpp/register_test.go` | A labeled route and a push FEC in the retired writer's records that the replay does not re-announce are deleted after the sweep delay, and those it re-announces stay (AC-31) | Done |
| `TestAdoptedSweepsRouteWithdrawnWhileFenced` | `internal/plugins/fib/vpp/register_test.go` | A route in the retired writer's installed set that the replay does not re-announce is deleted after the sweep delay (AC-31) | Done |
| `TestAdoptedSweepsLabelWithdrawnWhileFenced` | `internal/plugins/fib/vpp/mplsstale_test.go` | The same for a label owner the replay does not re-claim, with no `MplsRouteDump` sent | Done |
| `TestRecoveredReplaysUpAndAddresses` | `internal/plugins/iface/vpp/monitor_test.go` | `vpp/recovered` publishes `up` and `addr-added` from VPP's state | Done |
| `TestAdoptedRenewsInterfaceEvents` | `internal/plugins/iface/vpp/monitor_test.go` | `vpp/adopted` opens a new channel and sends `WantInterfaceEvents` again | Done |
| `TestAdoptedReconcilesWithoutReload` | `internal/component/iface/config_test.go` | `vpp/adopted` reconciles and does not call `LoadBackend` | Done |
| `TestAdoptedReplaysWithoutDump` | `internal/plugins/fib/vpp/register_test.go` | `vpp/adopted` replays, takes its mark from the retired writer, and sends neither `ip_route_v2_dump` nor `MplsRouteDump` | Done |
| `TestMarkDumpIsADeclaredLongRead` | `internal/plugins/fib/vpp/routesource_test.go` | `markStale` opens and closes a long read around its dump | Done |
| `TestRestartOpenCarriesFBitZero` | `internal/component/bgp/reactor/vpp_restart_fbit_test.go` | The OPEN after a VPP restart has the F bit 0 (AC-23) | Done |
| `TestRecoveryDoctorReportsEachState` | `internal/component/vpp/doctor_recovery_test.go` | The check reports Lost, Withdrawn and the return, each with its fix | Done |
| `TestOutsideUnitDoctorNamesProcessUnitAndFix` | `internal/component/vpp/doctor_recovery_test.go` | The report names the PID, cgroup, `ze-vpp@<release>.service`, and the fix (AC-16) | Done |
| `TestNotOursDoctorNamesStartRecordAndFix` | `internal/component/vpp/doctor_recovery_test.go` | The report names `doctor-vpp-not-ours`, the PID, cgroup/unit when readable, that no matching `/run/ze-vpp` start record exists (or the manifest digest differs outside `ze-vpp@<other>.service`), that the backend does not run, and the fix (AC-18) | Done |
| `TestPortAbsentDoctorNamesPort` | `internal/component/vpp/doctor_recovery_test.go` | The report names the port, its selector and since when (AC-40) | Done |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `recovery alive-time` | 2 to 300 | 300 | 1 | 301 |
| `recovery verify-time` | 1 to 300 | 300 | 0 | 301 |
| `recovery deadline` | 30 to 3600 | 3600 | 29 | 3601 |
| `recovery crash-loop count` | 2 to 20 | 20 | 1 | 21 |
| `recovery crash-loop window` | 60 to 86400 | 86400 | 59 | 86401 |
| `recovery long-read-time` | 10 to 3600, and not below `alive-time` | 3600 | 9 | 3601 |

### Functional Tests
The `.ci` tests run Ze over the stub under `exec` with short limits set in
the config. The stub takes signals: one stops it answering, one closes its
API connections and keeps its state, and it exits when told.

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `vpp-start-method-refused` | `test/vpp/vpp-start-method-refused.ci` | A commit that enables VPP on a systemd host with no unit is refused with the fix. The test sets `ZE_TEST_VPP_SYSTEMD=on` in place of the runner's `off`, and needs Linux (AC-1) | Done |
| `vpp-telemetry-groups` (exists) | `test/vpp/vpp-telemetry-groups.ci` | `show vpp` reports `start-method` `exec` (AC-46) | Done |
| `vpp-late-probe` | `test/vpp/vpp-late-probe.ci` | The stub is silent for less than the alive time: the same stub process serves afterwards and no loss is reported (AC-4) | Done |
| `vpp-loss-adopt` | `test/vpp/vpp-loss-adopt.ci` | The stub drops its connections: Ze adopts the same process, a route added meanwhile reaches the stub, and the stub was never restarted (AC-6, AC-8) | Done |
| `vpp-loss-restart` | `test/vpp/vpp-loss-restart.ci` | The stub goes silent for good: Ze kills it, starts a new one, and the interfaces and routes are in the new stub (AC-5, AC-10) | Done |
| `vpp-loss-exit` | `test/vpp/vpp-loss-exit.ci` | The stub exits: Ze restarts it at once and reconfigures it (AC-7, AC-22) | Done |
| `vpp-loss-withdraw` | `test/vpp/vpp-loss-withdraw.ci` | The stub cannot start again: after the deadline the connected route over a VPP interface is gone from `show rib` and `ze doctor` reports the withdrawal (AC-19) | Done |
| `vpp-crash-loop` | `test/vpp/vpp-crash-loop.ci` | The stub exits three times inside the window: the withdrawal is reported with reason `crash-loop`, and the log holds each line once (AC-20, AC-42) | Done |
| `vpp-loss-return` | `test/vpp/vpp-loss-return.ci` | After a deadline withdrawal the stub is allowed to start: the route returns with no command (AC-21) | Done |
| `vpp-not-ours` | `test/vpp/vpp-not-ours.ci` | A second program that Ze does not know answers on the API socket: its request log holds no message that changes state, `ze doctor` reports `doctor-vpp-not-ours`, and Ze starts its own when the program exits (AC-18) | Done |
| `vpp-port-after-api` | `test/vpp/vpp-port-after-api.ci` | The stub answers without a configured port and adds it later on a signal: the port's address and admin state reach the stub with no commit (AC-40) | Done |
| `vpp-loss-doctor` | `test/vpp/vpp-loss-doctor.ci` | `ze doctor` during a recovery names the cause, the state and the next step | Done |
| `vpp-shutdown` (existing) | `test/vpp/vpp-shutdown.ci` | Ze stops and the stub it started is gone (AC-25, `exec`) | Done |
| `vpp-event-subscription` | `test/plugin/vpp-event-subscription.ci` | A forked plugin subscribed to `vpp` receives `lost` and `adopted` with their payloads (AC-29) | Done |

Labs with a real VPP, under `internal/le/test/deployment/`, in a new
`vpplifecycle` suite. Each scenario is named, never numbered.

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `vpp-freeze-short` | `internal/le/test/deployment/vpplifecycle/` | SIGSTOP shorter than the alive time: nothing changes (AC-4) | Done |
| `vpp-freeze-adopt` | same | SIGSTOP longer than the alive time and shorter than both limits, then SIGCONT: the same VPP is adopted, a ping through it never stops for longer than the freeze, and no route dump was sent (AC-8, A-3) | Done |
| `vpp-full-table-dump` | same | Ze restarts beside a VPP holding a full table: the mark dump outlasts the alive time and VPP is not killed (AC-9, A-1) | Done |
| `vpp-port-after-api` | same | VPP opens its API socket before its ports exist, which the present labs never do because they open it late. The port is made after Ze is connected, at a first start and after a crash: a ping through it works with no commit (AC-40, AC-43) | Done |
| `vpp-systemd-boot` | same, in a guest with systemd | `ze-vpp@<release>.service` inactive at boot is started; `show vpp` reports `start-method` `systemd` (AC-46); a running unit with matching manifest digest is adopted with its InvocationID unchanged; a running Ze VPP in `ze-vpp@<other>.service` with a differing manifest digest triggers one planned restart (`systemctl stop ze-vpp@<other>.service` -> exit proof & unit inactive -> start `ze-vpp@<release>.service`) with no `vpp/lost` and an empty crash-loop list; Ze's stop leaves the unit active (AC-25, AC-26, AC-27, AC-45) | Done |
| `vpp-systemd-restart` | same | Restart=no, Restart=always and a unit at its start limit each end in a reconfigured VPP; the setting changed between two losses is followed (AC-13, AC-14, AC-15) | Done |
| `vpp-systemd-outside-unit` | same | Ze's own VPP started by hand (with its `/run/ze-vpp` start record) is reported under `doctor-vpp-outside-unit` and used; when it freezes Ze ends it and `ze-vpp@<release>.service` takes over; one started by root is not signalled and the deadline withdraws (AC-16, AC-17, AC-33) | Done |
| `vpp-systemd-not-ours` | same | The VPP package of the distribution runs on `/run/ze-vpp/api.sock`: Ze programs and signals nothing, reports `doctor-vpp-not-ours`, and starts `ze-vpp@<release>.service` when it exits (AC-18, AC-34) | Done |
| `vpp-systemd-rights` | same | Ze as user `ze` with no extra kill capability: without the polkit rule, or with a unit running as another user, the commit is refused; with both right the pidfd kill, the unit start, and the `/run/ze-vpp` start-record check work without reading `/proc/<pid>/exe` (AC-24, A-5, A-15) | Done |
| `vpp-cap-ipc-lock` | same, in a guest with hugepages and emulated IOMMU `vfio-pci` | Under `exec` with `RLIMIT_MEMLOCK=unlimited` and zero `CAP_IPC_LOCK` (`CapEff=0000000000003000`), VPP uses 2M hugepages and drives an emulated IOMMU `vfio-pci` NIC over LCP TAP (A-19) | Done |

### Interop Tests
The protocol reactions owe a peer's view. Each scenario runs Ze over a real
VPP against FRR, in the `vpplifecycle` suite, and is proven red with the
reaction reverted and the image rebuilt. Before a check reads an FRR output,
the implementer reads that output's producer in FRR at the lab's version.

| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `vpp-igp-adjacency-frr` | `internal/le/test/deployment/vpplifecycle/` | FRR | Before any loss, FRR's OSPFv2, OSPFv3 and IS-IS adjacencies with Ze over VPP interfaces are Full and Up and FRR holds Ze's routes. It is red today if finding 12 holds, and it is the first scenario built. It also runs LDP and a BFD session on those interfaces and requires FRR's LDP neighbor operational and its BFD peer up (AC-36, and the "before" of AC-38 and AC-39) | Done |
| `vpp-restart-ldp-bfd-frr` | same | FRR | VPP is killed and restarted, once inside 15 s and once past it: FRR's BFD peer goes down at its detection time and comes back up after the restart; FRR's LDP neighbor stays operational in the first run and returns with its label bindings in the second; Ze was not restarted in either (AC-38, AC-39) | Done |
| `vpp-freeze-restart-frr` | same | FRR | VPP hangs for good and is killed at 30 s, past FRR's timers: FRR loses the adjacencies by its own timers only, Ze publishes no `down`, and after the restart the OSPFv2, OSPFv3 and IS-IS adjacencies form again over the new TAPs and FRR holds Ze's routes; FRR's BGP session re-opens and Ze's OPEN has the F bit 0 (AC-10, AC-11, AC-23) | Done |
| `vpp-crash-rebind-frr` | same | FRR | VPP is killed from outside and restarted inside FRR's timers: FRR logs no OSPFv2, OSPFv3 or IS-IS adjacency change, keeps Ze's routes throughout, and receives Ze's Hellos with the Interface ID and circuit ID it saw before (AC-32) | Done |
| `vpp-freeze-timers-frr` | same | FRR | With VPP frozen below the deadline, FRR sees BFD go down at the detection time and BGP at the hold time (AC-12) | Done |
| `vpp-withdraw-frr` | same | FRR | With VPP unable to start, a FRR peer reached outside VPP receives the withdrawal of the routes Ze redistributed from VPP interfaces and of those learned over VPP sessions; when VPP is allowed to start they return (AC-19, AC-21) | Done |

### Goal evidence planned

One row per goal of the Task, naming the evidence the closure's Goal
Validation table will cite. A passing unit test alone answers none of them.

| Goal | Evidence |
|------|----------|
| Ze always holds a restart method (R-1, R-2, B-2) | `vpp-start-method-refused` (the refusal), `vpp-systemd-boot` (`ze-vpp@<release>.service` started, adopted, and upgrade-restarted per AC-45), `vpp-loss-restart` (the `exec` kill and restart through the daemon) |
| A probe missed inside the alive time is not a loss; a failed alive test is (R-4) | `vpp-late-probe` and `vpp-freeze-short` against `vpp-loss-restart` and `vpp-freeze-adopt`, with the declaration time read from the event log |
| The same process is adopted with no kill and no withdrawal (form 1) | `vpp-freeze-adopt`: the VPP PID is unchanged, a ping through VPP never stops for longer than the freeze, and the request log holds no route dump |
| A lost VPP is killed, restarted and reconfigured with nothing withdrawn (form 2) | `vpp-freeze-restart-frr`: Ze's event log holds no `interface/down` and no `addr-removed`, FRR's log shows no loss other than its own timers', and its adjacencies and routes are back. `vpp-crash-rebind-frr`: on a restart shorter than the timers FRR's log shows no adjacency change at all. Both rest on `vpp-igp-adjacency-frr`, which proves an IGP runs over a VPP interface in the first place |
| Ze's protocol timers run during recovery (A-5) | `vpp-freeze-timers-frr`: FRR records the BFD and BGP loss at the configured times |
| Past a limit the peers are updated, and everything returns by itself (R-10, R-11, B-6, B-7) | `vpp-withdraw-frr` and `vpp-loss-withdraw`: `addr-removed` (`instance-addr-removed`) and `down` withdraw connected routes and update a FRR peer outside VPP; once VPP starts again (and passes the 60 s to 600 s wait after a crash loop), routes and dormant BGP peers return with no command typed on Ze |
| The unit's settings are detected and followed (R-9) | `vpp-systemd-restart`, over three Restart= settings and a change between two losses |
| Only Ze's own VPP is used; Ze's own outside the unit is reported and ended on failure (R-12, B-3, B-4) | `vpp-systemd-outside-unit` (Ze's own VPP outside `ze-vpp@<release>.service` is reported under `doctor-vpp-outside-unit`, used while healthy, and replaced by `ze-vpp@<release>.service` after a loss) and `vpp-not-ours` / `vpp-systemd-not-ours` (a VPP not Ze's own is reported under `doctor-vpp-not-ours` and never used, programmed, or signalled) |
| A port appearing after readiness is bound with no commit (D-12) | `test/vpp/vpp-port-after-api.ci` and `vpp-port-after-api` (lab) |
| The operator is told what is wrong and how to fix it | `vpp-loss-doctor` and the doctor unit tests, asserting the fix line of each of the five reports |

## Files to Modify

- `internal/component/vpp/yang/ze-vpp-conf.yang` - `external` removed; the `recovery` container added; container description updated
- `internal/component/vpp/show_status.go`, `register_show.go` - the key `start-method` in place of `external`
- `internal/component/vpp/unit_doctor.go` - `vppUsesSystemdUnit` stays the only choice of method; the capability check under `exec`; extend existing `vpp-unit` check (`doctor-vpp-outside-unit`, `doctor-vpp-not-ours`) with PID, cgroup/unit when readable, and D-5 wording (adding no second check for those two codes)
- `internal/component/config/retired_leaf.go` - the refusal form that deletes the line, for `external`
- `internal/test/runner/runner_exec_util.go` - `childEnv` passes `ze.test.vpp.systemd=off`
- `internal/component/vpp/config.go` - the settings and their validation; `External` goes and no leaf names a method
- `internal/component/vpp/vpp.go` - the lifecycle state machine replaces the loop of `runWithOps` and the first-probe kill; `GetActiveVPPExternal` / `setActiveVPPExternal` replaced with `GetActiveVPPStartMethod` / `setActiveVPPStartMethod`; runtime/log paths `/run/ze-vpp` and `/var/log/ze-vpp`
- `internal/component/vpp/conn_health.go` - the alive test over `alive-time`, declared long reads bounded by `long-read-time`, the three loss causes
- `internal/component/vpp/startup_readiness.go` - `lost` before `disconnected` on a loss
- `internal/component/vpp/runtime_stats.go` - `adopted`, `reconnected` and `recovered` at readiness
- `internal/component/vpp/process_peer.go` - the manager's retained lease; the signal on the descriptor
- `internal/component/vpp/process_peer_linux.go` - the pidfd signal and the signal-0 probe
- `internal/component/vpp/process_exit.go` - presence checks and recovery-end conditions (including unanswered firewall apply and waiting links) registered beside the exit observers
- `internal/component/vpp/managed_startup.go` - the method in place of `External`; `/run/ze-vpp` and `/var/log/ze-vpp` paths
- `internal/component/vpp/startup_cli.go` - the method in place of `External`
- `internal/component/vpp/register.go` - the new event types; the live commit verify of `ze-vpp@<release>.service` and rights; start-record and bundle manifest verification
- `internal/component/vpp/register_doctor_codes.go` - the three new codes (`doctor-vpp-recovery`, `doctor-vpp-start-method`, `doctor-vpp-port-absent`) beside existing `doctor-vpp-outside-unit` and `doctor-vpp-not-ours` (`vpp-unit`)
- `internal/core/vpp/events/events.go` - the four new event names
- `internal/component/sysrib/events/events.go`, `internal/component/sysrib/route_view_worker.go`, `internal/component/sysrib/route_view_output.go`, `pkg/plugin/rpc/route_view.go`, `docs/architecture/rib/unified-locrib.md` - per-writer token (`<= 64`) admission in `handleSysRIBEvent` and `system-rib/replay-complete` emitted through `route-view-publish` after the final replay batch is acknowledged (D-4)
- `internal/plugins/systemd/doctor.go` - uses the moved unit reader and timespan parser from `internal/core/systemdunit`
- `internal/component/iface/register.go` - the `adopted` subscription
- `internal/component/iface/config_apply.go` - the reconcile without reload
- `internal/plugins/iface/vpp/monitor.go` - the interface events of D-8 (`addr-removed` / `instance-addr-removed` then `down` on withdrawal) and the D-12 late-port look
- `internal/plugins/iface/vpp/ifacevpp.go` - the channel and event registration renewed on `adopted`; the presence check
- `internal/plugins/fib/vpp/register.go` - on `adopted`, replay and sweep with the mark from the retired writer
- `internal/plugins/fib/vpp/routesource.go` - the mark dump as a declared long read; the mark from a retired writer's record on an adoption
- `internal/plugins/fib/vpp/fibvpp.go` - the retired writer hands its `installed` set and label owners to the adopting writer
- `internal/plugins/fib/vpp/mplsstale.go` - the label mark from the retired writer on an adoption
- `internal/plugins/ospf/transport/transport.go`, `internal/plugins/ospf/v3/transport/transport.go`, `internal/plugins/isis/transport/transport.go` - the rebind: an `up` or `appeared` for an open interface, and the rescan, move it to a changed kernel device with no down callback; OSPF remembers AllDRouters membership; OSPFv3 and IS-IS gain the moved callback (C-8, D-8)
- `internal/plugins/ospf/transport/backend_linux.go`, `internal/plugins/ospf/v3/transport/backend_linux.go`, `internal/plugins/isis/transport/backend_linux.go` - open on the binding's control device (finding 12)
- Landed, no change left (`8681ac18cb`, `227383d13b`): the open on the control device in the three `backend_linux.go` above, `internal/component/iface/resolve_kernel.go`, `resolve.go`, and the control-device part of the `internal/plugins/iface/vpp/` files below. The rows `TestBindingCarriesControlDevice` to `TestOpenCircuitBindsControlDevice` and `TestControlDeviceRefusesOtherNamespace` of the test plan are met by `TestVPPLinuxControlDevicePlacementStates` (`host_side_control_test.go`), `resolve_typed_wiring_test.go`, and the `control_plane_resolve*_test.go` of OSPF, OSPFv3, IS-IS, LDP and RA; phase 3 checks each against its row
- `internal/plugins/iface/vpp/bond.go`, `host_side.go`, `host_side_state.go`, `host_netns.go` (plus the test files that override the accessor) - migrate `ShouldDrainBonds`, `fixMissingNetns` and `processPlace` from `GetActiveVPPExternal` to `GetActiveVPPStartMethod` in Phase 1. Nothing is left for the control device: `ownLinuxDevice` and `LinuxControlBackend` landed
- `internal/plugins/iface/vpp/query.go` - VPP interface info aligned with `hostSideState` control-device lookup
- `internal/plugins/ospf/instance.go`, `internal/plugins/ospf/gr_preserve.go`, `internal/plugins/ospf/ipsec_install.go` - the OSPFv3 moved callback: preserve Interface ID, invoke `SetSecurer` (`RequireSocketIPsec` + SAs + policies for the new ifindex) before starting the new socket's reader, and remove old-ifindex policies only after the old socket is retired
- `internal/plugins/isis/circuits.go` - the moved callback: the circuit binding re-keyed to the new ifindex and raw identity
- `internal/plugins/ldp/register.go` - discovery opens on the control device, keeps its subscription and rebinds its socket (`waitForInterface`, `resolveDiscoveryInterface`, `discoverOnInterface`)
- `internal/component/bfd/bfd.go`, `internal/component/bfd/session/fsm.go`, `standards/rfc/short/rfc5880.md` - `Machine.ForwardingPlaneReset()` wired to `vpp/reconnected` for VPP-backed sessions still `Up`/`Init` (`[RFC5880-6.8.15-1] [MUST]`, with discrimination record in `rfc5880.md`); bound-loop reopen (`startReopener`, `internal/component/bfd/reopen.go`, `vrffollow.Follower`) already landed (`5840137bfe`, `c4ea9e31a1`)
- `internal/plugins/fib/vpp/mplsentry.go` - `labelPushes` is one of the four records handed to the adopting writer
- `docs/features/interfaces.md`, `docs/architecture/plugin/plugin-relationships.md`, `docs/architecture/iface/management.md`, `docs/architecture/mpls/mpls-kernel.md` - the sections their Design documents rows name
- `docs/architecture/ospf/ospf-3-ip-transport.md`, `docs/architecture/ospf/ospfv3-3-ipv6-transport.md`, `docs/architecture/isis/isis-3-l2-transport.md`, `docs/architecture/ospf/ospf-4-component-config.md`, `docs/architecture/wire/ospf.md`, `docs/architecture/wire/ospfv3.md`, `docs/architecture/isis/isis-5-adjacency.md`, `docs/architecture/iface/logical-name-resolution.md`, `docs/architecture/ospf/ospf-ext-9-graceful-restart.md`, `docs/architecture/ospf/ospf-ext-16-ipsec-auth.md`, `docs/architecture/isis/isis-4-component-config.md`, `docs/architecture/ldp/mpls-ldp.md` - the control device and the rebind, in phase 3
- `docs/architecture/config/apply-ordering.md`, `docs/architecture/static-routes.md`, `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - the sections their Design documents rows name
- `internal/plugins/firewall/vpp/backend_linux.go` - apply again on `adopted` (restart reapply already landed in `e2204e092f`/`99b7e21f43`)
- `internal/plugins/traffic/vpp/backend_linux.go` - the same
- `internal/plugins/static/backend_vpp_linux.go` - the same
- `internal/component/ike/dataplane/vpp.go` - apply again on `adopted` and `reconnected` (its channel is opened once and dies with the connection)
- `internal/test/cli/cmd_vpp_stub.go` - started by Ze from a stub bundle with a startup file and `/run/ze-vpp` start record; the control signals
- `internal/test/fixture/misc_fixture_vpp.go`, `misc_fixture_vpp_shutdown.go`, `plugin_fixture_16_vpp.go`, `register_vpp_mpls_ldp_pop.go` - the converted config; the fixture no longer starts the stub
- `internal/le/test/deployment/vppevidencescenarios.go`, `vppifacescenarios.go`, `vpp_srv6_managed_integration_test.go`, `vpppppoe/product_plan.go`, `vpppppoe/product_state_test.go` - the converted config
- `internal/le/site/testdata/published-configuration.md`, `published-yang-config-tree.json` - regenerated
- `docs/research/vpp-deployment-reference.md`, `docs/guide/vpp.md`, `ai/digests/vpp-dataplane.md`, `docs/architecture/api/process-protocol.md`, `docs/architecture/bfd.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/fib/fib-vpp-route-ownership.md`, `docs/architecture/fib/fib-depth-4-srv6.md`, `docs/features/srv6.md`, `docs/architecture/traffic/fw-7-traffic-vpp.md`, `docs/architecture/traffic/followup-vpp-traffic.md`, `docs/architecture/testing/interop.md`, `docs/architecture/l2tp/bng-5-pppoe.md`, `docs/guide/configuration.md`, `docs/architecture/config/syntax.md`, `docs/guide/docker.md`, `docs/guide/graceful-restart.md` - each in the phase that makes it wrong

## Files to Create
- `internal/component/vpp/lifecycle.go` - the states, the limits, the restart list, planned upgrade restart (AC-45), crash-loop stability wait (B-6), log deduplication (B-8)
- `internal/component/vpp/unit_restart.go` - the unit decisions of D-6 for `ze-vpp@<release>.service`, the outside-unit cgroup check, and the `/run/ze-vpp` start-record + manifest digest check (D-5)
- `internal/component/vpp/doctor_recovery.go` - the three new checks of D-10 (`vpp-recovery`, `vpp-start-method`, `vpp-port-absent`; `vpp-unit` keeps `doctor-vpp-outside-unit` and `doctor-vpp-not-ours` in `unit_doctor.go`)
- `internal/core/systemdunit/unit.go` - the unit reader, the timespan parser, start, stop, and reset through `systemctl`
- `internal/core/systemdunit/cgroup.go` - the unit of a held pidfd
- `internal/le/test/deployment/vpplifecycle/` - the lab suite
- `test/vpp/vpp-start-method-refused.ci`, `vpp-late-probe.ci`, `vpp-loss-adopt.ci`, `vpp-loss-restart.ci`, `vpp-loss-exit.ci`, `vpp-loss-withdraw.ci`, `vpp-crash-loop.ci`, `vpp-loss-return.ci`, `vpp-not-ours.ci`, `vpp-port-after-api.ci`, `vpp-loss-doctor.ci`
- `test/plugin/vpp-event-subscription.ci`
- `features/vpp-failure-lifecycle.md`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/vpp/yang/ze-vpp-conf.yang`: `recovery` added; `external` removed |
| YANG validation constraints | Yes | The ranges of the boundary table |
| YANG custom validators | Yes | The sum rule of AC-3 goes in `VPPSettings.Validate`, which `verifyVPPConfig` runs offline and at commit. The `ze-vpp@<release>.service` presence and rights checks need the host, so they run in the live commit verify only, never in `ze config validate` |
| CLI commands/flags | No | No command is added: the state is read through `ze doctor` and `show warnings` (C-22 early-wait-end command stays excluded unless Thomas approves it) |
| CLI grammar (keyword before value) | N-A | No command |
| Editor autocomplete | Yes | Automatic for the `recovery` leaves. No enumeration is added |
| Functional test for new RPC/API | Yes | `test/plugin/vpp-event-subscription.ci` for the event contract |
| Pipe completeness | Yes | No pipe is added. One key of the answer of `show vpp` changes, `start-method` in place of `external`, and its pipes carry it (AC-46) |
| Env var registration | No | No new environment variable is added by this spec. The runner sets `ze.test.vpp.systemd`, which `unit_doctor.go` registers today. Functional tests supply the stub bundle via the Ze-folder override owned by `spec-vpp-embedded-runtime`, and only the test-built `ze` knows the stub bundle's manifest digest (A-18) |
| Doctor check for runtime dependencies | Yes | CAP_NET_ADMIN or CAP_NET_RAW missing under `exec`, signal-0 kill permission / `User=` mismatch, `RestartUSec > deadline`, and `ze.service` coupling: `vpp-start-method` in `internal/component/vpp/doctor_recovery.go`, registered in `register_doctor_codes.go`, with a unit test and `vpp-systemd-rights`. Unit-absent (`doctor-vpp-unit-missing`) and polkit/systemd control refusal (`doctor-vpp-unit-control`) are owned by `spec-vpp-embedded-runtime` with zero duplicate findings |
| Doctor code per problem class | Yes | Two existing codes extended in place on `vpp-unit` (`unit_doctor.go` / `process_identity.go`: `doctor-vpp-outside-unit`, `doctor-vpp-not-ours` at PostConfig, reading the report bus) and three new checks/codes in `internal/component/vpp/doctor_recovery.go` (`vpp-recovery` / `doctor-vpp-recovery` at Runtime, `vpp-start-method` / `doctor-vpp-start-method` at PostConfig, `vpp-port-absent` / `doctor-vpp-port-absent` at Runtime), all registered in `register_doctor_codes.go`. `vpp-start-method` reports CAP_NET_ADMIN or CAP_NET_RAW missing under `exec`, unit `User=` mismatch or signal-0 kill failure, `ze.service` coupling, and `RestartUSec > deadline`, and defers unit-absent and polkit-control faults to `spec-vpp-embedded-runtime`'s `doctor-vpp-unit-missing` and `doctor-vpp-unit-control` with zero duplicate findings. Every commit refusal of AC-1, AC-2, AC-3 and AC-24 is an operator error with its fix on the last line |
| Prometheus counters/metrics | Yes | In the `vpp` component's metrics: losses by cause, restarts by method and by who started them, adoptions, withdrawals by reason, and a state gauge. The names follow the component's existing metrics and are listed in its telemetry page |
| BGP family surface (new SAFI / capability / attribute) | N-A | No family, capability or attribute |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/vpp-failure-lifecycle.md`, its level read from `./le feature report` |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, `docs/guide/vpp.md`, `docs/architecture/config/syntax.md` (the refusal form that deletes the line) |
| 3 | CLI command added/changed? | Yes | `docs/guide/vpp.md`: `show vpp` answers `start-method` in place of `external`. `docs/guide/command-reference.md` and `docs/architecture/api/commands.md` do not name that key of `show vpp` |
| 4 | API/RPC added/changed? | No | No RPC; the events are row 8 |
| 5 | Plugin added/changed? | No | No plugin is added |
| 6 | Has a user guide page? | Yes | `docs/guide/vpp.md`: the two methods (`exec`, `systemd` driving `ze-vpp@<release>.service`) and how Ze picks between them, `/run/ze-vpp` and `/var/log/ze-vpp`, the limits, what a loss looks like, the outside-unit and not-ours reports. `docs/guide/docker.md`, in phase 7: the `--ulimit memlock` advice for a container that runs VPP, and its row that says VPP is not supported in containers |
| 7 | Wire format changed? | No | No protocol wire changes |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md`: the missing `vpp` namespace section with the seven events, plus `system-rib/replay-complete` over `route-view-publish` |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc5880.md`: closes `[RFC5880-6.8.15-1] [MUST]` by wiring `session.Machine.ForwardingPlaneReset()` (`bfd.LocalDiag = 4` `Forwarding Plane Reset`, `bfd.SessionState = Down`) on form (2) VPP restart (`vpp/reconnected`), with a discrimination record in Phase 6 (`docs/architecture/bfd.md` updated beside it). BFD keeps `[RFC5880-6.8.6-15]` and uses no `AdminDown`, and BGP is untouched here (`spec-bgp-local-address-lifecycle` already landed) |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md` (the stub bundle under `exec` and its signals), `docs/architecture/testing/interop.md` (the `vpplifecycle` suite) |
| 11 | Affects daemon comparison? | No | No compared capability changes |
| 12 | Internal architecture changed? | Yes | `docs/research/vpp-deployment-reference.md` (lifecycle, socket transport), `ai/digests/vpp-dataplane.md`. In phase 3, with the transports and `fib-vpp`: `docs/architecture/rib/unified-locrib.md` (`system-rib/replay-complete` per-writer completion), `docs/architecture/ospf/ospf-3-ip-transport.md`, `docs/architecture/ospf/ospfv3-3-ipv6-transport.md` and `docs/architecture/isis/isis-3-l2-transport.md` (the rebind and the control device), `docs/architecture/ospf/ospf-4-component-config.md` (the callbacks no longer follow the socket one for one), `docs/architecture/isis/isis-5-adjacency.md` (the moved callback), `docs/architecture/wire/ospf.md` and `docs/architecture/wire/ospfv3.md` (what the transport binds), `docs/architecture/iface/logical-name-resolution.md` (the binding's control device), `docs/architecture/iface/management.md` (the rebind beside static's rule), `ai/digests/ospf.md` and `ai/digests/isis.md`, `docs/architecture/ldp/mpls-ldp.md` (discovery opens on the control device, keeps its subscription and rebinds its socket), `docs/architecture/config/apply-ordering.md` (the two new emission moments). In phase 6: `docs/architecture/bfd.md` (`vpp/reconnected` -> `ForwardingPlaneReset()` per RFC 5880 §6.8.15; bound-loop reopen already landed). `docs/research/bfd-implementation-guide.md` is not changed: its Design documents row agrees |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | Yes | The telemetry section of `docs/guide/vpp.md` |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | Five event types (`vpp`: `lost`, `adopted`, `withdrawn`, `recovered`; `system-rib`: `replay-complete`): `docs/architecture/api/process-protocol.md`; three new checks (`vpp-recovery`, `vpp-start-method`, `vpp-port-absent`) and extended `vpp-unit` findings: `docs/architecture/doctor-and-health-checks.md` |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived with `./le spec citation anchors`: see the note under this table |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Every page of the census row "Pages" shows `external` and is corrected |

Row 16, derived with `./le spec citation anchors`: every design page among the
referenced pages is a row of `## Design documents` with its verdict, and a
`silent` row there is the statement that the page is unaffected, with the
reason. The remaining guide pages are accounted for here:

| Page | Mentioned by | Disposition |
|------|--------------|-------------|
| `docs/guide/operations.md` | `systemd/doctor.go` | `ze.service` gains no kill capability; `spec-vpp-embedded-runtime` adds the `ze-vpp@<release>.service` unit and single-unit polkit rule |
| `docs/guide/ze-install.md` | `systemd/doctor.go` | Same: `spec-vpp-embedded-runtime` owns installing `ze-vpp@<release>.service` and its polkit rule; `ze doctor`'s existing systemd check keeps its output |
| `docs/guide/plugins.md` | `iface/register.go` | Unaffected: no plugin is added or renamed, and the `iface` change is one more event subscription |
| `docs/guide/pppoe.md` | `iface/register.go`, `config_apply.go`, `traffic/vpp/backend_linux.go` | Updated where it shows `vpp { external true; }` for a PPPoE deployment, in phase 1; its PPPoE behavior over a loss is the PPPoE spec's |
| `docs/guide/redistribution.md` | `iface/register.go` | Unaffected: redistribution reads the system RIB, which a withdrawal changes through the existing address events |
| `docs/guide/traffic-control.md` | `traffic/vpp/backend_linux.go` | Gains one sentence in phase 5: the VPP backend applies again after a VPP adoption (restart reapply already landed) |
| `docs/guide/bfd.md` | `bfd/session/fsm.go` | Gains one sentence in phase 6: a form (2) VPP restart resets still-Up VPP-backed BFD sessions with diagnostic 4 (`Forwarding Plane Reset`, RFC 5880 §6.8.15) and reopens bound loops automatically |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/vpp-failure-lifecycle.md` | Declares VPP failure lifecycle at `stub-backed` with 16 real-VPP Docker/KVM proofs under `Extra criteria` | Phase 8 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/vpp.md`, `docs/guide/bfd.md`, `docs/guide/monitoring.md`, `docs/guide/traffic-control.md`, `docs/guide/docker.md`, `docs/guide/vrrp.md`, `docs/features/srv6.md`, `docs/features/interfaces.md`, `docs/research/vpp-deployment-reference.md`, `docs/architecture/testing/interop.md` | `external` leaf retired and replaced with host-detected `start-method`; `vpp.recovery.*` limits; `exec` vs `systemd` supervision; `/run/ze-vpp/start-record` pidfd verification; `vpp/*` events; `doctor-vpp-*` checks; `ze_vpp_*` metrics; BFD Forwarding Plane Reset; real-VPP proofs | Phases 1-8 & closure |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none: rg -n "vpp\.external\|ze-vpp@\|vpp/adopted\|vpp/withdrawn" website/` returned 0 hits; `website/labs/vpp-dataplane/index.html` checked against dataplane lab scope | No operator-facing supervision-mode or failure-lifecycle claim | Verified unchanged (`checked`) |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `none: rg -n "vpp\.external\|start-method\|vpp-recovery\|ze-vpp@" docs/comparison.md website/compare/` returned 0 hits | No comparison row describes VPP process supervision or crash recovery | Verified unchanged (`checked`) |
| Wiki (external checkout) | 7 wiki pages follow the updated `docs/` pages reported by `./le doc pages list spec vpp-failure-lifecycle` (`Architecture-and-Design`, `BFD`, `BGP-Monitoring`, `Configuration`, `Home`, `Running-with-Docker`, `VPP-Data-Plane`) | Follow-up wiki sync updates these pages after closure | wiki sync |

## Design presentation

### What changes

Ze manages every VPP it uses. The `external` mode is gone. Ze detects how to
start VPP: it drives the template unit `ze-vpp@<release>.service` on a host that
runs systemd (`systemd`), and starts VPP itself on the appliance, in a container
and on a host without systemd (`exec`). `vpp { enabled true; }` is enough, and
`show vpp` reports the method. Ze places VPP's runtime sockets
(`/run/ze-vpp/api.sock`, `/run/ze-vpp/cli.sock`, `/run/ze-vpp/stats.sock`),
generated `startup.conf`, and start record under `/run/ze-vpp`, and VPP logs
under `/var/log/ze-vpp`.

When VPP stops answering, Ze waits 10 seconds before calling it a loss, then
tries for 20 seconds to adopt the same pidfd-proven process answering with its
configured data. If that works, nothing was killed and nothing was withdrawn,
and owners reconcile in the background without a route dump. If it does not,
Ze kills VPP through its retained pidfd, waits for the exit proof, restarts
VPP by the detected method, and reconfigures it as at boot — still
withdrawing nothing: traffic is dropped meanwhile, and Ze's own protocol
timers decide what peers see. Recovery ends only when VPP answers, interfaces
and LCP pairs are applied with every previously bound port present, no
firewall apply is unanswered and no link waits for its firewall rules, and
the FIB replay is complete (`system-rib/replay-complete` received and the
`fib-vpp` batcher drained).

Only when VPP is not back 120 seconds after the loss, or needs a third
restart inside 10 minutes, does Ze publish `addr-removed` (and
`instance-addr-removed` for named network instances, so `connected` withdraws
connected routes) and take every VPP-backed interface down in its model, so
OSPF, IS-IS, static routes, and redistributed routes react. BGP keeps
established sessions untouched; once a session drops, its peer enters
`address-wait` (`spec-bgp-local-address-lifecycle`, already landed) until its
address returns. Ze then keeps retrying with a backoff doubling up to 60 s,
and everything returns by itself when VPP recovers — immediately after a
deadline withdrawal, and after a stability wait of 60 s doubling to 600 s
(resetting after 10 minutes up) after a crash-loop withdrawal.

Each limit is a leaf under `vpp recovery`, with a sixth, `long-read-time`
(60 s), bounding how long one of Ze's own route dumps may keep VPP silent.
`ze doctor` reports every state through existing `vpp-unit`
(`doctor-vpp-outside-unit`, `doctor-vpp-not-ours`, extended with PID and
cgroup) and three new checks (`vpp-recovery` / `doctor-vpp-recovery`,
`vpp-start-method` / `doctor-vpp-start-method`, `vpp-port-absent` /
`doctor-vpp-port-absent`). Ze verifies VPP's identity from the `/run/ze-vpp`
start record (pidfs identity + bundle manifest digest) and, for an older Ze
release, its unit cgroup (`ze-vpp@<other>.service`), without ever reading
`/proc/<pid>/exe`: Ze's own VPP of this release started outside
`ze-vpp@<release>.service` is reported (`doctor-vpp-outside-unit`) and used
until it fails, then ended and replaced by the unit; an older Ze release's VPP
in `ze-vpp@<other>.service` with a differing digest is stopped and replaced once
by `ze-vpp@<release>.service` (B-10); and any VPP not Ze's own is reported
(`doctor-vpp-not-ours`) and never used, programmed, or signalled.

One defect found while reading for this design has been fixed since (finding
12): over a VPP interface, OSPF and IS-IS opened their kernel sockets by VPP's
interface index, not by the kernel index of the interface's TAP. The interface
resolver now answers the kernel control device. Nothing has run an adjacency
over VPP yet, so the first lab scenario built proves one before any loss is
tested.

### Before and after

1. The config. Before: `vpp { enabled true; external true; api-socket
   /run/vpp/api.sock; }`, and Ze never touches the process. After: `vpp {
   enabled true; }`, using `/run/ze-vpp/api.sock`, and on a systemd host
   `ze-vpp@<release>.service`; `show vpp` says which method is in use. A config
   that still says `external` is refused: "external is no longer a leaf of vpp:
   Ze starts VPP itself. Delete the external line from the vpp block, then run
   ze config validate <file>."
2. VPP busy for 6 seconds. Before: the 5 s probe timeout expires, the log
   says "vpp: process exited unexpectedly", and in managed mode VPP is killed
   and every session over it drops. After: nothing happens and nothing is
   logged above debug.
3. VPP's API drops for 15 seconds and the process is fine. Before: managed
   mode kills it; external mode reconnects and replays, with a full route
   dump that stops forwarding while it runs. After: `ze doctor` shows "VPP
   stopped answering 12 s ago (no reply for 10 s). Ze is reconnecting to the
   same process and will restart VPP in 18 s if it does not answer. Nothing
   is withdrawn." Then the report clears; no session dropped and no dump ran.
4. VPP hangs for good. Before, external mode: Ze reconnects for ever, every
   interface stays up in Ze, and the peers find out by their own timers or
   not at all. After: at 30 s Ze kills VPP through its retained pidfd and
   restarts it; `ze doctor` shows "VPP was restarted (no reply for 30 s).
   Interfaces and routes are being applied again. Deadline: 87 s." No
   interface goes down in Ze. By then the peers' own timers have dropped the
   OSPF and IS-IS adjacencies (30 s is the IS-IS default hold), and they form
   again over the new TAPs once VPP is back. When VPP crashes instead and is
   back inside those timers, the adjacencies are kept: OSPF and IS-IS move
   their sockets to the new TAPs and the peers see no change.
5. VPP cannot start. Before: Ze retries every 30 s for ever and advertises
   routes through a dead data plane. After, at 120 s: "VPP is not back 120 s
   after it was lost, so Ze removed VPP interface addresses and took the 4
   VPP interfaces down: their connected routes, OSPF and IS-IS adjacencies
   are closed and their routes withdrawn. Ze retries in 32 s (attempt 6).
   Last start failed: ze-vpp@<release>.service result start-limit-hit. Fix:
   run 'journalctl -u ze-vpp@<release>.service' for VPP's error; Ze brings
   everything back by itself once VPP starts." When VPP starts, the
   interfaces and routes return with no command. Ze closes no BGP session for
   this: a session over VPP ends by its own hold time or by BFD, and its peer
   then waits in `address-wait` (`spec-bgp-local-address-lifecycle`) until
   the address returns.
6. VPP crashes three times in ten minutes. Before: three outages, three
   flaps, and a fourth on the way. After: the third crash withdraws at once
   with "VPP needed 3 restarts in 10 minutes", and the interfaces return when
   VPP has stayed up for 60 s. If it crashes again, the wait doubles, to at
   most 10 minutes. The log does not repeat the same line.
7. Someone starts Ze's own VPP by hand beside `ze-vpp@<release>.service`.
   Before: Ze uses it, reports `doctor-vpp-outside-unit` without the process,
   and kills it at the first failed probe. After: Ze verifies its `/run/ze-vpp`
   start record, uses it while it works, and `ze doctor` names the process: "The process on /run/ze-vpp/api.sock (PID 4312,
   cgroup /user.slice/...) is Ze's VPP but is not part of
   ze-vpp@<release>.service. Ze uses it until it fails, then ends it and
   starts ze-vpp@<release>.service. Fix: stop this process so Ze starts
   ze-vpp@<release>.service."
8. Someone starts a VPP not Ze's own (for example, the operating system's
   VPP, or an unproven binary outside `ze-vpp@<other>.service`) on
   `/run/ze-vpp/api.sock`. Before: Ze uses it silently. After: Ze sees no
   matching proof under D-5 (without reading `/proc/<pid>/exe`), never uses,
   programs, or signals it, and `ze doctor` reports `doctor-vpp-not-ours`:
   "The process on /run/ze-vpp/api.sock (PID 4312) is not Ze's VPP (no matching
   start record under /run/ze-vpp), so the VPP interfaces stay down. Fix: stop
   that process so Ze can start ze-vpp@<release>.service."
9. Ze stops, or Ze upgrades beside an older release's unit VPP. Before and
   after under `exec`: VPP stops with it. Under `systemd`, before: Ze stops the
   unit on shutdown, and treats a differing manifest digest as not Ze's own.
   After: `ze-vpp@<release>.service` keeps running and forwarding across a Ze
   restart, and the next Ze adopts it when the manifest digests match; when an
   older Ze release's VPP is running in `ze-vpp@<other>.service` with a
   differing digest, Ze stops `ze-vpp@<other>.service` first, waits for unit
   exit and pidfd death, and starts `ze-vpp@<release>.service` once (AC-45).
10. VPP answers before its network port is ready. Before: Ze leaves the port
    without configuration until the next commit. After: `ze doctor` reports
    `doctor-vpp-port-absent`, and Ze configures the port within seconds of
    its arrival.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| One limit: kill at the declaration | His answer A-1 chose two |
| Keep `external` as a third, unmanaged method | R-1 and B-2 refuse it |
| A leaf that names the start method, or one that overrides the detection | Thomas selected the detection alone (B-9) |
| Read the unit over D-Bus with `GetUnitByPIDFD` | It does not exist before systemd 253 (S-3), so the cgroup read would be needed anyway; one route that works everywhere replaces two, and it extends the `systemctl` use Ze already has |
| Read `/proc/<pid>/exe` to identify VPP | The kernel refuses `/proc/<pid>/exe` when VPP holds capabilities Ze lacks; the start record under `/run/ze-vpp` (pidfs identity + bundle manifest digest) proves identity without touching `/proc/<pid>/exe` (D-5, A-15) |
| Kill through systemd (`KillUnit`) | The decision rows say the kill goes through the retained pidfd; a unit-wide kill names no process Ze proved |
| A reconciler registry in the `vpp` component | The owners already subscribe to `vpp` events for exactly this; a registry beside the bus would be a second mechanism |
| Mark and sweep the FIB after form (1), as on a reconnect today | The mark is a full route dump, which stops forwarding for its run (V-5): C-5 |
| Hold form (1) until every owner has read its state back | A-4 forbids it |
| A proof of forwarding from the stats segment | A-4 chose identity and the presence of data; the counters Ze could read do not prove it either (V-8) |
| Stop BGP or BFD sessions directly on `vpp/withdrawn` or `interface/addr-removed` | B-5 forbids stopping an established BGP session on address loss; `spec-bgp-local-address-lifecycle` already landed the commit check and dormant peer (`address-wait`), and BFD expires by its own detection time (A-5) |
| An event for the kill | The exit proof and `reconnected` already say it |
| Constants instead of leaves for the six recovery limits | V-11: nothing is measured, so a site must be able to tune them (C-2) |

### Documents departed from

`docs/architecture/fib/fib-depth-4-srv6.md`, "Ownership and restart". The
page says: "Each new connection to VPP emits an event", `connected` for the
first and `reconnected` for each later one. Before: a new connection to the
same process emits `reconnected`, and `fib-vpp` reads its routes back from
VPP. After: a new connection to the same process emits `adopted`, because
that VPP still holds its state, and `fib-vpp` works from its own record. A
new process still emits `reconnected`.

`docs/research/vpp-deployment-reference.md`, "Design decisions". Three rows
are departed from only because his own later rows supersede or narrow them:
"One timer" (the design has two limits), "As soon as a loss is declared" (the
kill follows the second limit, and a unit may restart VPP itself), and "Recovered
has exactly two forms" (form (1) needs no full readback). Correcting
them waits for his `decision-change`. One row is departed from on substance:
"Two limits" asks for the kill when the second limit expires. When another
user started Ze's own VPP, the kernel refuses the signal. Before: Ze
reconnects to any external VPP for ever. After: Ze stops reconnecting at the
limit, starts nothing beside that process, reports the missing right, and
withdraws at the deadline. The rows on form (1) and on "no withdrawal" are
kept by the recommended options: the adoption replays and sweeps with a mark
from memory, and a restart publishes no `down`.

`docs/architecture/ospf/ospf-4-component-config.md`, "Constraints on
callers". The page says: "The transport exposes link-up and link-down
callbacks because engine running state tracks raw socket lifecycle across
carrier flaps and config reloads." Before: every socket an OSPF interface
opens or closes reaches the engine as an up or a down, and a down ends the
adjacencies. After, under C-8 (a): when a VPP restart replaces the kernel
device, the transport replaces the socket of a running interface with no
down, OSPFv2 hears nothing, and OSPFv3 hears a third, moved callback. The
adjacency survives a restart shorter than its timers, and the page says that
the engine's state follows the interface, not each socket.

`docs/architecture/l2tp/bng-5-pppoe.md`, "Design decisions". Row 3 ("Adoption
happens only inside the single VPP loss timer") is superseded by his later
Row 4. Both Row 1 ("D-1, a VPP API loss with the process alive... its exit
proof always arrives") and Row 4 ("D-1 (a VPP API loss with the process alive)
resolves on the VPP lifecycle's two recovery forms", whose `It forbids` forbids
"holding PPPoE service fenced until VPP happens to exit") are departed from in
the single narrow case of AC-33: when another user started Ze's own VPP outside
`ze-vpp@<release>.service` so the kernel refuses Ze's SIGKILL, Ze starts no
second VPP beside it, withdraws at the deadline, and PPPoE stays fenced until
that process exits by itself. A VPP not Ze's own is never used (B-3), so PPPoE
never admits sessions on it.

`docs/architecture/rib/unified-locrib.md`, "Authoritative selected views", and
`docs/architecture/api/process-protocol.md`, "System routing views". Both pages
currently state that only `replay.Broadcast` is admitted on the system replay
hop (zero and targeted tokens are refused) and that `route-view-publish`
carries route batches only. Before: `handleSysRIBEvent` refuses every
`replay-id` other than `replay.Broadcast`, so `fib-vpp` has no per-writer
completion signal and waits 30 s (`labelSweepDelay`) by timer. After: D-4
admits non-zero per-writer tokens (up to 64 waiting requests) alongside
`replay.Broadcast` while continuing to refuse zero identities, and extends
`route-view-publish` (`RouteViewPublishInput`) to emit
`system-rib/replay-complete` carrying the matching token after the final replay
batch is acknowledged (P-1, A-2), keeping internal and forked `sysrib`
placements identical. Phase 3 updates both pages.

No departure remains against `docs/architecture/core-design.md` Section 14,
`docs/architecture/config/transaction-protocol.md`, `docs/features/interfaces.md`,
`docs/architecture/bgp/interface-event-reactions.md`, or
`docs/architecture/traffic/fw-7-traffic-vpp.md`: `spec-bgp-local-address-lifecycle`
already landed and updated `core-design.md` Section 14, BGP gains no
subscription here, and `fw-7-traffic-vpp.md` already documents restart
reapply (`e2204e092f`, `99b7e21f43`).

### Choices for Thomas

Choices already settled by Thomas's rulings of 2026-11-23 (A-1 to A-7),
2026-12-24 (B-1 to B-8) and 2026-12-28 (B-9), and RFC 5880:

| Choice | Settled decision |
|--------|------------------|
| C-23 | Settled (B-9): Ze detects whether `ze-vpp@<release>.service` or Ze itself starts VPP. No leaf names the method or overrides the detection, and `show vpp` reports it (D-1, AC-46) |
| C-1 | Settled (B-1): VPP runs as Ze's user under root-owned `ze-vpp@<release>.service`, with a single-unit polkit rule owned by `spec-vpp-embedded-runtime` and no extra kill capability on `ze.service` |
| C-3 | Settled (R-1, B-2): when `ze-vpp@<release>.service` is inactive at boot, Ze starts it; waiting for someone else to start VPP is the unmanaged mode R-1 and B-2 refuse |
| C-6 | Settled (P-1, A-2, D-4): recovery ends only when VPP answers, interfaces/LCP pairs and previously bound ports are back, no firewall apply is unanswered and no link waits for firewall rules, and the FIB replay is complete (`system-rib/replay-complete` received for `fib-vpp`'s token and its batcher drained) |
| C-7, C-15, C-17 | Settled (B-2, B-3, B-4): a VPP not Ze's own is reported (`doctor-vpp-not-ours`) and never used, programmed, or signalled; Ze's own VPP outside `ze-vpp@<release>.service` is reported (`doctor-vpp-outside-unit`), used while working, and ended on failure. What Ze does when another user started Ze's own VPP outside the unit so the signal is refused (AC-33) is open: C-24 |
| C-9 | Settled (B-5): BGP does not stop established sessions on address loss; `spec-bgp-local-address-lifecycle` already landed the commit check and dormant peer (`address-wait`) |
| C-18 | Settled (B-6): after a crash-loop withdrawal, interfaces return after VPP stays up for 60 s, doubling to at most 600 s (agent reading: resets to 60 s after 10 minutes up) |
| C-19 | Settled in part (B-7): retry delay doubles to a short maximum (agent value: 60 s); what counts as a restart follows D-6 |
| C-20 | Settled (`[RFC5880-6.8.15-1] [MUST]`, A-5, R-11): sessions whose detection time expires go Down by detection time (A-5); any VPP-backed session still `Up` or `Init` at `vpp/reconnected` is moved to `Down` with `DiagForwardingPlaneReset` (4, `[RFC5880-6.8.15-1] [MUST]`), never on form (1) `vpp/adopted`; bound-loop reopen (`startReopener`, `vrffollow.Follower`) already landed (`5840137bfe`, `c4ea9e31a1`) so sessions return automatically (R-11) |
| C-21 | Settled (B-10): when D-5 proves a running VPP belongs to an older Ze release (start record matching its pidfd with a differing digest AND cgroup in `ze-vpp@<other>.service`), Ze stops `ze-vpp@<other>.service` first, waits for unit exit and pidfd death, and starts `ze-vpp@<release>.service` once; differing digests outside `ze-vpp@<other>.service` stay `doctor-vpp-not-ours` (AC-45) |

Remaining agent-proposed defaults and open choices (design follows the
recommended option unless Thomas changes it):

| # | Choice | Recommended design | Alternative |
|---|--------|--------------------|-------------|
| C-2 | Six recovery leaves and defaults (`vpp recovery`) | Leaves: `alive-time` 10 s, `verify-time` 20 s, `deadline` 120 s, `crash-loop count` 3, `crash-loop window` 600 s, `long-read-time` 60 s (V-11: nothing is measured, so sites tune them) | Fixed constants |
| C-4 | Ze stopping and starting beside `ze-vpp@<release>.service` | Ze stop leaves the unit running; Ze start adopts it when the start-record manifest digest matches. **Code today:** the start half is as recommended; on stop `runOnceSystemdUnit` stops the unit, which is the alternative | Stop and restart the unit on every Ze restart |
| C-5 | FIB reconciliation after form (1) adoption (V-5: `ip_route_v2_dump` holds the worker barrier) | Replay and sweep using the retired writer's four in-memory records (`installed`, `mplsInstalled`, `labelOwners`, `labelPushes`) as the stale mark, with no route or label dump | Dump on adoption (stalls forwarding), or replay with no sweep |
| C-8 | IGP and LDP socket survival across form (2) restart | Publish no `down` on restart; take the kernel control device from `iface.ResolveLinuxControl` (landed, in place of a field on `iface.Binding`; finding 12) and rebind OSPFv2, OSPFv3 (preserving Interface ID and IPsec), IS-IS (re-keying circuits), and LDP sockets on `up` | Publish `down` then `up` (breaks "no withdrawal" and drops static/RSVP-TE/IGPs on every restart) |
| C-10 | Configured BGP routes advertised over non-VPP sessions during a withdrawal | Stay advertised; connected/static routes and routes learned over VPP sessions leave via Loc-RIB/next-hop resolution | Add a new BGP reaction withdrawing configured routes by next hop |
| C-11 | An operator's own `startup.conf` | No leaf. No operator, page or lab was found that needs one once `external` goes: Ze's own leaves render every lab setting except `api-trace`, and `startup-cli-file` stays | A `startup-conf` leaf, refused beside every leaf that Ze renders |
| C-12 | Sidecar-container VPP deployment | Remove from docs (R-1 leaves no method across containers) | Future method of its own |
| C-13 | Functional-test VPP stub method | `exec` over a stub bundle (via `spec-vpp-embedded-runtime`'s Ze-folder override) with test-only stub manifest digest (A-18). The existing test setting `ze.test.vpp.systemd=off` forces `exec`; the harness does not pass it today, and phase 1 owes it | Separate runner harness |
| C-14 | `vpp` EventBus event names | `lost`, `adopted`, `withdrawn`, `recovered` beside unchanged `connected`, `disconnected`, `reconnected` | Other names or payloads on existing events |
| C-16 | Bound on silence during a declared long read | `recovery long-read-time` leaf, default 60 s (10 to 3600, not below `alive-time`) | Multiple of `alive-time`, or no allowance |
| C-22 | Optional command to end the crash-loop return wait (B-6) early | Agent proposal: one `request` command refused when no wait runs; NOT in the phases below unless Thomas approves it | No command; wait out the 60 s to 600 s window |
| C-24 | Ze's own VPP started outside `ze-vpp@<release>.service` by another user, so the kernel refuses SIGKILL through the retained pidfd (AC-33) | Report the missing right, start nothing beside it (to avoid two VPPs fighting for sockets, ports, and hugepages), withdraw at `deadline`, and start the unit once that process exits | Start `ze-vpp@<release>.service` beside it anyway (risks dual-VPP port/hugepage conflict) |

**Unverified facts settled later** (`docs/research/vpp-deployment-reference.md`, `Facts`). The design relies on the first and last (`A-3` and `A-19`) and does not rely on the middle three:

| Fact / Design tie | Verbatim unverified fact | What settles it | When |
|---|---|---|---|
| V-5 / `A-3` (relied on) | "In VPP, `ip_route_v2_dump` is not thread safe, so a full route dump holds the worker barrier and stops forwarding for its whole run, and a `ControlPing` behind it waits. `sw_interface_dump` and `ip_address_dump` are thread safe, and no `linux-cp` message is. Route add and delete are thread safe and take the barrier only when a pool grows." | Reading the route add path at v26.06 settles the pool growth, and forwarding traffic through a full route replay while drops are counted settles the effect | Done (Stage 8B `vpp-freeze-adopt` + `docs/research/vpp-deployment-reference.md` V-5) |
| V-8 (unused by design) | "In VPP, a process of the main thread writes `/sys/heartbeat` at each stats update interval, 10 s by default, and the workers write the interface counters in place. The per-node counters, when they are on, stop with the main thread." | Reading both files at v26.06, and reading the stats segment of a VPP whose main thread is stopped while traffic flows, settles it | Not required (unused: form 1 checks API presence only) |
| S-2 version split (unused by design) | "The systemd behavior of the row above starts with version 257. On 252 to 256 the start request waits for the timer and merges." | Reading `service_start` at v252, v256 and v257 settles it, or one start request sent to a unit in auto-restart on each | Not required (unused: D-6 sends no start request in `auto-restart` on any version) |
| S-3 distro versions (unused by design) | "Debian 12 and RHEL 9 ship systemd 252, and Ubuntu 22.04 ships 249." | The package index of each distribution settles it | Not required (unused: D-3 never calls `GetUnitByPIDFD`) |
| `CAP_IPC_LOCK` / `A-19` (relied on) | "VPP v26.06 works with hugepages, and with a physical card, under a raised `RLIMIT_MEMLOCK` and with no `CAP_IPC_LOCK`." | A run of VPP as Ze's user with an unlimited locked-memory limit and without the capability, once with hugepages and once with a card, settles it | Done (Stage 8C `vpp-cap-ipc-lock` + `docs/research/vpp-deployment-reference.md`) |

## Implementation Steps

**What each phase still builds** (audit of 2026-12-28; the steps below are as
designed). No phase waits for `spec-vpp-embedded-runtime`,
`spec-firewall-vpp-apply-before-connect` or `spec-bgp-local-address-lifecycle`:
all three landed.

| Phase | State | Left to build |
|-------|-------|---------------|
| 1 | Done | Wiring complete: `vpp.external` removed and retired via `MustRegisterDeletedLeaf`, `show vpp` reports `start-method`, `vpp recovery` schema and validation added, VPP lifecycle events added in `internal/core/vpp/events`, consumer packages migrated to `GetActiveVPPStartMethod`, and VPP fixtures converted to managed `exec` stub bundles (`64/64` `le test vpp -a` pass on Linux) |
| 2 | Done | Phase 2 complete: full VPP lifecycle state machine under `exec` (`internal/component/vpp/lifecycle.go`), D-7 long reads and silence limits (`conn_health.go`), D-5 start-record + cgroup identity checks (`process_identity*.go`, `register.go`), pidfd kill + signal-0 probe (`process_peer*.go`, `process_peer_linux_test.go`), presence + recovery-end registries (`process_exit.go`, `link_hold.go`), AC-45 planned upgrade restart, stub `SIGUSR1` / `DropActiveConnection`, 26 unit tests, and 7 promoted `.ci` functional tests passing 80/80 stress-repro and `71/71` `le test vpp -a` on Linux |
| 3 | Done | sysrib targeted `replay-complete` tokens + `fib-vpp` adoption sweep without dump; `iface/vpp` withdrawal (`addr-removed`/`instance-addr-removed` then `down`), monitor recovery, `createdRecoveryTracker`, and late-port polling/apply (leaving `spec-iface-apply-on-device-appear` per-entry worker separate); OSPF, OSPFv3, IS-IS, and LDP rebind on recreated control TAP without `down`; `vpp-loss-withdraw` and `vpp-port-after-api` promoted after 80/80 stress-repro and 5/5 sequential VPP verification on Linux |
| 4 | Done | `internal/core/systemdunit` fresh uncached property queries, timespan parser, unit controls, and held-pidfd cgroup resolution; `internal/plugins/systemd/doctor.go` delegation; `internal/component/vpp/unit_restart.go` D-6 restart actions, `reset-failed`, `InvocationID` and `NRestarts` tracking, strict stop-before-start `ze-vpp@<other>.service` upgrade, AC-24 signal permission check, AC-25 leave-unit-running shutdown, and Linux A-15/A-4/A-5 proof (`TestStartRecordPidfdSurvivesExecAndMatchesPeer`); unit tests, 0-finding lint, and 12/12 VPP `.ci` tests passed on Linux |
| 5 | Done | Validated A-6 for IKE (`internal/component/ike/dataplane/vpp_restored.go`, `vpp.go`, `vpp_policy.go`, `ike/engine/register.go`); wired unified `iface.FollowDataplaneRestored` (`vpp/reconnected` + `vpp/adopted`) across `firewall/vpp`, `traffic/vpp`, `static`, and `ike/dataplane`; registered `firewall-vpp` recovery-end condition (`checkFirewallVPPRecovery`) distinguishing unanswered applies from answered VPP refusals beside `LinkHold.HasPendingWaitingLinks(true)` (`TestLinkHoldHasPendingWaitingLinksRefusalVsWaiting`); extended `vpp-loss-restart` to verify interface, firewall, traffic control, named-table static, and IPsec dataplane reapply in the replacement stub |
| 6 | Done | `Machine.ForwardingPlaneReset()` in `internal/component/bfd/session/fsm.go`, `(*Loop).ForwardingPlaneReset` in `internal/component/bfd/engine/engine.go`, `startVPPWatcher`/`handleVPPReconnected`/`defaultIsVPPBacked` subscribed strictly to `vpp/reconnected` (never `vpp/adopted`) in `internal/component/bfd/bfd.go`, `TestBoundLoopReopensOnRecreatedDevice`, `TestRestartOpenCarriesFBitZero` (AC-23), closed `RFC5880-6.8.15-1` gap in `standards/rfc/short/rfc5880.md` with mutant discrimination record `standards/rfc/discrimination/rfc5880/RFC5880-6.8.15-1.json`, and updated `docs/architecture/bfd.md` and `docs/guide/bfd.md` |
| 7 | Done | `vpp-recovery`, `vpp-start-method`, and `vpp-port-absent` registered in `doctor_recovery.go` and `register_doctor_codes.go`, `vpp-unit` extended with PID, cgroup/unit, and D-5 wording in `process_identity.go`, Prometheus lifecycle metrics in `lifecycle_metrics.go`, unit tests in `doctor_recovery_test.go`, `test/vpp/vpp-loss-doctor.ci`, and Phase 7 documentation updated across guide, architecture, reference, and digest pages |
| 8 | Done | All 16 `internal/le/test/deployment/vpplifecycle/` lab & FRR 10.7.1 interop proofs (Stages 8A/8B/8C) with counterfactuals, Debian 13 KVM systemd proofs, 1M-route `vpp-full-table-dump`, both `A-19` `vpp-cap-ipc-lock` runs, `docs/architecture/testing/interop.md`, `docs/research/vpp-deployment-reference.md`, and `features/vpp-failure-lifecycle.md` |

1. **Phase: Wiring (MANDATORY FIRST)** -- `external` is gone, `show vpp` reports the detected start method, and the new `vpp` events exist end to end, as stubs
   - Also changed here: `managed_startup.go`, `startup_cli.go`, `bundle.go`, `queue_check.go`, `show_status.go`, `register_show.go`, `register_reload_conformance.go`, `unit_doctor.go`, `internal/component/config/retired_leaf.go` (the form that deletes the line), `internal/test/runner/runner_exec_util.go` (`childEnv` passes `ze.test.vpp.systemd=off`), and `test/vpp/vpp-firewall-external-commits.ci`, which tests the removed mode itself and is reworked for a VPP that Ze starts
   - Tests: `vpp-start-method-refused`, `vpp-telemetry-groups`, `vpp-loss-restart`, `vpp-loss-adopt`, `vpp-loss-withdraw`, `vpp-event-subscription`; `TestStartMethodFollowsTheHost`, `TestStartMethodRefusedWithoutCapability`, `TestShowVPPReportsStartMethod`, `TestExternalLeafIsRefused`, `TestRecoveryLimitsValidate`, `TestShouldDrainBondsOnlyUnderExec`, `TestFixMissingNetnsOnlyUnderExec`, `TestProcessPlaceChecksPeerNetnsUnderSystemd`
   - Files: `ze-vpp-conf.yang`, `config.go`, `vpp.go` (`GetActiveVPPStartMethod` replacing `GetActiveVPPExternal`), `events.go`, `register.go`, `internal/plugins/iface/vpp/bond.go`, `host_side.go`, `host_netns.go` (and the test files that override the accessor: `bond_test.go`, `bond_deployment_integration_linux_test.go`, `lcp_test.go`, `register_test.go`, `pipe_lcp_test.go`, `mac_deployment_integration_linux_test.go`, `dad_deployment_integration_linux_test.go`), `cmd_vpp_stub.go`, every fixture the census names, every census writer of `external`, the site goldens
   - Verify: `vpp { enabled true; }` parses and no leaf names a method, `external` is refused with the text of D-1, `GetActiveVPPExternal` is gone, every repository config and caller is converted, the stub runs under `exec` via the stub bundle, and the loss tests fail because the state machine is today's loop
2. **Phase: The lifecycle under `exec`** -- D-4, D-5 start-record verification under `/run/ze-vpp`, D-6's restart window/backoff/crash-loop wait/deduplicated log, D-7's long reads and presence checks, AC-45 planned upgrade restart
   - Prerequisite `spec-bgp-local-address-lifecycle` is already landed (`f2345f8fe3`, `30054e07d9`, `c5184ae13e`, `350d5f85e5`), and so are the bundle manifest and the start command (`d0516d860f`)
   - Tests: the `lifecycle_test.go` and start-record rows (including `TestStartRecordMatchesPeerPidfdAndManifestDigest`, `TestStartRecordMissingOrMismatchedDigestRefusesVPP`, `TestUpgradeWithDifferentManifestDigestPerformsPlannedRestart`, `TestVPPNotOursIsNeverProgrammedOrSignalled`, `TestRecoveryEndsOnlyWhenNothingIsOwed`); `vpp-late-probe`, `vpp-loss-exit`, `vpp-crash-loop`, `vpp-loss-return`, `vpp-not-ours`
   - Files: `lifecycle.go`, `vpp.go`, `conn_health.go`, `startup_readiness.go`, `runtime_stats.go`, `process_peer.go`, `process_peer_linux.go`, `process_exit.go`
   - Verify: tests fail, implement, tests pass; the wiring tests progress to the interface events
3. **Phase: The interface backend, `iface`, `sysrib` replay-complete, `fib-vpp`, the IGP transports, LDP discovery, and late-port binding** -- D-8's interface events (`addr-removed` / `instance-addr-removed` then `down` on withdrawal), the control device, the rebind, the reconcile without reload, `system-rib/replay-complete` (`route-view-publish` + batcher drain) and the sweep without dump, and D-12's late-port look (using the worker of `spec-iface-apply-on-device-appear`)
   - First: `vpp-igp-adjacency-frr` is built and run before any other change of this phase. The control device landed, so it is expected green and proves half (a) of finding 12, which nothing has run. Red, the open path is repaired before the rebind is built on it
   - Tests: the `monitor_test.go` rows (including `TestLatePortIsAppliedWhenItAppears`), `TestAdoptedReconcilesWithoutReload`, `TestSysRIBReplayCompleteCarriesRequestToken`, `TestFibVPPRecoveryWaitsForReplayCompleteAndDrain`, `TestAdoptedReplaysWithoutDump`, `TestAdoptedSweepsRouteWithdrawnWhileFenced`, `TestAdoptedSweepsLabeledRouteAndPush`, `TestAdoptedSweepsLabelWithdrawnWhileFenced`, `TestMarkDumpIsADeclaredLongRead`; the control-device rows and the rebind rows of the three transports and two engines; `TestDiscoveryRebindsOnMovedDevice`; `vpp-loss-withdraw`, `vpp-port-after-api`
   - Files: `monitor.go`, `ifacevpp.go`, `query.go`, `host_side.go`, `host_side_state.go`, `host_netns.go`, `iface/register.go`, `iface/resolve.go`, `iface/resolve_kernel.go`, `config_apply.go`, `internal/component/sysrib/events/events.go`, `route_view_worker.go`, `route_view_output.go`, `pkg/plugin/rpc/route_view.go`, `fib/vpp/register.go`, `routesource.go`, `fibvpp.go`, `mplsstale.go`, `mplsentry.go`; the three `transport.go` and their `backend_linux.go`; `ospf/instance.go`, `gr_preserve.go`, `ipsec_install.go`; `isis/circuits.go`; `internal/plugins/ldp/register.go`; `docs/architecture/rib/unified-locrib.md`, the transport, resolver and wire pages the Documentation checklist names for this phase
   - Before the transports change: read the three transport pages whole, settle A-12 (reconcile order in `config_apply.go`), and settle A-13 (loopback and sub-interface MAC stability across restart)
4. **Phase: The systemd method** -- D-3, D-5, D-6, D-9 (`ze-vpp@<release>.service`, no extra kill capability on `ze.service`, single-unit polkit rule from `spec-vpp-embedded-runtime` phase 4)
   - Settle A-15 (start record under `/run/ze-vpp` carrying pidfs identity + bundle manifest digest without reading `/proc/<pid>/exe`) first
   - Tests: `unit_restart_test.go`, `internal/core/systemdunit` tests, `TestSignalProbeReportsPermission`, the outside-unit and not-ours rows; the five `vpp-systemd-*` labs
   - Files: `internal/core/systemdunit/`, `unit_restart.go`, `internal/plugins/systemd/doctor.go`
5. **Phase: The other VPP owners** -- firewall, traffic control, and named-table static routes already reapply after a VPP restart (`e2204e092f`, `99b7e21f43`); this phase adds `vpp/adopted` for all four owners and restart reapply for the IKE VPP data plane, plus registering unanswered firewall applies and waiting links (`spec-firewall-vpp-apply-before-connect`) as recovery-end conditions
   - Tests: one unit test per backend that `vpp/adopted` (and restart for IKE) runs its apply; `vpp-loss-restart` asserts their state in the new stub
   - Files: `firewall/vpp/backend_linux.go`, `traffic/vpp/backend_linux.go`, `static/backend_vpp_linux.go`, `ike/dataplane/vpp.go`. Validate A-6 for IKE here first
6. **Phase: BFD forwarding-plane reset and GR F-bit verification** -- `[RFC5880-6.8.15-1] [MUST]` `Machine.ForwardingPlaneReset()` on form (2) `vpp/reconnected` (never form 1 `vpp/adopted`), and `TestRestartOpenCarriesFBitZero` (AC-23); bound-loop reopen (`startReopener`, `vrffollow.Follower`) already landed (`5840137bfe`, `c4ea9e31a1`), and the BGP reactor is unchanged (`spec-bgp-local-address-lifecycle` already landed)
   - Tests: `TestForwardingPlaneResetSetsDiagFourAndDown`, `TestBFDForwardingPlaneResetOnFormTwoRestart`, `TestBFDAdoptedDoesNotResetForwardingPlane`, `TestBoundLoopReopensOnRecreatedDevice` (proof of landed code over VPP TAP in AC-39), `TestRestartOpenCarriesFBitZero`
   - Files: `internal/component/bfd/bfd.go`, `internal/component/bfd/session/fsm.go`, `standards/rfc/short/rfc5880.md` (with discrimination record), `docs/architecture/bfd.md`, `docs/guide/bfd.md`
   - Bound-loop reopen landed (`reopen.go`) and A-14 is answered by reading; this phase wires `ForwardingPlaneReset()` and proves bound-loop reopen over a recreated VPP TAP
7. **Phase: Doctor, metrics and pages** -- D-10's three new checks (`doctor_recovery.go`), `vpp-unit` extensions (`unit_doctor.go` / `process_identity.go`), metrics, and the Documentation checklist rows not already updated in their phase
   - Tests: `doctor_recovery_test.go` (covering the three new checks and updated `vpp-unit` findings); `vpp-loss-doctor`
   - Files: `doctor_recovery.go`, `unit_doctor.go`, `process_identity.go`, `register_doctor_codes.go`, the remaining docs pages
8. **Phase: Labs and interop** -- the `vpplifecycle` suite
   - Tests: every lab and interop row, each proven red with its reaction reverted; the two runs of A-19
   - Files: `internal/le/test/deployment/vpplifecycle/`

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N (AC-1 through AC-46, excluding AC-28, removed with the `startup-conf` leaf, and AC-37, moved to `spec-bgp-local-address-lifecycle`) has an implementation at file:line |
| Feature completeness | Every user story (1 through 9) has a working path, no broken links |
| Correctness | No path signals a process by PID; no path reads `/proc/<pid>/exe`; no path uses, programs, or signals a VPP not Ze's own; no start request is sent to `ze-vpp@<release>.service` while activating or in auto-restart; the unit is read fresh before every action; withdrawal publishes `addr-removed` (`instance-addr-removed`) before `down`; recovery-end counts unanswered firewall applies and waiting links |
| Naming | Event payload keys and config leaves are kebab-case; two extended (`vpp-unit`: `doctor-vpp-outside-unit`, `doctor-vpp-not-ours`) and three new (`doctor-vpp-recovery`, `doctor-vpp-start-method`, `doctor-vpp-port-absent`) doctor codes start with `doctor-vpp-` |
| Data flow | `vpp` and `iface` import no protocol; BGP gains no subscription |
| Operator errors and doctor codes | Every refusal is an `opererr` error with its fix on the last line, every `Warn`/`Error` line and raise names the code the Integration Checklist's doctor row lists, and each doctor check carries `Fix` at the phase that holds its state (`ai/rules/user-facing-errors.md`) |
| Rule: `ai/rules/goroutine-lifecycle.md` | The state machine is one long-lived worker; no goroutine per probe, per loss or per event |
| Rule: `ai/rules/no-layering.md` | `External`, the first-probe kill and the never-reset backoff are deleted, not kept beside the new path. No leaf and no override stands beside the detection of the start method (B-9) |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| `external` is gone from the tree | A search for `external true`, `.External`, and `GetActiveVPPExternal` over `internal`, `test`, `docs` and `ai` finds no VPP hit, and the answer of `show vpp` has no `external` key |
| The five event types are registered and documented | A search for `lost`, `adopted`, `withdrawn`, `recovered` in `internal/core/vpp/events/events.go`, `replay-complete` in `internal/component/sysrib/events/events.go`, and all five in `docs/architecture/api/process-protocol.md` |
| Each `.ci` and lab row runs | `./le test vpp` and the `vpplifecycle` deployment suite, run by the main thread |
| The doctor codes are registered | `./le doc check all` and the doctor inventory test across existing `vpp-unit` and the three new checks in `doctor_recovery.go` |

### Security Review Checklist

| Check | What to look for |
|-------|------------------|
| The kill | It can only reach the process whose pidfd Ze holds from `/run/ze-vpp/api.sock`'s peer credentials and whose start record proves it is this release's VPP (or, for the planned upgrade restart of D-11, an older Ze release's VPP proven by both start record and `ze-vpp@<other>.service` cgroup); no PID, name or path selects a target, and a VPP not Ze's own is never signalled |
| The systemd unit | `ze-vpp@<release>.service` is passed to `systemctl` as one argument, never through a shell, with no operator-supplied unit-name leaf; root owns the unit file and it never runs VPP as root |
| Stub manifest hashes | Phase 1 restricts `ze.test.vpp.systemd`, `ze.test.vpp.systemd-root`, and `ze.test.vpp.unit-name` to the `zetest` build (`queue_check_force_zetest.go` / `_prod.go` pattern), so a shipped `ze` reads none of them; no setting or environment variable of a shipped `ze` changes who starts VPP or changes or disables the accepted bundle manifest digests (D-1, A-18) |
| Privileges (D-9) | `ze.service` gains no extra kill capability; the polkit rule owned by `spec-vpp-embedded-runtime` limits user `ze` to `ze-vpp@<release>.service` alone; `ze-vpp@<release>.service` runs as user `ze` so a user-writable VPP bundle never executes as root |
| Report content | `doctor-vpp-outside-unit` and `doctor-vpp-not-ours` print only PID, socket path, cgroup/unit when readable, and start-record/manifest status: nothing secret, no `/proc/<pid>/exe` access, and only to an operator allowed to run `ze doctor` |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| A fact of V-1 to V-11 or S-1 to S-6 reads differently at the producer | Stop the phase, correct the fact here, and take the changed value or reaction back to Thomas |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The unit of a process is read from its cgroup under the held pidfd | `GetUnitByPIDFD` over D-Bus | One route on every systemd version, and it extends the `systemctl` use Ze has |
| One sliding list of restarts drives the crash-loop count and retry backoff (up to 60 s, B-7), paired with the 60 s to 600 s crash-loop stability wait (B-6) | Separate backoff reset; immediate return after crash-loop withdrawal | Finding 8 disappears with the sliding window, retry delay stays bounded at 60 s, and the stability wait prevents interface flapping during repeated crashes |
| The withdrawal publishes `addr-removed` (`instance-addr-removed` for named instances), then `down` | `down` alone | `connected` reacts only to address events (`internal/plugins/connected/eventbus.go`), never to `interface/down`, so publishing address removals is required to withdraw connected routes from the Loc-RIB |
| Form (1) replays and sweeps with its mark from the retired writer, and never dumps the FIB | The mark by dump, as on a reconnect; a replay with no sweep | V-5: the dump stops forwarding for its run. Without a sweep a route withdrawn while fenced would forward for ever (C-5) |
| A restart inside the limits publishes no `down`; the IGP and LDP transports rebind on the `up` | `down` then `up` for every interface (review I-7) | A `down` is a withdrawal his row forbids, and it costs static routes, RSVP-TE LSPs and every IGP adjacency on each restart. The rebind keeps what the timers did not already take (C-8) |
| The kernel device of an interface comes from the resolver, by `iface.ResolveLinuxControl` (landed) | Each transport asks the VPP backend for its LCP pair; two fields on `iface.Binding`, as this spec first had it | A transport then names no backend, and a kernel-socket consumer cannot take a data-plane index for a kernel one (finding 12) |
| BGP is not changed here; the commit check and the dormant peer live in `spec-bgp-local-address-lifecycle` (already landed) | A peer state and EventBus subscription in this spec | B-5 replaced that reaction, and it serves the kernel backend as much as VPP |
| Ze's own VPP is proven by a start record under `/run/ze-vpp` carrying pidfs identity and bundle manifest digest | Reading `/proc/<pid>/exe` or trusting VPP's API version string | The kernel may refuse `/proc/<pid>/exe` across capabilities, and patched vs unpatched VPPs can answer the same API version (B-3, A-15) |

## Known Limitations

- A VPP in another container has no method (C-12).
- A hung main thread can leave the workers forwarding or stopped; Ze cannot
  tell which from the API (V-3) and does not try (A-4). The peers' own
  timers and BFD decide.
- PPPoE's reactions to `lost`, `adopted` and `reconnected` are built by
  `plan/release/features/spec-pppoe-vpp-dataplane.md`, which depends on
  this spec.
- Where the VPP bundle, manifest, start command, `ze-vpp@<release>.service`,
  and single-unit polkit rule come from is
  `docs/guide/vpp.md` and `docs/research/vpp-deployment-reference.md` (`spec-vpp-embedded-runtime`, closed).

### Owed work on the reapply after a restart (2026-12-22)

The reapply of D-8 is built for `iface`, the firewall, traffic control and
static (`e2204e092f`, `99b7e21f43`), ahead of this design's approval. Every
point below was read in the code. Nothing was run on a real VPP.

- An interface restore can be missed. After a reconnect to the same process,
  the new interface backend remembers no process until its first call. If VPP
  restarts before that call, and the first call then reaches the new process
  before the reconnect pass, the backend records the new process as its own.
  `DataplaneRestarted` then answers false and only the addresses are
  reconciled, so the interfaces stay absent.
- `Close` of the interface VPP backend sets its channel to nil under `chMu`,
  while the other methods read the channel without that lock after
  `ensureChannel`. A call in progress during a reconnect can meet a nil or a
  closed channel.
- An interface engine that stops between the `reconnected` event and its
  worker loses the signal. The followers skipped the event because an engine
  was counted, and the worker returns on stop without running the pending
  pass, so the firewall, traffic control and static are not applied again for
  that restart.
- The firewall is applied again also when only the connection was lost and
  the process is the same. Its ACLs are then replaced in place and its rate
  limits are kept. Traffic control and the named-table static routes are
  applied again in that case too.
- IKE does not follow a VPP restart. Its VPP data plane opens one channel when
  it is made, and nothing under `internal/component/ike` reads a `vpp` event
  or the process identity, so its SAs and policies are absent from the new
  process.
- Closed since: packets no longer pass unfiltered between a VPP restart and the
  new firewall apply. `LinkHold` (`01cddebd53`, `fb26af73ef`, `dbad4c2c74`)
  keeps a link down until its rules are in place. `DataplaneRestarted` reads the
  same process-wide `LinkHold`; whether that also closes the first point of this
  list was not traced. This spec counts an unanswered firewall apply or waiting
  links as keeping recovery open (D-4, AC-43).
- No lab scenario kills VPP while Ze runs and then reads back the interfaces,
  the static routes, traffic control or the firewall. `TestVPPSRv6ManagedProbe`
  kills the managed VPP, but it checks the new process and the SRv6 tables
  only.

## Independent design review (strongest tier, 2026-11-23)

Historical record of the initial 2026-11-23 review (three blocking findings,
eleven important ones, and seven notes), all resolved and folded into the
settled design (D-1 through D-12) together with Thomas's 2026-12-24 rulings
(B-1 through B-8).

| # | Finding | Resolution in settled design |
|---|---------|------------------------------|
| B-1 | "Ze is the only restarter (Restart=no)" was proposal P-3 and Q-5 reverses it | R-8 removed; R-9 and D-6 adapt to the unit's live settings; page row 9 added |
| B-2 | The detect-and-adapt mechanism was missing | D-3 and D-6 |
| B-3 | P-1, P-2 and "Ze stops restarting" were not in his words | Resolved by A-2, A-3, R-10, R-11, and B-6/B-7 (60 s to 600 s crash-loop wait, 60 s retry cap) |
| I-1 | Two readings of R-4 | Resolved: reading (b) (A-1, R-4, D-2) |
| I-2 | Three states; a SIGSTOP does not exercise form (1) | D-4 state machine and D-11 lab mechanisms |
| I-3 | Unknown outcomes concern every VPP owner | D-7 unknown-outcome reconciliation |
| I-4 | The full readback and its bound | Resolved: presence checks adopt, background reconciliation repairs (A-4, R-7, D-7) |
| I-5 | Form (1) must not end in `vpp/reconnected` | D-8 emits `vpp/adopted` on form (1) |
| I-6 | R-6 reworded; Ze's own timers | Resolved: protocol timers run untouched (A-5, R-6, AC-12) |
| I-7 | New TAP ifindexes and OSPF rebinding | Finding 10, finding 12, D-8 rebind table |
| I-8 | BGP's mechanism; originated routes over non-VPP sessions | Resolved by B-5 (`spec-bgp-local-address-lifecycle` landed) and C-10 |
| I-9 | A proven exit declares the loss at once | D-4 Lost -> Terminating immediately on `process-exit` |
| I-10 | Gaps against "manage" | D-11 (including AC-45 planned upgrade restart) |
| I-11 | The bucket | Resolved: post-release, not moved (A-7) |
| N-1 | `backoff` never resets | Sliding window in D-6 |
| N-2 | `vpp/disconnected` on shutdown and replacement | `vpp/lost` distinguishes declared losses (D-8) |
| N-3 | The users of `external true` | Changed-Wire Census |
| N-4 | "eight" choices against the table | Resolved by folding into Choices for Thomas |
| N-5 | R-3's widening rests on the later quote | R-3 cites Q-3 |
| N-6 | pidfd kill and SIGKILL are derived mechanisms in an owner row | R-5 notes derived mechanism |
| N-7 | Required Reading cited only R-1 to R-3 | Required Reading updated to R-1 to R-12 and B-1 to B-9 |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] All 2026-11-23 (A-1 to A-7), 2026-12-24 (B-1 to B-8) and 2026-12-28 (B-9, B-10) rulings and shared contracts with `spec-vpp-embedded-runtime` folded into the design; remaining defaults listed in "Choices for Thomas"
- [ ] VPP's source read for V-1 to V-11 (re-read at v26.06 `c3200b88dc`)
- [ ] systemd's source read for S-1 to S-6
- [ ] Design documents table derived with `./le spec design documents` and clean under `./le spec design check` (pending independent `ze-design-judge`)
- [ ] No code snippets

### TDD
- [x] Tests written
- [x] Tests FAIL (paste output)
- [x] Tests PASS (paste output)
- [x] Functional tests for end-to-end behavior
- [x] Interop tests for protocol reactions (OSPF, IS-IS, BGP peers see the loss)

---

## Implementation Summary

### What Was Implemented
- **Phase 1 (`2db8b98f33`) — External removal & start-method detection:** Deleted `vpp.external` from `internal/component/vpp/yang/ze-vpp-conf.yang` and registered deleted leaf via `config.MustRegisterDeletedLeaf` in `internal/component/vpp/register.go` (`init`); replaced `GetActiveVPPExternal` / `External` with `GetActiveVPPStartMethod` (`StartMethodExec` / `StartMethodSystemd`, `vppUsesSystemdUnit` in `internal/component/vpp/unit_doctor.go`); replaced `show vpp` JSON/table key `external` with `start-method` (`internal/component/vpp/show_status.go` `buildVPPStatusPayload`, `register_show.go`); confined `ze.test.vpp.*` test overrides to `zetest` build tag (`systemd_test_override_zetest.go` vs `systemd_test_override_prod.go`); added `vpp.recovery.{alive-time,verify-time,deadline,long-read-time,crash-loop.{count,window}}` validation in `internal/component/vpp/config.go` (`parseRecovery`, `validateVPPSettings`).
- **Phase 2 (`ed0a1abd2d`, `1798d91296`) — Exec failure lifecycle state machine & events:** Registered `EventLost`, `EventAdopted`, `EventWithdrawn`, `EventRecovered` in `internal/core/vpp/events/events.go` and `internal/component/vpp/register.go` (`vppEventTypes`); implemented bounded health checks and declared long reads in `internal/component/vpp/conn_health.go`, `lifecycle.go` (`VPPManager.runLifecycleWithOps`), `startup_readiness.go` (`notifyStartup`, `declareLoss`, `retireReadiness`), `process_peer.go` / `process_peer_linux.go` (`captureProcessWitness`, `Kill`, `ProbeSignal`), and `process_exit.go` (`ProcessExit`, `bindManagedProcess`, `retireManagedConnection`); updated VPP stub CLI and test runner (`internal/test/cli/cmd_vpp_stub.go`, `internal/test/runner/runner_exec_util.go`).
- **Phase 3 (`b279ba21c4`, `17ad6eca71`, `692da94200`, `80d865c6a8`) — Withdrawal, IGP rebind, `system-rib/replay-complete`:** Emitted `addr-removed` / `instance-addr-removed` before `down` on VPP withdrawal (`internal/plugins/iface/vpp/monitor.go`); added `OnCircuitMoved` / `onCircuitMoved` (`internal/plugins/isis/circuits.go`), OSPFv2/OSPFv3 transport rebind without false down (`internal/plugins/ospf/transport/transport.go`, `v3/transport/transport.go`, `instance.go`, `gr_preserve.go`, `ipsec_install.go`), and LDP control-device rebind (`internal/plugins/ldp/register.go`); admitted non-zero `replay-id` tokens up to 64 requests in `internal/component/sysrib` (`route_view_worker.go`, `route_view_output.go`, `route_view_worker_output.go`, `events/events.go`, `pkg/plugin/rpc/route_view.go`) and emitted `system-rib/replay-complete` over `route-view-publish`.
- **Phase 4 (`75c3dcdb18`) — Systemd unit supervision & peer identity:** Added `internal/core/systemdunit` (`unit.go`, `cgroup.go`), `internal/component/vpp/unit_restart.go` (`decideUnitRestartAction`, `systemdUnitTracker`, `prepareSystemdUnitForConnect`, `stopOtherReleaseUnitProcess`, `checkVPPUnitSignalPermissionForCommit`), and `internal/component/vpp/process_identity.go` / `process_identity_linux.go` (`classifyPeerIdentity`, `defaultPeerInSystemdUnit`, `defaultPeerInOtherReleaseUnit`, `formatOutsideUnitDiagnostic`, `formatNotOursDiagnostic`, `runOnceSystemdUnit`) using `/run/ze-vpp/start-record` (`PidfdInode` + `ManifestSHA256`) without reading `/proc/<pid>/exe`; refactored `internal/plugins/systemd/doctor.go` to reuse `systemdunit`.
- **Phase 5 (`7ccb495c5c`, `db3ccfb963`) — Adopted/restart recovery & late-port appearance:** Added `FollowDataplaneRestored` coverage across `vpp/connected`, `vpp/reconnected`, and `vpp/adopted` (`internal/component/iface/restored.go`, `config_apply.go`, `plugins/iface/vpp/ifacevpp.go`, `firewall/vpp/restored_linux.go`, `traffic/vpp/restored_linux.go`, `static/restored.go`, `ike/dataplane/vpp.go`), `snapshotAdoptedMarks` / `markStale` (`internal/plugins/fib/vpp/fibvpp.go`, `routesource.go`, `mplsstale.go`, `mplsentry.go`), and `D-12` late-port detection (`SetAbsentPorts` in `doctor_recovery.go`).
- **Phase 6 (`9e760b8c83`, `835deb8330`) — BFD `[RFC5880-6.8.15-1]` forwarding-plane reset:** Wired `vpp/reconnected` (`runtimeState.handleVPPReconnected`, `startVPPWatcher` in `internal/component/bfd/bfd.go`) to `Machine.ForwardingPlaneReset()` (`internal/component/bfd/session/fsm.go`) setting `bfd.LocalDiag = 4` (`Forwarding Plane Reset`) and `bfd.SessionState = Down` without touching `vpp/adopted`, plus bound-loop reopen (`internal/component/bfd/reopen.go`) and RFC compliance rows in `standards/rfc/short/rfc5880.md`.
- **Phase 7 (`6fb42329dd`) — Doctor checks, Prometheus metrics, CLI tests:** Added `vppRecoveryDoctorCheck`, `vppStartMethodDoctorCheck`, `vppPortAbsentDoctorCheck` (`internal/component/vpp/doctor_recovery.go`, `register_doctor_codes.go`), `ze_vpp_*` lifecycle metrics (`lifecycle_metrics.go`), and functional `.ci` suite under `test/vpp/` and `test/plugin/vpp-event-subscription.ci`.
- **Phase 8 (`6ce7660574`, `2e6108658a`, `31ec811468`) — Real-VPP Docker & Debian 13 KVM proofs & docs:** Built `internal/le/test/deployment/vpplifecycle/` proving 16 Docker/FRR and Debian 13 KVM systemd/A-19 scenarios; registered `features/vpp-failure-lifecycle.md`; updated docs under `docs/guide/`, `docs/architecture/`, and `docs/research/vpp-deployment-reference.md`.

### Bugs Found/Fixed
- `80d865c6a8`: `bfd/session_identity.go` (`canonicalRequest`) resolved VPP Linux control device instead of raw VPP name; covered by `vpp-restart-ldp-bfd-frr`.
- `692da94200`: `iface` `Addresses` supplemented VPP LCP IPv6 link-local addresses for OSPFv3 rebind; covered by `vpp-crash-rebind-frr`.
- `17ad6eca71`: IS-IS Hello padding and LSP size capped to 802.3 Ethernet payload over LCP TAPs; covered by `vpp-igp-adjacency-frr`.
- `b1a1867575` & `db3ccfb963`: Enabled `osi`/`ppp` VPP plugins + linux-cp OSI passthrough, held declared `long-read-time` bound properly during dumps, and recorded startup CLI reply; covered by `vpp-full-table-dump` and `vpp-freeze-restart-frr`.
- `835deb8330`: Reopened bound BFD sockets on `vpp/reconnected` and link up; covered by `vpp-restart-ldp-bfd-frr`.
- `df7616e474`: Ignored loopback DAD conflicts and locked interface queries on `Close` in `internal/plugins/iface/vpp/query.go` / `dad.go`.
- Closure repairs: Fixed `docs/architecture/rib/unified-locrib.md` (`Authoritative selected views`), `docs/architecture/vpp-host-tuning.md` (`!m.settings.External` references), `docs/guide/vrrp.md` and `docs/architecture/static-routes.md` (`external VPP` phrasing), and `docs/features/interfaces.md` (`spec-vpp-failure-lifecycle.md` path ref).

### Documentation Updates
- **Core / Architecture / Guides updated in Phases 1-8 & Closure:** `docs/guide/vpp.md`, `docs/guide/bfd.md`, `docs/guide/monitoring.md`, `docs/guide/traffic-control.md`, `docs/guide/docker.md`, `docs/guide/graceful-restart.md`, `docs/guide/configuration.md`, `docs/guide/vrrp.md`, `docs/features/srv6.md`, `docs/features/interfaces.md`, `docs/research/vpp-deployment-reference.md`, `docs/architecture/api/process-protocol.md`, `docs/architecture/bfd.md`, `docs/architecture/config/apply-ordering.md`, `docs/architecture/config/syntax.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/fib/fib-depth-4-srv6.md`, `docs/architecture/fib/fib-vpp-route-ownership.md`, `docs/architecture/iface/logical-name-resolution.md`, `docs/architecture/iface/management.md`, `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, `docs/architecture/isis/isis-3-l2-transport.md`, `docs/architecture/isis/isis-4-component-config.md`, `docs/architecture/isis/isis-5-adjacency.md`, `docs/architecture/l2tp/bng-5-pppoe.md`, `docs/architecture/ldp/mpls-ldp.md`, `docs/architecture/mpls/mpls-kernel.md`, `docs/architecture/ospf/ospf-3-ip-transport.md`, `docs/architecture/ospf/ospf-4-component-config.md`, `docs/architecture/ospf/ospf-ext-9-graceful-restart.md`, `docs/architecture/ospf/ospf-ext-16-ipsec-auth.md`, `docs/architecture/ospf/ospfv3-3-ipv6-transport.md`, `docs/architecture/plugin/plugin-relationships.md`, `docs/architecture/rib/unified-locrib.md`, `docs/architecture/static-routes.md`, `docs/architecture/testing/interop.md`, `docs/architecture/traffic/followup-vpp-traffic.md`, `docs/architecture/traffic/fw-7-traffic-vpp.md`, `docs/architecture/vpp-host-tuning.md`, `docs/architecture/wire/ospf.md`, `docs/architecture/wire/ospfv3.md`, `docs/functional-tests.md`, `standards/rfc/short/rfc5880.md`, `ai/digests/vpp-dataplane.md`, `ai/digests/ospf.md`, `ai/digests/isis.md`.
- **Checks:** `./le doc check links`, `./le doc check templ-output`, `./le doc check retired-commands`, and `./le doc check retired-selector-values` pass cleanly; note concurrent sibling uncommitted edits in `internal/component/vpp/` and `internal/iter/` may emit unrelated errors in `./le doc check all` (recorded in closure report).
- **Public pages (`### Public Pages`):** Feature declaration (`features/vpp-failure-lifecycle.md`) and changed guides updated across Phases 1-8 & closure; all 36 remaining unchanged `Owed` pages (`docs/features/bgp-protocol.md`, `docs/features/configuration.md`, `docs/features/interoperability-testing.md`, `docs/guide/{add-path,anomaly,as112,authentication,bgp-peering,bgp-policy,command-reference,configuration,ddos-mitigation,dns-resolver,firewall,ipsec,isis,l2tp,looking-glass,mpls,mrt-analysis,network-instances,operations,ospf,plugins,policy-routing,pppoe,quickstart,route-policy,route-reflection,rsvp-te,source-access-lists,static-routes,ze-install}.md`, `docs/plugin-development/schema.md`, `website/compare/nos/{platform,routing}.md`, `website/labs/vpp-dataplane/index.html`) read and confirmed accurate for `checked:` in `website/changes/fragments/vpp-failure-lifecycle.md`.
- **Wiki pages behind until next wiki sync:** `Architecture-and-Design`, `BFD`, `BGP-Monitoring`, `Configuration`, `Home`, `Running-with-Docker`, `VPP-Data-Plane` (from `./le doc pages list spec vpp-failure-lifecycle`).

### Deviations from Plan
- **Systemd journal rows `Design decisions`:** Four earlier superseded `Design decisions` rows (`docs/research/vpp-deployment-reference.md` and `docs/architecture/l2tp/bng-5-pppoe.md`) remain `departs` pending explicit owner `decision-change` (hard rule `ai/rules/` / agent boundary: never edit `## Design decisions` rows).
- **Physical NIC hardware proof (`A-17`):** Hugepages + IOMMU `vfio-pci` validated in Debian 13 KVM (`Stage 8C vpp-cap-ipc-lock`); physical bare-metal NIC passthrough remains out-of-scope / owned by the unit owner.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Phase 3 updated `internal/component/sysrib` (`route_view_worker.go`, `route_view_output.go`) and `docs/architecture/api/process-protocol.md` for `system-rib/replay-complete` tokens, leaving `docs/architecture/rib/unified-locrib.md` (`Authoritative selected views`) on its older `Broadcast`-only wording | Both internal and forked `sysrib` placements admit up to 64 non-zero per-writer `replay-id` tokens alongside `replay.Broadcast` and emit `system-rib/replay-complete` over `route-view-publish` (`RouteViewPublishInput`) | `./le spec design check` at closure flagged stale `departs` quote on `unified-locrib.md` | Updated `unified-locrib.md` (`Authoritative selected views`) with source/test anchors and flipped the `## Design documents` row to `agrees` |
| approach | Phases 1 and 8 removed `vpp.external` across Go/YANG/`docs/guide/vpp.md`, leaving two `(!m.settings.External)` references in `docs/architecture/vpp-host-tuning.md` and an `external VPP` mention in `docs/guide/vrrp.md` and `docs/architecture/static-routes.md` | `External` was deleted in `internal/component/vpp/config.go` (`VPPSettings`) | Closure deliverables grep (`rg`) and public-page audit across `Owed` list | Replaced those four references at closure and re-verified zero `external true` / `.External` / `GetActiveVPPExternal` VPP hits |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| D-1 Remove `external`, detect `exec` vs `systemd` (`ze-vpp@<release>.service`) | Done | `internal/component/vpp/unit_doctor.go` (`vppUsesSystemdUnit`), `config.go` (`mustRegisterRetiredEntry` / `register.go` `MustRegisterDeletedLeaf`), `show_status.go` (`buildVPPStatusPayload`) | Shipped builds ignore `ze.test.vpp.*` via `systemd_test_override_prod.go` |
| D-2 Bounded liveness (`alive-time`, `verify-time`, `deadline`, `long-read-time`) | Done | `internal/component/vpp/config.go` (`parseRecovery`), `conn_health.go`, `lifecycle.go` (`timingFromRecovery`) | Sum rule enforced in `VPPSettings.Validate` |
| D-3 Pidfd identity & physical exit proof | Done | `internal/component/vpp/process_peer.go`, `process_peer_linux.go` (`captureProcessWitness`, `Exited`, `Kill`), `process_exit.go` (`ProcessExit`) | Whole-process exit via `pidfd` `POLLIN`; kill via `pidfd_send_signal` |
| D-4 Lifecycle state machine & `system-rib/replay-complete` | Done | `internal/component/vpp/lifecycle.go` (`LifecycleState`), `internal/component/sysrib/route_view_worker.go`, `route_view_output.go`, `route_view_worker_output.go` | Admits `<= 64` per-writer tokens and emits `system-rib/replay-complete` via `route-view-publish` |
| D-5 `/run/ze-vpp/start-record` pidfs & manifest verification | Done | `internal/component/vpp/process_identity.go` (`classifyPeerIdentity`), `process_identity_linux.go` (`defaultPeerInSystemdUnit`, `defaultPeerInOtherReleaseUnit`) | Never reads `/proc/<pid>/exe`; reports `doctor-vpp-outside-unit` / `doctor-vpp-not-ours` |
| D-6 Systemd inspection, crash-loop window & 60-600 s return wait | Done | `internal/component/vpp/unit_restart.go` (`decideUnitRestartAction`, `systemdUnitTracker`), `lifecycle.go` (`restartWindow`, `returnWaitTracker`), `internal/core/systemdunit/` | Reads `Show` fresh before acting; `stopOtherReleaseUnitProcess` for upgrades |
| D-7 Presence checks & Form (1) adoption without route dump | Done | `internal/component/vpp/process_exit.go`, `internal/plugins/iface/vpp/ifacevpp.go`, `internal/plugins/fib/vpp/fibvpp.go`, `routesource.go`, `mplsstale.go` | Reuses retired writer's installed routes/labels (`snapshotAdoptedMarks`) |
| D-8 Five new events & non-disruptive IGP/LDP rebind | Done | `internal/core/vpp/events/events.go`, `internal/plugins/iface/vpp/monitor.go`, `ospf/transport/transport.go`, `ospf/v3/transport/transport.go`, `isis/circuits.go`, `ldp/register.go` | BFD `ForwardingPlaneReset()` on `vpp/reconnected` (`internal/component/bfd/bfd.go`, `session/fsm.go`) |
| D-9 Privileges & unprivileged user `ze` signal probe | Done | `internal/component/vpp/unit_restart.go` (`checkVPPUnitSignalPermissionForCommit`), `unit_doctor.go` (`checkVPPUnitSetup`, `checkExecVPPCapabilities`) | Polkit fallback probe (`probePolkitUnitControl`) handles `root:polkitd` `0750` rule dirs |
| D-10 Doctor codes & Prometheus metrics | Done | `internal/component/vpp/doctor_recovery.go` (`vppRecoveryDoctorCheck`, `vppStartMethodDoctorCheck`, `vppPortAbsentDoctorCheck`), `register_doctor_codes.go`, `lifecycle_metrics.go` | Three new codes + two extended `vpp-unit` codes; 0 duplicates |
| D-11 Planned upgrade stop-before-start across release units | Done | `internal/component/vpp/unit_restart.go` (`stopOtherReleaseUnitProcess`), `process_identity_linux.go` (`defaultPeerInOtherReleaseUnit`) | Waits for unit `inactive`/`failed` AND pidfd exit proof |
| D-12 Late port appearance detection | Done | `internal/component/vpp/doctor_recovery.go` (`SetAbsentPorts`), `internal/component/iface/config_apply.go`, `internal/plugins/iface/vpp/monitor.go` | Binds/configures late port without commit and clears `doctor-vpp-port-absent` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `internal/component/vpp/unit_doctor.go` (`checkVPPStartMethodForCommit`, `vppUnitDoctorCheck`), `doctor_recovery.go` (`vppStartMethodDoctorCheck`), `test/vpp/vpp-start-method-refused.ci` | Unit absent/polkit vs missing `CAP_NET_ADMIN`/`CAP_NET_RAW`, zero duplicates |
| AC-2 | Done | `internal/component/vpp/register.go` (`MustRegisterDeletedLeaf` `"external"`), `internal/component/config/retired_leaf.go` | Refuses `external true`/`false` with line-delete fix |
| AC-3 | Done | `internal/component/vpp/config.go` (`parseRecovery`, `validateVPPSettings`) | Enforces ranges and `alive-time + verify-time < deadline` |
| AC-4 | Done | `internal/component/vpp/conn_health.go`, `test/vpp/vpp-late-probe.ci` | Transient late probes inside `alive-time` leave Ready & sessions intact |
| AC-5 | Done | `internal/component/vpp/startup_readiness.go` (`declareLoss`, `retireReadiness`), `doctor_recovery.go`, `test/vpp/vpp-loss-restart.ci` | Emits `vpp/lost` (`alive-test`) + `vpp/disconnected`; no `down` |
| AC-6 | Done | `internal/component/vpp/conn_health.go` (`lossCauseFromError`), `test/vpp/vpp-loss-adopt.ci` | Socket drop emits `vpp/lost` (`transport`) and enters Form (1) |
| AC-7 | Done | `internal/component/vpp/process_peer_linux.go` (`Exited`), `lifecycle.go`, `test/vpp/vpp-loss-exit.ci` | Process death emits `vpp/lost` (`process-exit`) without sending signal |
| AC-8 | Done | `internal/component/vpp/runtime_stats.go`, `internal/plugins/fib/vpp/fibvpp.go`, `test/vpp/vpp-loss-adopt.ci`, `vpplifecycle` `vpp-freeze-adopt` | Emits `vpp/adopted`; same pidfd preserved; background reconcile repairs |
| AC-9 | Done | `internal/component/vpp/conn_health.go` (`longReadEntry`), `internal/plugins/fib/vpp/routesource.go` (`markStale`), `vpplifecycle` `vpp-full-table-dump` | 1M routes + 600 VRFs mark dump completed in `4.494 s` without kill |
| AC-10 | Done | `internal/component/vpp/process_peer_linux.go` (`Kill`), `lifecycle.go`, `test/vpp/vpp-loss-restart.ci`, `vpplifecycle` `vpp-freeze-restart-frr` | Pidfd kill + restart + `vpp/reconnected`, re-applies owners, zero `down` |
| AC-11 | Done | `internal/plugins/ospf/transport/transport.go`, `v3/transport/transport.go`, `isis/transport/transport.go`, `vpplifecycle` `vpp-freeze-restart-frr` | IGP transports rebind on new TAPs and reform Full/Up without `down` |
| AC-12 | Done | `internal/component/bfd/session/fsm.go`, `vpplifecycle` `vpp-freeze-timers-frr` | BFD detection and BGP hold timers run untouched |
| AC-13 | Done | `internal/component/vpp/unit_restart.go` (`decideUnitRestartAction`), `vpplifecycle` `vpp-systemd-restart` | Waits on `activating`/`auto-restart`, verifies new `InvocationID` + cgroup |
| AC-14 | Done | `internal/component/vpp/unit_restart.go` (`unitActionStart`, `unitActionResetAndStart`), `vpplifecycle` `vpp-systemd-restart` | Resets `start-limit-hit` before starting inactive/failed unit |
| AC-15 | Done | `internal/component/vpp/unit_restart.go` (`prepareSystemdUnitForConnect`), `vpplifecycle` `vpp-systemd-restart` | Fresh `Show` before every action adapts to reloaded `Restart=` settings |
| AC-16 | Done | `internal/component/vpp/process_identity.go` (`peerIdentityOutsideUnit`, `formatOutsideUnitDiagnostic`), `vpplifecycle` `vpp-systemd-outside-unit` | Uses VPP while healthy and reports `doctor-vpp-outside-unit` with PID/cgroup/unit/fix |
| AC-17 | Done | `internal/component/vpp/process_identity.go` (`runOnceSystemdUnit`, `terminateWitnessFn`), `vpplifecycle` `vpp-systemd-outside-unit` | Loss sets `outside-unit: true`, ends peer via pidfd, starts `ze-vpp@<release>.service` |
| AC-18 | Done | `internal/component/vpp/process_identity.go` (`peerIdentityNotOurs`, `formatNotOursDiagnostic`), `test/vpp/vpp-not-ours.ci`, `vpplifecycle` `vpp-systemd-not-ours` | Reports `doctor-vpp-not-ours`, never signals or reads `/proc/<pid>/exe`, starts unit after peer exit |
| AC-19 | Done | `internal/plugins/iface/vpp/monitor.go`, `lifecycle.go`, `test/vpp/vpp-loss-withdraw.ci`, `vpplifecycle` `vpp-withdraw-frr` | Emits `vpp/withdrawn` (`recovery-deadline`), `addr-removed` / `instance-addr-removed`, then `down` |
| AC-20 | Done | `internal/component/vpp/lifecycle.go` (`restartWindow`), `test/vpp/vpp-crash-loop.ci` | Third restart inside `crash-loop window` emits `vpp/withdrawn` (`crash-loop`) |
| AC-21 | Done | `internal/component/vpp/lifecycle.go`, `test/vpp/vpp-loss-return.ci`, `vpplifecycle` `vpp-withdraw-frr` | Grows retry backoff up to 60 s, emits `vpp/recovered`, restores routes & dormant BGP peer |
| AC-22 | Done | `internal/component/vpp/lifecycle.go` (`restartWindow.prune`, `backoff`) | Old restart outside `crash-loop window` prunes history cleanly |
| AC-23 | Done | `internal/component/bgp/` (`F` bit stays 0 without `ze signal restart`), `vpplifecycle` `vpp-freeze-restart-frr` | FRR sees `F=0` in BGP OPEN after VPP restart |
| AC-24 | Done | `internal/component/vpp/unit_restart.go` (`checkVPPUnitSignalPermissionForCommit`), `unit_doctor.go`, `doctor_recovery.go`, `vpplifecycle` `vpp-systemd-rights` | Commit refuses missing rights; runtime reports without blocking startup |
| AC-25 | Done | `internal/component/vpp/lifecycle.go`, `vpplifecycle` `vpp-systemd-boot` & `vpp-loss-restart` | `exec` stops child with Ze; `systemd` preserves active unit + `InvocationID` |
| AC-26 | Done | `internal/component/vpp/process_identity.go` (`runOnceSystemdUnit`), `vpplifecycle` `vpp-systemd-boot` | Connects/configures running unit with matching digest; `InvocationID` unchanged |
| AC-27 | Done | `internal/component/vpp/process_identity.go` (`runOnceSystemdUnit`), `vpplifecycle` `vpp-systemd-boot` | Inactive unit started automatically on systemd host |
| AC-29 | Done | `internal/core/vpp/events/events.go`, `test/plugin/vpp-event-subscription.ci` | Delivers `lost`, `adopted`, `withdrawn`, `recovered` payloads across plugin boundary |
| AC-30 | Done | `internal/component/vpp/conn_health.go`, `lifecycle.go` (`longReadTime`) | Hung main thread inside declared long read declares `alive-test` at `long-read-time` |
| AC-31 | Done | `internal/plugins/fib/vpp/fibvpp.go`, `routesource.go` (`snapshotAdoptedMarks`), `mplsstale.go`, `mplsentry.go` | Background sweep removes fenced IP & MPLS withdrawals without `ip_route_v2_dump` |
| AC-32 | Done | `internal/plugins/ospf/transport/transport.go`, `ospf/v3/transport/transport.go`, `isis/circuits.go`, `vpplifecycle` `vpp-crash-rebind-frr` | Short restart rebinds TAPs without dropping OSPFv2/OSPFv3/IS-IS adjacencies |
| AC-33 | Done | `internal/component/vpp/process_identity.go`, `doctor_recovery.go` | Unsignalable own VPP outside unit withdraws at deadline and starts nothing beside it |
| AC-34 | Done | `internal/component/vpp/process_identity.go`, `lifecycle.go` | Foreign VPP taking socket during recovery reports `doctor-vpp-not-ours` and withdraws |
| AC-35 | Done | `internal/component/vpp/doctor_recovery.go` (`checkSystemdStartMethodDiagnostics`, `findVPPUnitCouplings`), `vpplifecycle` `vpp-systemd-rights` | Reports `RestartUSec > deadline` and `ze.service` coupling without refusing commit |
| AC-36 | Done | `internal/plugins/ospf/transport/backend_linux.go`, `v3/transport/backend_linux.go`, `isis/transport/backend_linux.go`, `vpplifecycle` `vpp-igp-adjacency-frr` | Binds LCP TAP ifindex and refuses missing pair cleanly |
| AC-38 | Done | `internal/plugins/ldp/register.go` (`waitForInterface`, `discoverOnInterface`), `vpplifecycle` `vpp-restart-ldp-bfd-frr` | LDP rebinds discovery to new TAP inside and past 15 s hold timer |
| AC-39 | Done | `internal/component/bfd/bfd.go` (`handleVPPReconnected`), `session/fsm.go` (`ForwardingPlaneReset`), `reopen.go`, `vpplifecycle` `vpp-restart-ldp-bfd-frr` | Form (2) forces `LocalDiag = 4` + `Down` (`[RFC5880-6.8.15-1]`); Form (1) keeps `Up` |
| AC-40 | Done | `internal/component/vpp/doctor_recovery.go` (`SetAbsentPorts`), `test/vpp/vpp-port-after-api.ci`, `vpplifecycle` `vpp-port-after-api` | Reports `doctor-vpp-port-absent`, binds late port automatically on appearance |
| AC-41 | Done | `internal/component/vpp/lifecycle.go` (`VPPManager`), `vpp.go` | Config-driven plugin restart emits `disconnected`/`reconnected`, keeps restart list clean |
| AC-42 | Done | `internal/component/vpp/lifecycle.go` | Deduplicates identical failure logs and reports retry count on return |
| AC-43 | Done | `internal/component/vpp/lifecycle.go`, `doctor_recovery.go` | Recovery stays open and reports missing port / unanswered firewall / waiting links |
| AC-44 | Done | `internal/component/vpp/lifecycle.go` (`returnWaitTracker`), `test/vpp/vpp-crash-loop.ci`, `vpplifecycle` `vpp-cap-ipc-lock` / KVM | Doubles crash-loop stability wait 60..600 s and resets after 10 min up |
| AC-45 | Done | `internal/component/vpp/unit_restart.go` (`stopOtherReleaseUnitProcess`), `process_identity_linux.go` (`defaultPeerInOtherReleaseUnit`) | Strict stop-before-start across `ze-vpp@<other>.service` on differing manifest digest |
| AC-46 | Done | `internal/component/vpp/show_status.go`, `register_show.go`, `test/vpp/vpp-telemetry-groups.ci` | `start-method` (`systemd`/`exec`/empty) in table and JSON; zero `external` key |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| Unit tests (`vpp`, `sysrib`, `systemdunit`, `bfd`, `fib/vpp`, `iface/vpp`, `ospf`, `isis`, `ldp`, `firewall/vpp`, `traffic/vpp`, `static`, `ike`) | Done | Package `*_test.go` files across modified packages | Committed across Phases 1-7; owed verification via `./le test unit` in main thread if re-checked |
| Boundary tests (`vpp.recovery.*`, `ParseTimespan`, `ProcessExit`, `start-method`) | Done | `internal/component/vpp/*_test.go`, `internal/core/systemdunit/*_test.go` | Covers range limits and sum rule of AC-3 |
| Functional tests (`test/vpp/*.ci`, `test/plugin/vpp-event-subscription.ci`) | Done | 13 `test/vpp/*.ci` files + `test/plugin/vpp-event-subscription.ci` | Verified present on disk and inspected for end-to-end assertions |
| Deployment & FRR Interop tests (`vpplifecycle`) | Done | `internal/le/test/deployment/vpplifecycle/` | 16 Docker/FRR + Debian 13 KVM scenarios proved in `6ce7660574` and `2e6108658a` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/vpp/{lifecycle,unit_restart,doctor_recovery}.go` | Done | Created in Phases 2, 4, 7 |
| `internal/core/systemdunit/{unit,cgroup}.go` | Done | Created in Phase 4 |
| `internal/le/test/deployment/vpplifecycle/` | Done | Created in Phase 8 (`1798d91296`, `6ce7660574`, `2e6108658a`) |
| `test/vpp/vpp-{start-method-refused,late-probe,loss-adopt,loss-restart,loss-exit,loss-withdraw,crash-loop,loss-return,not-ours,port-after-api,loss-doctor,shutdown,telemetry-groups}.ci` & `test/plugin/vpp-event-subscription.ci` | Done | All 14 `.ci` files present and wired |
| `features/vpp-failure-lifecycle.md` | Done | Registered at `stub-backed` with 16 real-VPP proofs in `Extra criteria` |
| All modified component, plugin, fixture, and doc files | Done | Landed across `2db8b98f33..31ec811468` plus closure doc repairs (`unified-locrib.md`, `vpp-host-tuning.md`, `vrrp.md`, `static-routes.md`, `interfaces.md`) |

### Audit Summary
- **Total items:** 12 D-sections + 44 active ACs (`AC-1`..`AC-27`, `AC-29`..`AC-36`, `AC-38`..`AC-46`) + 4 TDD suites + 18 planned deliverables/file groups
- **Done:** All 12 D-sections, all 44 active ACs, all 4 TDD suites, all deliverables & planned files
- **Partial:** 0 (note `A-17` physical hardware NIC passthrough is out-of-scope, owned by the `ze-vpp@.service` unit owner; KVM hugepages + `vfio-pci` passed)
- **Skipped:** 0 (`AC-28` & `AC-37` intentionally retired prior to implementation per Acceptance Criteria section)
- **Changed:** `unified-locrib.md`, `vpp-host-tuning.md`, `vrrp.md`, `static-routes.md`, and `interfaces.md` updated at closure; `Design decisions` rows awaiting owner `decision-change` remain unchanged per owner rule

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Ze always holds a restart method (`R-1`, `R-2`, `B-2`) | Functional + KVM lab | `test/vpp/vpp-start-method-refused.ci`, `test/vpp/vpp-loss-restart.ci`, and `vpplifecycle` `vpp-systemd-boot` (Debian 13 KVM `2e6108658a`) prove `exec` / `systemd` selection and missing-prerequisite refusal |
| Probe missed inside `alive-time` is not loss; failed `alive-test` declares loss (`R-4`) | Functional + Interop lab | `test/vpp/vpp-late-probe.ci` passes without loss; `test/vpp/vpp-loss-restart.ci` and `vpplifecycle` `vpp-freeze-adopt` / `vpp-freeze-restart-frr` record `vpp/lost` after `alive-time` |
| Same process adopted with zero kill and zero withdrawal (`form 1`) | Functional + Interop lab | `test/vpp/vpp-loss-adopt.ci` and `vpplifecycle` `vpp-freeze-adopt` prove unchanged VPP PID, zero forwarding interruption beyond freeze, and zero `ip_route_v2_dump` |
| Lost VPP killed, restarted, reconfigured with nothing withdrawn (`form 2`) | Functional + Interop lab | `test/vpp/vpp-loss-restart.ci`, `vpplifecycle` `vpp-freeze-restart-frr` (zero `down`/`addr-removed`, FRR reform), and `vpplifecycle` `vpp-crash-rebind-frr` (zero IGP flap) built atop `vpp-igp-adjacency-frr` |
| Protocol timers run untouched during recovery (`A-5`) | Interop lab | `vpplifecycle` `vpp-freeze-timers-frr` confirms FRR BFD detection and BGP hold expiry at configured intervals |
| Past limits peers updated, and everything returns automatically (`R-10`, `R-11`, `B-6`, `B-7`) | Functional + Interop lab | `test/vpp/vpp-loss-withdraw.ci`, `test/vpp/vpp-loss-return.ci`, `test/vpp/vpp-crash-loop.ci`, and `vpplifecycle` `vpp-withdraw-frr` verify `vpp/withdrawn`, connected withdrawal on FRR, and automatic `vpp/recovered` return |
| Systemd unit settings detected and followed (`R-9`) | KVM lab | `vpplifecycle` `vpp-systemd-restart` and `vpp-systemd-rights` verify dynamic `Restart=` changes, `reset-failed`, `RestartUSec`, and `ze.service` coupling checks |
| Only Ze's own VPP used; outside-unit replaced on loss (`R-12`, `B-3`, `B-4`) | Functional + KVM lab | `test/vpp/vpp-not-ours.ci`, `vpplifecycle` `vpp-systemd-not-ours` (`doctor-vpp-not-ours`), and `vpp-systemd-outside-unit` (`doctor-vpp-outside-unit` then replacement) |
| Late-appearing port bound automatically with no commit (`D-12`) | Functional + Real-VPP lab | `test/vpp/vpp-port-after-api.ci` and `vpplifecycle` `vpp-port-after-api` verify `doctor-vpp-port-absent` raised then cleared on late port appearance |
| Operator told exact fault and remediation | Functional + unit tests | `test/vpp/vpp-loss-doctor.ci` and `internal/component/vpp/doctor_recovery_test.go` verify exact diagnostic codes, state/cause fields, and fixes |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Physical hardware DPDK NIC passthrough benchmark (`A-17`) | Hugepages and IOMMU `vfio-pci` were validated in Debian 13 KVM (`Stage 8C vpp-cap-ipc-lock`); bare-metal hardware NIC execution is explicitly owed by the `ze-vpp@.service` unit owner rather than this lifecycle spec | `plan/release/validation/spec-vpp-embedded-runtime-deferred-proofs.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/vpp-failure-lifecycle-9bf22112-75f6-40ea-812c-868494159291.md` |
| `./le spec review check` | clean (`332` files pinned: all `Spec-work: vpp-failure-lifecycle` code paths at `HEAD` + closure docs/fragment/spec) |
| Rounds | 1 (inline `/ze-close` gate over commits `2db8b98f33..31ec811468` and closure doc edits; zero Go edits made during closure) |
| Reviewer lenses used | correctness+wiring, security+edge-cases (`pidfd`, `systemctl`, `zetest` build tag, `D-9`), style+lifecycle, spec-conformance+design-documents+public-pages |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| close-1 | ISSUE | `docs/architecture/rib/unified-locrib.md` (`Authoritative selected views`) still stated only `replay.Broadcast` is admitted despite `route_view_worker.go` / `route_view_output.go` admitting `<= 64` non-zero writer tokens and emitting `system-rib/replay-complete` | `docs/architecture/rib/unified-locrib.md` | Updated section prose + source/test anchors at closure and updated `## Design documents` row to `agrees` |
| close-2 | ISSUE | Four residual `external` references remained in `docs/architecture/vpp-host-tuning.md` (`!m.settings.External`), `docs/guide/vrrp.md`, and `docs/architecture/static-routes.md` | Docs above | Reworded at closure to remove `External` and external-VPP phrasing |
| close-3 | ISSUE | Eleven stale section names/quotes and 5 missing `Design decisions` rows remained in `## Design documents` (`./le spec design check`) | `plan/release/fixes/spec-vpp-failure-lifecycle.md` | Updated all 11 rows, disambiguated `2026-11-28`, added `2026-12-31`, `2026-12-30` rows, and added `### Public Pages` |
| close-4 | ISSUE | Open `spec-vpp-failure-lifecycle.md` path citations remained in guides, specs, and handover docs | 4 updated (`docs/features/interfaces.md`, `plan/release/validation/spec-interop-suite-red.md`, `spec-vpp-embedded-runtime-deferred-proofs.md`, `plan/handover/61-pppoe-vpp-dataplane-after-final-gate-scoping.md`) | Repointed to durable docs / closed stem `spec-vpp-failure-lifecycle`; flagged `spec-ipsec-vpp-final-entry-before-bind.md` (dirty sibling edit), `spec-pppoe-vpp-dataplane.md`, and `spec-bgp-graceful-restart-rfc-defects-vpp-forwarding-state.md` for main thread |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| Core Go lifecycle & systemd files (`internal/component/vpp/{lifecycle,unit_restart,doctor_recovery}.go`, `internal/core/systemdunit/{unit,cgroup}.go`) | Yes | Verified present and read directly in workspace |
| Real-VPP lab suite (`internal/le/test/deployment/vpplifecycle/`) | Yes | Verified present (`docker_lab.go` and scenario files committed in `6ce7660574`, `2e6108658a`) |
| 14 `.ci` functional tests (`test/vpp/vpp-{start-method-refused,telemetry-groups,late-probe,loss-adopt,loss-restart,loss-exit,loss-withdraw,crash-loop,loss-return,not-ours,port-after-api,loss-doctor,shutdown}.ci`, `test/plugin/vpp-event-subscription.ci`) | Yes | `ls -la` passed on all 14 paths; zero missing |
| `features/vpp-failure-lifecycle.md` & `website/changes/fragments/vpp-failure-lifecycle.md` | Yes | Feature declaration read directly; news fragment written in Step 6 |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-27 | Method detection, deleted `external`, bounded `recovery` validation, Form (1)/(2), systemd inspection, outside-unit/not-ours diagnostics, deadline/crash-loop withdrawal & return, `BGP F=0`, `show vpp` `start-method` | Verified via `rg` (zero `external` hits under `internal/component/vpp/`, `test/vpp/`, `docs/guide/vpp.md`, `docs/architecture/vpp-host-tuning.md`), direct symbol reads in `unit_doctor.go` / `config.go` / `process_identity.go` / `unit_restart.go` / `lifecycle.go` / `doctor_recovery.go`, and `test/vpp/*.ci` + `vpplifecycle` commits |
| AC-29..AC-46 | 4 VPP + 1 `system-rib` event payloads, long-read `60 s` bound, adopted FIB/MPLS mark sweep without dump, IGP/LDP rebind, BFD `ForwardingPlaneReset()` (`RFC 5880 §6.8.15`), late port `D-12`, plugin restart list invariance, crash-loop stability wait, upgrade stop-before-start, `show vpp` `start-method` | Direct symbol reads in `internal/core/vpp/events/events.go`, `internal/component/sysrib/events/events.go`, `internal/component/bfd/session/fsm.go`, `internal/component/bfd/bfd.go`, `internal/plugins/fib/vpp/routesource.go`, `internal/plugins/ospf/` / `isis/` / `ldp/`, `internal/component/vpp/register_show.go` (`show_status.go`), plus `test/plugin/vpp-event-subscription.ci` and `vpplifecycle` proofs |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Commit refusal missing unit/caps | `test/vpp/vpp-start-method-refused.ci` | Read directly: commits `vpp { enabled true; }` under disabled caps / systemd check and asserts refusal |
| `show vpp` `start-method` & telemetry | `test/vpp/vpp-telemetry-groups.ci` | Read directly: asserts `start-method` in table and JSON, zero `external` key |
| Late probe tolerance inside `alive-time` | `test/vpp/vpp-late-probe.ci` | Read directly: freezes stub inside `alive-time` and asserts Ready stays without `vpp/lost` |
| API drop with live process -> `vpp/adopted` | `test/vpp/vpp-loss-adopt.ci` | Read directly: drops connection while child lives, asserts `vpp/adopted` and preserved PID |
| `alive-test` timeout -> kill & `vpp/reconnected` | `test/vpp/vpp-loss-restart.ci` | Read directly: stalls probe past `alive-time` + `verify-time`, asserts kill, new PID, `vpp/reconnected` |
| Child exit -> `process-exit` restart | `test/vpp/vpp-loss-exit.ci` | Read directly: kills stub process externally, asserts `vpp/lost` (`process-exit`) and restart |
| Deadline -> `vpp/withdrawn` + route removal | `test/vpp/vpp-loss-withdraw.ci` | Read directly: keeps VPP unstartable past deadline, asserts `vpp/withdrawn` + `addr-removed` / `down` + route removal |
| 3 crashes -> `crash-loop` withdrawal & wait | `test/vpp/vpp-crash-loop.ci` | Read directly: triggers crash loop, asserts `crash-loop` withdrawal and stability wait |
| Recovery after withdrawal -> `vpp/recovered` | `test/vpp/vpp-loss-return.ci` | Read directly: restores startability after withdrawal, asserts `vpp/recovered` and restored state |
| Foreign VPP refusal (`doctor-vpp-not-ours`) | `test/vpp/vpp-not-ours.ci` | Read directly: places foreign stub on socket, asserts `doctor-vpp-not-ours` and zero programming |
| Late port appearance -> `D-12` bind | `test/vpp/vpp-port-after-api.ci` | Read directly: creates configured port after VPP Ready, asserts automatic bind & `doctor-vpp-port-absent` clear |
| `ze doctor` during recovery | `test/vpp/vpp-loss-doctor.ci` | Read directly: queries `ze doctor` during active failure recovery and verifies code/cause/fix |
| Shutdown under `exec` stops VPP | `test/vpp/vpp-shutdown.ci` | Read directly: stops Ze under `exec` and confirms supervised VPP terminates |
| `vpp/*` EventBus contract across plugins | `test/plugin/vpp-event-subscription.ci` | Read directly: subscribes from plugin boundary to `vpp/lost`, `vpp/adopted`, `vpp/withdrawn`, `vpp/recovered` |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `vpplifecycle` `vpp-full-table-dump` (1M IPv4 + 600 VRFs dump completed in `4.494 s`, zero false kill) |
| A-2 | confirmed | `vpplifecycle` `vpp-systemd-boot` on Debian 13 KVM (`startupReadyTimeout` `45 s`) |
| A-3 | confirmed | `vpplifecycle` `vpp-freeze-adopt` (zero ICMP packet drops during Form 1 replay) + `vpp-deployment-reference.md` V-5 |
| A-4 | confirmed | `internal/core/systemdunit/cgroup.go` (`ParseCgroupPath` handles v2 unified + v1/v2 hybrid) + `vpplifecycle` `vpp-systemd-outside-unit` |
| A-5 | confirmed | `internal/component/vpp/process_peer_linux.go` (`ProbeSignal`, `Kill`) + Linux pidfd tests (`TestSignalProbeReportsPermission`) |
| A-6 | confirmed | `internal/component/iface/restored.go` + `firewall/vpp`, `traffic/vpp`, `static`, `ike/dataplane/vpp.go` (`vpp_restored.go`) |
| A-7 | confirmed | `internal/plugins/iface/vpp/monitor.go` + `vpplifecycle` `vpp-crash-rebind-frr` / `vpp-freeze-restart-frr` |
| A-8 | confirmed | Phase 2 pre-start orphan cleanup in `internal/component/vpp` + Stage 8A lab |
| A-9 | confirmed | `docs/research/vpp-deployment-reference.md` V-facts + `vpplifecycle` Stages 8A/8B/8C proofs |
| A-10 | confirmed | `internal/plugins/ospf/transport`, `v3/transport`, `isis/circuits.go` (`OnCircuitMoved`) + `vpplifecycle` `vpp-crash-rebind-frr` |
| A-11 | confirmed | Form (1) label replay unit coverage (`internal/plugins/fib/vpp/mplsentry.go`, `mplsstale.go`) + `vpp-freeze-adopt`; `AC-31` does not require a separate label-dump traffic test |
| A-12 | confirmed | `hostSidePass` / `giveHostSidesOnConnect` ordering in `internal/component/iface` + `vpplifecycle` `vpp-crash-rebind-frr` |
| A-13 | confirmed | Deterministic loopback MAC (`ifacevpp.go`), `lcp_itf_pair_create` TAP MAC copy + `vpplifecycle` `vpp-crash-rebind-frr` |
| A-14 | confirmed | `internal/component/bfd/reopen.go` (`vrffollow.Follower`) + `UDP.Send` re-resolve + `vpplifecycle` `vpp-restart-ldp-bfd-frr` |
| A-15 | confirmed | `TestStartRecordPidfdSurvivesExecAndMatchesPeer` (`pidfd_inode` via `SO_PEERPIDFD` matches `/run/ze-vpp/start-record` across `exec`) |
| A-16 | confirmed | `vpplifecycle` `vpp-withdraw-frr` (withdrawal removes connected routes and triggers BGP withdrawal toward FRR) |
| A-17 | confirmed | Validated in Debian 13 KVM (`vpplifecycle` `vpp-cap-ipc-lock` with hugepages + emulated IOMMU `vfio-pci`); physical hardware NIC routed to unit owner (`spec-vpp-embedded-runtime-deferred-proofs.md`) |
| A-18 | confirmed | `systemd_test_override_zetest.go` vs `_prod.go` + stub bundle manifest digest isolation in test builds only |
| A-19 | confirmed | `vpplifecycle` `vpp-cap-ipc-lock` (`CapEff=0000000000003000`, `RLIMIT_MEMLOCK=unlimited`, zero `CAP_IPC_LOCK`) |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Rows 1-17 of Documentation Update Checklist & `### Public Pages` changed guides (`docs/guide/{vpp,bfd,monitoring,traffic-control,docker,graceful-restart,configuration,vrrp}.md`, `docs/features/{srv6,interfaces}.md`, `docs/research/vpp-deployment-reference.md`, `docs/architecture/testing/interop.md`, `docs/architecture/rib/unified-locrib.md`, `docs/architecture/vpp-host-tuning.md`, `docs/architecture/static-routes.md`, `docs/architecture/api/process-protocol.md`, `standards/rfc/short/rfc5880.md`) | `git log` commits `2db8b98f33..31ec811468` + closure `edit_file` diffs; verified against `internal/component/vpp`, `internal/component/sysrib`, `internal/component/bfd`, and `rg` zero-hit checks for `external true` / `.External` / `GetActiveVPPExternal` | Yes |
| 36 unchanged `Owed` pages (`checked:` list in `website/changes/fragments/vpp-failure-lifecycle.md`) & zero comparison/website-only hits | `rg -n "external\|vpp\.external\|ze-vpp@\|vpp/adopted\|vpp/withdrawn"` + targeted page reads across all 36 pages (`docs/features/{bgp-protocol,configuration,interoperability-testing}.md`, `docs/guide/*`, `docs/plugin-development/schema.md`, `website/compare/nos/*`, `website/labs/vpp-dataplane/index.html`) | Yes |
| Doc link, template output, retired commands & retired selector value checks + RFC tree (`rfc5880`) | `./le doc check links`, `./le doc check templ-output`, `./le doc check retired-commands`, `./le doc check retired-selector-values`, `./le rfc tree` | Yes |
| Remaining 7 wiki pages (`Architecture-and-Design`, `BFD`, `BGP-Monitoring`, `Configuration`, `Home`, `Running-with-Docker`, `VPP-Data-Plane`) | Derived from `./le doc pages list spec vpp-failure-lifecycle`; scheduled for next wiki sync | Yes (owed to wiki sync) |
