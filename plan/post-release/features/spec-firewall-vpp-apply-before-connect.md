# Spec: firewall-vpp-apply-before-connect

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P3 |
| Subsystem | vpp |
| Release reason | Post-release by owner ruling of 2026-11-28 (voice-transcribed: "VPP is for post-release"; "we do not have the time to complete VPP before the release"; `ai/META-DECISIONS.md`, Goal and scope): the first release ships the kernel dataplane and does not present VPP as supported. It stays owed before VPP is announced as supported: at each boot, and after each VPP restart, Ze sets the VPP links up before VPP holds one firewall rule. |
| RFC gaps | - |
| Depends | `spec-vpp-nat44-pool-ownership` (closed, R-6) |
| Phase | - |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-26 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Owner decisions (2026-11-24)

| Topic | Decision |
|-------|----------|
| VPP apply before connect | Record desired state, return cleanly without waiting in `OnConfigure`, program on VPP `connected` / `reconnected`, surface pending state in `ze doctor`, and keep VPP links admin-down until firewall ACLs are programmed. |

This decision answers the design question of this spec for the firewall. Each part of it
is an acceptance criterion below:

| Part of the decision | Criterion |
|----------------------|-----------|
| Record the desired state, return without a wait | AC-6 |
| Program on `connected` and `reconnected` | AC-7 |
| Show the pending state in `ze doctor` | AC-6 |
| Keep the links down until the ACLs are programmed | AC-1 to AC-5, AC-15 to AC-18 |

## SSH during VPP startup

[Requirement 15](../../records/ruling-essential-services-hold-boot.md#ssh-while-vpp-is-pending-2026-12-13)
applies to the [hub startup sequence](../../../docs/architecture/hub-architecture.md#management-before-routing):
SSH does not wait for the firewall in VPP. The [service access
rules](spec-service-source-access-lists.md) apply from the first connection. This spec
changes nothing in the hub. A management link that VPP owns is reachable once its ACLs
are in, like every other VPP link.

## Task

An operator selects `firewall { backend vpp; }`. Two things go wrong today, both read in
the code on 2026-12-24 and neither run on a real VPP.

1. **The links are up before the rules exist.** At boot the interface component applies
   its configuration and sets each VPP link up. The firewall applies later, in another
   startup stage. Between the two, VPP forwards every packet. The same happens after each
   VPP restart: the interfaces come back first, and the guide says so ("Until the firewall
   is back, VPP forwards traffic that no rule filters"). It happens a third time at a
   commit that adds an interface and no firewall change: the new link has no ACL until the
   next firewall commit, which can be months away.
2. **An apply that meets no VPP waits, then fails.** The apply of the firewall polls up to
   5 s for the VPP connector and up to 5 s more for the connection, under the lock that
   every firewall owner needs, and then fails. Traffic control does the same.

Goal: no packet that the operator's firewall denies crosses a link that Ze sets up, from
the first moment that link is up. Two cases are outside this guarantee, and the
documentation says so. A link that is already up when Ze connects to an external VPP is
filtered from the first firewall apply on. While the firewall plugin restarts, the links
that are up stay up without rules until it has applied again. A firewall commit made while
VPP is not connected is kept and applied when VPP connects. The operator reads what is
pending and which links wait.

Three VPP backends are in scope, because the journal gave them to this spec on 2026-11-11:
the firewall, traffic control, and the static routes in named tables. Only the firewall
holds links: a packet without its rate limit or its route is no exposure.

### What was true and is done

Each row was checked in the committed tree on 2026-12-24.

| Claim of the earlier text | State |
|---------------------------|-------|
| The firewall and `vpp` wait for each other at the startup barrier | Gone. The firewall is ordered after `vpp` (13c3d6f5db, 30422ebe30) |
| At boot, the firewall meets a VPP that still connects, and the boot fails after 5 s | Gone at boot. `OnStarted` of `vpp` now returns only when VPP is ready or 45 s have passed (`vppLifecycle.replace`), and the server joins that answer before the next tier starts (`joinStartupInitialization`). The wait of the firewall is left for a VPP that is lost later |
| Static routes keep the kernel backend for the life of the daemon when VPP is late | Done. The data plane comes from the configuration, and a named-table route never falls back to the kernel (`newVPPStaticBackend`). A route that met no VPP is skipped and reported |
| The firewall is not applied again after a VPP restart | Done (`followRestoredInterfaces`), after the interfaces are back. The window before it is part 1 above |
| 255 ACLs on one interface; ARP, neighbor and unknown matches; table families; `connection-state`, `mark-set`; ports without a protocol; hidden chains; `limit-rate` | Done in 99b7e21f43, with tests in `internal/plugins/firewall/vpp/` (`TestApplyRefusesMoreACLsThanVPPCounts`, `TestVerifyNamesTheMatchVPPHasNoFieldFor`, `TestVerifyTableFamilies`, `TestTranslateRefusesAnUnknownMatch`, `limit_*_test.go`) and `test/parse/firewall-vpp-*`. AC-14 keeps what is owed on a real VPP |

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/firewall/fw-6-firewall-vpp.md`, "Startup ordering", "The order of an apply", "After a VPP restart", "NAT does not translate yet"
  → Constraint: an ACL binds to an interface that VPP holds, so the interface must exist before its ACL. Existing and up are two states: the design uses the gap between them.
  → Constraint: an apply that fails before its last step puts the previous ACLs back. A link that was up keeps them.
  → Constraint: an unchanged `snat` or `dnat` term fails at the second apply. `spec-vpp-nat44-pool-ownership` repairs it.
- [ ] `docs/architecture/config/apply-ordering.md`, "Management and routing"
  → Decision: interfaces apply first, on boot, on recovery and on a commit. This order stays.
- [ ] `docs/architecture/plugin/plugin-system.md`, "Startup phases and callbacks"
  → Constraint: a declared initializer must answer before its tier completes. This is why `vpp` is connected before the interface tier.
- [ ] `docs/architecture/static-routes.md`, "Two data planes, one resolver"
  → Constraint: a named-table route never falls back to the kernel; a route that VPP did not take is skipped and tried again.
- [ ] `docs/guide/vpp.md`, "After VPP restarts", "Plugins loaded for the firewall and tunnels"
  → Constraint: the first use of `firewall backend vpp` restarts a VPP that Ze started, so a commit meets an empty VPP as a boot does.
- [ ] `plan/records/ruling-essential-services-hold-boot.md`
  → Constraint: the firewall is an essential service. A firewall that VPP refuses at boot still fails the boot.
- [ ] `plan/post-release/features/spec-vpp-failure-lifecycle.md`, "Owed work on the reapply after a restart (2026-12-22)"
  → Decision: that spec leaves the unfiltered window to this one. It owns how Ze finds a lost VPP and restarts it.
- [ ] `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, "Rule 1a: one call changes a set and applies it"
  → Decision: a change that got no answer is applied again on a timer, every 30 s by the FlowSpec bridge. A refused one is not kept.
- [ ] `docs/research/vpp-deployment-reference.md`, "Design decisions", and the six rows of 2026-12-24 under "Facts" that name `fwprobe.sh`
  → Constraint: a VPP that kept running is adopted, so nothing of this design may end with the manager. Ze must not take a link down in its own model while a restart is recovering, and must not leave it up once it cannot recover it.

### RFC Summaries (Scope: protocol)
N-A: Scope is plugin. One requirement of RFC 4862 bears on a link that goes up late, and
has its row under Design documents.

**Key insights:** (minimal context to resume after compaction)
- Two functions in shipped code set a VPP link up: `SetAdminUp` of the interface VPP backend, and `setAdmin` of the PPPoE VPP data plane, which raises each subscriber session. Both ask the same hold.
- A link that is down is not closed for every kind of link. VPP drops the frames of an Ethernet link that is down. An IPIP tunnel that is down passes packets (measured on v26.06, A-8). GRE, WireGuard and PPPoE were not measured. No read of the admin state was found in the PPPoE input code.
- The VPP component already evaluates "does this configuration run its firewall on VPP" before VPP starts, through a predicate that the firewall backend registers. Neither the interface code nor the VPP component names the firewall.
- `ReconcileQueued` already means "the registry holds the tables, the data plane does not yet".

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/iface/vpp/ifacevpp.go` - `SetAdminUp` sends `sw_interface_set_flags` at once. `finishCreate` (`kept.go`) ends every creation of an interface: loopback, VLAN, tunnel, VXLAN, WireGuard and bond. `monitor.go`, `handleEvent`, publishes `interface/down` for each VPP event without the up flag.
- [ ] `internal/component/l2tp/pppoe/dataplane/vpp/api.go`, `factory.go`, `session.go` - the second sender (searched: `SwInterfaceSetFlags` in `internal`). `openWithOps` creates the session, closes its IPv4 and IPv6 receive gates (`setIP`, the VPP features `ip4-not-enabled` and `ip6-not-enabled`), and sets it down, because VPP sets a new session up itself. `Connect` opens the gates, and `SetAdminUp` sets the session up. The PPP control protocol runs on a Linux socket and not over the VPP session.
- [ ] `internal/component/iface/config_apply.go`, `register.go`, `restored.go` - an apply that meets no VPP is owed, and runs on `connected` or `reconnected`. `notifyDataplaneRestored` tells the followers that the interfaces are back. It runs after a reconnect (`settleVPPReconnect`) and after a commit that replaced the owed apply of a restart. It does not run after the first connection (`reconcileOnVPPConnected`).
- [ ] `internal/plugins/firewall/vpp/backend_linux.go`, `restored_linux.go` - `Apply` waits for the connector and the connection, then binds every ACL to every interface VPP lists. The follower calls `firewall.ReapplyBackend` after a restart.
- [ ] `internal/component/firewall/registry.go`, `reconcile_pass.go`, `reapply.go`, `engine.go` - `applyPass` is the one path of every apply, under `reconcileMu`. `ReconcileQueued` is the answer while a filter restore owns the firewall. `registerConfigTables` applies the tables of the configuration. `fallBack` retries a refused pass with the last accepted tables of each owner whose new tables were queued: the pass then succeeds, and `doctor-firewall-late-refusal` reports the refusal. `FlushAllTables` applies an empty set when the engine stops, and `readmitFlushedTables` gives the other owners their tables back at the next engine start.
- [ ] The readers of `ReconcileQueued`: `internal/component/firewall/answer.go`, `contribution.go`, `engine.go`, `plugins/wireguard/apply.go`; `internal/component/gtsm/gtsm.go`; `internal/plugins/anomaly/shape/rules.go`, `internal/plugins/copp/apply.go`, `internal/plugins/ddos/local/drop.go`, `internal/plugins/flowspec-firewall/apply.go`, `internal/plugins/policyroute/installer.go` and `hold_state.go` - most of their texts give a filter restore as the only reason.
- [ ] `internal/component/vpp/startup_feature.go`, `startup_lifecycle.go`, `vpp.go` - the features registered by the backends are evaluated from the candidate, with `vpp external true` too. `Install` replaces the manager when the set of plugins changes. `runWithOps` publishes the connector and the LCP settings for the life of the manager.
- [ ] `internal/component/vpp/startup_requirements.go` - `startsSameVPP` compares the `vpp` block, the plugins and their sections, with `vpp external true` too. So a commit that removes the last `limit-rate` or the firewall replaces the manager, and an external VPP process goes on under the new one.
- [ ] `internal/component/iface/config_apply.go`, `reconcileOnVPPEvent` - asks the backend whether the VPP process is another one. If so, the whole configuration is applied again. If not, and no apply is owed, only `reconcileOnReady` runs, and it sets no link up.
- [ ] `internal/component/firewall/reconcile_pass.go`, `refusedTables` - a missing answer is no refusal, so `applyOnce` then makes no fallback. But it answers "refused" for `sdk.ErrRunningConfigLost` before it looks for a missing answer. `internal/plugins/firewall/vpp/reconcile_linux.go`, `undoApply`, and `backend_linux.go`, `reconcileWithOps`, wrap a missing answer in that error in three cases ("When VPP does not answer"). `followRestoredInterfaces` calls `ReapplyBackend` once for each signal, and does not try again after an error.
- [ ] `internal/plugins/static/link.go` - a static route follows the state of a link only for a next hop through an on-demand interface.
- [ ] `internal/component/vpp/incarnation` - `Tracker` tells one VPP process from the next. It is built on `ProcessLease` of the VPP component, and imports that component.
- [ ] `internal/plugins/traffic/vpp/backend_linux.go`, `internal/component/traffic/reapply.go` - the same two waits, and `ReapplyBackend`, which applies the running configuration again.
- [ ] `internal/plugins/static/backend_vpp_linux.go`, `restored.go`, `register.go` - a named-table route that meets no VPP is skipped. `reinstallAfterVPPRestart` follows the same signal as the firewall.
- [ ] `third_party/vpp-linux-cp/src/lcp_interface.c` - a new LCP pair gives the Linux TAP the state of the VPP link: down while the link is down.

**Behavior to preserve:**
- Verify refuses a table that VPP cannot hold, before any apply.
- A firewall that VPP refuses at boot fails the boot.
- `firewall { backend kernel; }`, and a configuration with no firewall, never touch the state of a VPP link.
- An interface apply that meets no VPP stays owed.
- A link that is up and filtered stays up during a firewall commit.

**Behavior to change:**
- When a VPP link goes up.
- What an apply of the firewall or of traffic control does when VPP is not connected.
- When the followers hear that the interfaces are in VPP.
- What happens after a firewall apply that VPP did not answer, while links wait.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Features a backend registers with the VPP component | `internal/component/vpp/startup_feature.go`, `StartupFeature`, `RegisterStartupFeature`; `internal/plugins/firewall/vpp/register_startup.go`, `aclPluginRequired` | The backend says which configuration needs which VPP plugin. The VPP component evaluates it before VPP starts | Extends: a feature can also declare that links wait for it. `firewall-acl` declares it. The predicate is the one that exists |
| State the manager publishes for its lifetime | `internal/component/vpp/vpp.go`, `setActiveConnector`, `setActiveLCPSettings` | Backends read the connector and the LCP settings while the manager runs | Does not apply: the link hold outlives the manager, because an external VPP does. Each manager only says whether the hold is on |
| Identity of the VPP process | `internal/component/vpp/process_peer.go`, `ProcessLease`; `internal/component/vpp/incarnation`, `Tracker` | Tells a restarted VPP from a connection that came back | Extends: the marks and the waiting links belong to one process. The hold uses `ProcessLease` itself, because `incarnation` imports the VPP component |
| Retry of a change with no answer | `internal/plugins/flowspec-firewall/apply.go`, `retryInterval`, `waitForFirewall`, `retryRules` | The bridge applies its rules again every 30 s until the firewall answers | Extends the pattern to the worker of the firewall VPP backend, for links that wait. The bridge does not change |
| "The interfaces are back" | `internal/component/iface/restored.go`, `FollowDataplaneRestored`, `notifyDataplaneRestored` | Wakes the firewall, traffic control and static after a reconnect | Extends: the one signal now also follows the first connection, and any interface pass that left a link waiting. No second signal is added |
| Open reloads | `internal/component/iface/instance_owed.go`, `openReloads`; `register.go`, `OnConfigComplete` | Knows which reloads changed an interface and are not complete, accepted or undone | Extends: the backend hears when the first opens and the last ends, for "Links of an open commit" |
| The error of a request with no answer | `internal/plugins/iface/vpp/channels.go`, `explain`; `internal/plugins/firewall/vpp/timeout_linux.go`, `asDataplaneTimeout`; `internal/component/l2tp/pppoe/dataplane/vpp/api.go`, `exchange` | Each caller of VPP has its own error for it | Extends: the raise functions answer in one form, which the firewall backend turns into the error it has |
| Owed interface apply | `internal/component/iface/config_apply.go`, `applyOwedConfig` | Applies on the connect event a configuration that met no VPP | Does not change. The signal above follows it |
| Reapply of every owner's tables | `internal/component/firewall/reapply.go`, `ReapplyBackend` | Applies the registry again and reports a refusal | Extends: its finding names the links that stay down, and its fix no longer flushes the firewall |
| Queued tables | `internal/component/firewall/registry.go`, `ReconcileQueued`, `queueCandidate` | The registry holds the tables, and a later pass applies them. Used by a filter restore | Extends: a backend that is not connected gives the same answer |
| Fallback after a late refusal | `internal/component/firewall/reconcile_pass.go`, `fallBack`, `reportLateRefusal`, `doctor-firewall-late-refusal` | A queued set that is refused later gives way to the last accepted set of its owner, and the finding names the tables and the reason | Extends: that pass releases the links, and the finding says which links came up with the previous firewall |
| Flush at the stop of the engine | `internal/component/firewall/registry.go`, `FlushAllTables`, `readmitFlushedTables` | Removes every table, and gives them back at the next engine start | Extends: the flush drops every mark |
| Raise of a PPPoE session | `internal/component/l2tp/pppoe/dataplane/vpp/session.go`, `SetAdminUp`, `Connect`; `api.go`, `setAdmin`, `setIP` | Sets the session up and opens its receive gates | Extends: both wait while the hold keeps the session |
| Traffic control reapply | `internal/component/traffic/reapply.go`, `ReapplyBackend` | Applies the running configuration again | Extends: it also applies the configuration recorded without VPP |
| Skipped static routes | `internal/plugins/static/restored.go`, `reinstallAfterVPPRestart` | Sends skipped and held named-table routes again on the signal | No code change: it follows the signal, so it now runs after the first connection too |
| Hold of the boot | `internal/component/firewall/register.go`, `HoldsBoot`; `internal/component/vpp/startup_lifecycle.go`, `startupReadyTimeout` | A failed firewall, or a VPP not ready in 45 s, stops the start | Does not change |

## The design

### When a link goes up

The VPP component keeps a small record, the **link hold**. The hold is on when an enabled
startup feature declares that links wait for it, and each new manager reads that again from
its configuration. What the hold knows belongs to **one VPP process** and not to a manager:
which interfaces are filtered, by VPP interface index, and which links wait. An external
VPP goes on when Ze replaces its manager, and so do its marks and its waiting links.

| Event | What the hold does |
|-------|--------------------|
| The interface backend, or a PPPoE session, asks to set a link up | Hold off, or link filtered and not of an open commit ("Links of an open commit"): the link goes up. Otherwise the link stays down and joins the waiting links. The caller gets success, and the commit or the PPP session goes on |
| The owner asks to set a link down, or closes the session | The link leaves the waiting links |
| Ze creates or deletes an interface or a session | The index loses its filtered mark, because VPP gives a freed index to a new interface |
| A firewall apply succeeds in every step | The interfaces it bound are marked, except those of an open commit when this is not the firewall apply of that commit. Then each waiting link that is marked goes up, a parent before its VLANs, because VPP refuses a VLAN that goes up under a parent that is down |
| VPP refuses to set a marked link up | The link stays down, marked and waiting. The other links go on, except the VLANs under it, which wait too. The pass still answers `ReconcileApplied`, because VPP holds the rules. `doctor-firewall-pending` names the link and the reason from VPP, and the next successful pass tries again |
| The firewall is flushed (`FlushAllTables`), at a plugin stop or restart | Every mark is dropped and none is set. A link that is up stays up. A link that asks to go up from then on waits for the next pass that may mark |
| The manager ends, or a commit replaces it | Nothing changes yet. The next connection decides, by one of the next two rows |
| The same VPP process answers again, to the same manager or to a new one | The marks and the waiting links stay |
| Another VPP process connects, or Ze cannot tell which one it is | Every mark is dropped, and no link is waiting. The interface component then applies its whole configuration and asks for each link again. A PPPoE session that waited ends, as every session does on a VPP that is not proven the same, and the subscriber dials again |
| The configuration turns the hold off, and VPP is connected | Every mark is dropped, and every waiting link is released. See "When the firewall leaves VPP" |
| The configuration turns the hold on in a VPP process that goes on | No link is marked. A link that is up stays up, and a link that asks to go up from then on waits |

The mark follows the whole apply: ACLs, rate limits and NAT. An apply that ends in an
error marks nothing.

The process lease of the VPP component (`ProcessLease`) says whether it is the same
process. The interface backend asks the hold instead of comparing on its own
(`DataplaneRestarted`), so the two can never differ: either the hold keeps its links, or
the interface component asks for all of them again.

A waiting link is a VPP index, a name, and the owner that raises it. The two owners, the
interface backend and the PPPoE data plane, each register one raise function. That function
uses the VPP connection of the moment, and not the connection on which the link was made,
because a new manager has a new connection. With no connection it raises nothing, and the
link goes on waiting.

**A raise function answers in one form for both owners**, which the VPP component defines
beside the hold: the link is up, VPP refused, VPP did not answer, or the connection is gone.
Without that, a missing answer would look like a refusal, because each owner has its own
error for it:

| Owner | No answer | Connection gone |
|-------|-----------|-----------------|
| Interface backend | `iface.ErrBackendTimeout`, which `explain` (`internal/plugins/iface/vpp/channels.go`) makes from `core.ErrReplyTimeout`. The read of the interface names before the request can end the same way | `iface.ErrBackendNotConnected`, from the same function |
| PPPoE data plane | The deadline of 5 s that `exchange` and `dump` (`internal/component/l2tp/pppoe/dataplane/vpp/api.go`) put on each request, and the one over the whole raise, which opens the gates first. A request that is not sent because this time is over counts too | The stream cannot be opened on the connection of the session, or it ends before the deadline |

The firewall backend, which calls the hold in its pass, turns "no answer" into
`firewall.ErrKernelTimeout`, as `asDataplaneTimeout` does for the apply. So the test of the
retry knows one error. When the hold is off, the interface component runs the release, and
its backend turns the same form into `iface.ErrBackendTimeout`.

A firewall apply takes a ticket from the hold before it lists the interfaces, and gives it
back with the interfaces it bound. The hold does not mark an index that was created or
deleted since that ticket. Such a link stays down, and the signal below brings the next
apply.

The hold calls the function that raises a link outside its own lock. The function of a
PPPoE session takes the lock of the session, and does nothing for a session that closed.

### Links that pass packets while they are down

VPP drops the frames of an Ethernet link that is down, and of its VLANs. The packets inside
a tunnel do not come through that check: 776 packets crossed an IPIP tunnel that was down,
and 0 with a deny ACL on it (A-8). GRE and WireGuard were not measured, and are treated the
same. A PPPoE session was not measured either: no read of the admin state was found in its
input code. So a link of these kinds that waits is also closed:

- **PPPoE session.** Its receive gates stay closed while it waits. `Connect` leaves them
  closed, and the raise opens them and sets the session up. These are the gates that the
  session has today.
- **Tunnel.** The interface backend tells the hold about a new tunnel before it gives the
  tunnel an address. The firewall backend, through its declaration on the startup feature,
  binds an ACL that denies everything. If that fails, the creation fails. Each apply keeps
  this ACL in front of the rules, in the flush and in a pass that may not mark too. The
  release takes it away and sets the tunnel up.

The ACL of the access link does not protect a PPPoE session: it sees a PPPoE frame, and no
rule of the operator matches the IP packet inside. The session needs an ACL of its own, so
it is not exempt from the hold.

VPP replaces the whole ACL list of an interface in one request, so two writers that each
read the list and write it back could undo each other. **One lock of the firewall VPP
backend package covers each such read and write**: the ACL step of a pass, the bind of the
deny ACL of a new tunnel, and its removal. The bind does not take `reconcileMu`, because
the interface component asks for it in the middle of its own pass. The holder of that lock
never calls the hold or the interface backend: links go up after it is given back. A tunnel
that is made after a pass listed the interfaces is not marked by that pass (the ticket).

### When the firewall leaves VPP

A commit can remove the firewall, or select `backend kernel`, while links wait. With an
external VPP the process goes on. The interface component finds its interfaces in place, and
asks for no link again (`reconcileOnVPPEvent`). So the hold releases them itself:

1. The new manager reads that no enabled feature holds links, so the hold is off.
2. When VPP is connected, and the interface pass and the commit are over, the interface component asks its backend to release what waits. This is the moment of the signal below. A commit that is undone before that has turned the hold on again, and nothing was released.
3. For each waiting tunnel, **the function that the firewall backend declared on the startup feature removes the deny ACL**. The backend declares it when the program starts, so it is there when the firewall plugin does not run. The same declaration binds the deny ACL.
4. Then the links go up, a parent before its VLANs. A tunnel whose deny ACL could not be removed goes on waiting.

A release that fails is reported with `doctor-firewall-pending`. When VPP gave no answer it
is tried again every 30 s, as under "When VPP does not answer". The interface component does
that here, because no firewall worker runs.

A deny ACL has a tag of its own. One can be left in an external VPP by a Ze that stopped. So
when Ze connects with the hold off, the same function deletes every deny ACL it finds by
that tag. With the hold on, the first pass that may mark deletes each one whose tunnel does
not wait.

A commit that removes only the last `limit-rate` replaces the manager too, because VPP then
needs one plugin less. The hold stays on. The links that waited because the limit made the
apply fail go on waiting, and the firewall apply of that commit marks them and sets them up.

### Which apply may mark

Other plugins write firewall tables too, and one of them can apply before the tables of
the configuration are registered. So the firewall component, and not the backend, says
when links may go up. It does so after a successful pass in which the tables of the
running configuration took part. A configuration that selects `vpp` and has no table
counts: the operator then asked for no rule. Even such a pass does not mark a link that
belongs to an open commit, unless it is the firewall apply of that commit (next section).
Four passes never mark any link:

- a pass before the engine registered its configuration. This counts for each start of the engine, and not once for the process: after a flush, the tables that other owners get back release no link
- the flush
- a pass that answered `ReconcileQueued`
- a pass in which the tables of the configuration were refused and no earlier ones were accepted, so VPP holds nothing of the configuration

The backend offers this step as an optional interface that the component calls. The
kernel backend does not have it. The step runs inside the pass, under `reconcileMu`, so no
other pass changes the ACLs between the mark and the link.

### Links of an open commit

A commit applies its interface part first and its firewall part later. In between, the
registry holds the rules of before the commit. A pass of FlowSpec, of `ddos-local`, of a
PPPoE session or of the retry can run then, and the tables of the running configuration take
part in it. It must not raise a new link under the old rules. So **a link that begins to wait
in a commit is neither marked nor raised before the first of these two**:

- the firewall apply of that commit succeeds: the pass that the firewall engine starts with the new tables of the commit. The firewall component tells the backend that it is this pass
- the commit is over: accepted, or failed and undone, with a firewall part or without one. The signal then starts a pass with the rules that are in force

Until then every other pass leaves these links alone, whatever it ends with: it marks none,
raises none, and publishes nothing about them. The wake of a PPPoE session and the retry do
not count them as waiting links.

| Link | Belongs to the open commit? |
|------|-----------------------------|
| An interface that Ze creates while the commit is open | Yes, from its creation. A pass that binds it before it asks to go up does not mark it |
| A link that was down when the commit began, and that the commit sets up | Yes, even when an earlier pass marked it. The hold remembers which links it raised and nobody set down since |
| A link that was up when the commit began, and that the commit takes down and up again, as an MTU change does | No. If it is marked it goes up at once |
| A link that waited before the commit began | No. Any pass that may mark raises it with the running rules, as before the commit |
| A PPPoE session that comes up meanwhile | No. No commit made it, and the running rules are the ones it is owed |

The interface component knows this already. It keeps the reloads that changed an interface
and are not complete (`openReloads`), and `config-complete` ends each one, for an accepted
commit and for one that was undone. It tells its backend when the first one opens and when
the last one ends, through the optional interface that also asks whether links wait, and the
backend tells the hold. If the end of a commit gets lost, its links stay down until the next
accepted commit ends it, as `openReloads` does today: closed, never open.

### When VPP refuses a queued commit later

A commit that is queued succeeds before VPP has judged it. When VPP refuses it later, the
registry goes back to the last accepted tables, which are the firewall that ran before the
commit, and that pass succeeds. **That pass marks and releases the links.** The operator
gets back the access he had, and VPP forwards nothing that the previous firewall denied.

`doctor-firewall-late-refusal`, which reports this case today, then also says which
firewall is in VPP and names the links. It stays until a commit is accepted. **Its fix says
to correct the configuration before Ze restarts.** The saved configuration still holds the
refused rules, Ze knows no earlier tables after a restart, and a firewall that VPP refuses
at boot stops the start.

| Case | Links | Finding |
|------|-------|---------|
| VPP refuses the new tables of the configuration and takes the previous ones | Released, with the previous firewall | `doctor-firewall-late-refusal`: the refused tables, the reason from VPP, the links that came up with the previous firewall. Fix: correct the configuration and commit before Ze restarts |
| VPP refuses the queued tables of another owner and takes the rest | Released: the firewall of the configuration is in | `doctor-firewall-late-refusal` for that owner, as today |
| VPP refuses the previous tables too | They stay down | `doctor-firewall-reapply`: the links that wait, the reason. Fix: correct what the error names, then commit. Today the fix is `ze request plugin restart firewall`. That flushes first, so the links that are up would lose their rules, and VPP would refuse the same rules again |
| VPP refuses the new tables, and no earlier ones were accepted | They stay down | `doctor-firewall-late-refusal`: the links that wait, the reason. Fix: correct the configuration and commit before Ze restarts |
| VPP gives no answer | They stay down until a later try succeeds, and no `interface/down` is published | `doctor-firewall-reapply`: no answer, and the next try. See "When VPP does not answer" |

The case with no earlier tables should not come from a commit. The first commit that gives VPP a table also
needs the ACL plugin, so it replaces the manager, and it is refused when VPP is not ready
within 45 s. The row says what holds if a path to it exists: closed, and reported.

### Who starts the apply

| Case | What applies the firewall |
|------|---------------------------|
| Boot | The firewall stage, as today. The links waited since the interface stage |
| A commit that changes interfaces and the firewall | The firewall apply of that commit, with the new rules. The interface part came first and left the new links waiting. A pass of another owner in between leaves them alone |
| A commit that changes interfaces only, or one that fails and is undone | The signal, when the commit is over |
| An interface that Ze makes outside a commit | The signal, after the pass that made it |
| VPP restarts, or connects for the first time after an owed apply | The signal, after the interface pass |
| A PPPoE session comes up | The hold wakes the worker of the firewall that the signal wakes too. Traffic control and static routes are not woken, because a session changes nothing for them. Sessions that come up together share one apply |
| The firewall plugin restarts | The engine start, which registers the configuration and applies it |
| VPP did not answer the last pass or the last raise, and links wait | The worker that follows the signal, every 30 s. See "When VPP does not answer" |
| A commit takes the firewall out of VPP | Nothing: the waiting links are released. See "When the firewall leaves VPP" |

The signal comes at the end of a commit and not when the link starts to wait. Otherwise
the firewall could be applied with the rules of the previous commit, and the link would be
up before the new rules. The interface component asks its backend, through an optional
interface, whether links wait. It names neither VPP nor the firewall.

### When VPP does not answer

A request that VPP leaves unanswered is no verdict on the rules, and one lost answer after a
VPP restart would keep every link down until a person acts.

`docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, "Rule 1a", has the
pattern: the FlowSpec bridge applies a change that got no answer again every 30 seconds.
The worker that follows the signal does the same:

- It tries again 30 s after a pass, or a raise, that ended with **no answer** while links wait. It does not matter who started that pass: the firewall component tells the backend how each pass ended, and that starts the wait. Links of an open commit do not count, because the end of the commit brings a pass.
- "No answer" means that **the cause of the error holds a missing answer**, wherever it stands in the error: a reply that did not come in time (`ErrKernelTimeout`), or an apply that was not confirmed (`ErrApplyUnconfirmed`). The firewall component makes this test, and it is a test of its own.
- It stops when no link waits, when a pass and its raises succeed, or when VPP refuses and no answer is missing. **A refusal is not tried again by a timer**: VPP would refuse the same rules again.
- A VPP that is not connected gets no try. The signal after the connection starts the apply. The same holds when the socket breaks during a pass or a raise. That is neither a refusal nor a missing answer. The backend tells it by the error, or because the connection is no longer the one the pass began on, and the reconnect brings the next apply.
- `doctor-firewall-reapply` then says that VPP did not answer, which links wait, and that Ze tries again every 30 s. Success clears it. **The firewall component raises it at the end of any pass that failed while links wait, whoever started that pass**, in the report that `applyPass` makes after it gave `reconcileMu` back. Today only `ReapplyBackend` raises it, so a pass of FlowSpec that got no answer would leave no finding. The owner still gets its own error.
- No `interface/down` is published for these links, because the next try can still succeed. See "What the interface monitor says".

The test before a fallback, `refusedTables`, cannot decide the retry. It answers "refused"
for every error that wraps `sdk.ErrRunningConfigLost`, before it looks for a missing answer.
The VPP backend wraps a missing answer in that error in three cases, and the retry runs in
each of them:

| Unanswered request | Where the backend wraps it | What VPP can hold |
|--------------------|----------------------------|-------------------|
| A NAT request whose failure ends the apply | `reconcileWithOps`, after `applyNATChains`, through `undoApply` | The previous ACLs and limits, and parts of the NAT |
| The removal of an ACL or a limit that the new rules replaced | `reconcileWithOps`, after `removeReplaced` | The new rules, and some of the previous objects |
| A request of the undo, whether VPP refused the request before it or left that one unanswered too | `undoApply` | Parts of both |

Two NAT failures end no apply today, so no retry sees them: `undoNAT` discards the errors of
its steps, and `cleanupNATOrphans` only logs a mapping that it could not delete. They belong
to the NAT code that `spec-vpp-nat44-pool-ownership` replaces, and that spec lands first
(R-6). This one does not change them.

When VPP refused a request and left the undo unanswered, Ze tries again once more, because
it does not know what VPP holds. An answered refusal then ends the tries.

`refusedTables` stays as it is, and so does the fallback. In these three cases the fallback
therefore still runs when queued tables wait for a verdict. When VPP takes the previous
tables, that pass succeeds: the links go up with the previous firewall, and nothing is left
to try. `doctor-firewall-late-refusal` then gives the missing answer as the reason, and does
not say that VPP refused. When no earlier tables of the configuration were accepted, that
pass may not mark, so the links stay down with no try left and are published down, as after
a refusal. No commit should lead there: see the end of "When VPP refuses a queued commit
later".

**When VPP never answers the firewall again, but still answers the probe of its connection**
(`probeVPPConnection`), the links go on waiting, the finding stays, and Ze goes on trying
every 30 s. A VPP that answers nothing at all fails that probe, so Ze drops the connection:
VPP then counts as not connected, and the next connection brings the apply. The routing protocols are not told, so their neighbors can go on sending
traffic that VPP does not forward, until the timers of those protocols end the sessions. This
spec sets no end to that. The recovery deadline and the crash-loop limit that end it belong
to `plan/post-release/features/spec-vpp-failure-lifecycle.md`, which is not built.

A start of the firewall engine that fails is not tried again: it is a failed plugin start,
as today. An interface pass that VPP leaves unanswered stays with the interface component,
which reports `doctor-iface-vpp-restore`.

### When VPP is not connected

`Apply` of the firewall backend no longer waits. With no connector, or no connection, it
answers a new error, `firewall.ErrBackendNotReady`, at once. The component treats it as it
treats a filter restore: the registry keeps the new tables, the answer is
`ReconcileQueued`, the snapshot of what the data plane holds does not change, and the
finding `doctor-firewall-pending` is raised. The signal applies the registry after VPP
connects, and success clears the finding.

Traffic control does the same with `traffic.ErrBackendNotReady` and
`doctor-traffic-pending`. It holds no link.

A connection that ends in the middle of an apply is still an error, because VPP may hold
part of the change. The links go on waiting, no timer runs, nothing is published, and the
signal after the reconnect starts the next apply.

`ReconcileQueued` then has two reasons, a filter restore and a VPP that is not connected.
The component answers which one holds, and each reader named under Current Behavior puts it
in its text. No operator reads about a restore that does not run.

### What the interface monitor says

VPP sends an interface event without the up flag when an interface is created (measured on
v26.06, A-7), and the monitor turns it into
`interface/down`. Today "up" follows at once. With the hold, "down" would stand for the
whole wait, and after a VPP restart it could withdraw routes. The design decisions of
`docs/research/vpp-deployment-reference.md` forbid that while a restart is recovering. But
once Ze has given up on a link, silence would hide that it stays down. So the monitor is
silent **while Ze itself still has a try to come that can raise the link**, and "down" is
published when it has none:

| Moment | What is published |
|--------|-------------------|
| The link waits, and its apply has not ended: the interface pass or the commit is not over, the tables are queued, the pass runs, or the pass may not mark and the one of the configuration is still to come | Nothing |
| The pass ends with no answer, or VPP leaves the raise of the link or of its parent unanswered | Nothing, however many tries fail this way. Ze tries again every 30 s, and `doctor-firewall-reapply` says so |
| The link belongs to an open commit, and a pass of another owner ends, in any way | Nothing. The firewall apply of the commit, or its end, decides |
| VPP is not connected | Nothing. The connection brings the next apply |
| The socket breaks during the pass or the raise | Nothing. The reconnect brings the next apply |
| VPP refuses the rules, and the fallback did not help: it was refused too, or it had no earlier tables of the configuration | `interface/down`, once. No timer tries again |
| The pass succeeds, and VPP refused to raise the link or its parent | `interface/down`, once. No timer tries again |
| The pass started before the link existed (the ticket) | Nothing. The next apply is on its way |
| The link goes up, at once or at a later try | `interface/up` |

The hold tells the interface backend that Ze has no further try for a link, and the backend
publishes the event. A failed start of the firewall engine counts as a refusal here, because
nothing tries it again. OSPF, IS-IS, LDP, RSVP-TE and VRRP read the event, so they stop
using the link. A static route reacts to it only when its next hop goes through an on-demand interface
(`internal/plugins/static/link.go`), and a connected route follows its address and not the
link (`internal/plugins/connected/eventbus.go`). Both are so for every backend, and stay as
they are (Known Limitations). The "down" after a refusal does not wait for
`spec-vpp-failure-lifecycle.md`, which is not built. That spec owns what Ze publishes when
VPP is lost and does not come back, or runs and never answers the firewall.

The monitor belongs to a connection, so a link can go up while no monitor listens, when a
commit has just replaced the manager. So a monitor that starts reads the state of each link
that waited before, and publishes `interface/up` for one that went up in between.

### When VPP never connects

| When | What happens |
|------|--------------|
| At boot | Unchanged: `vpp` fails after 45 s, and Ze does not start. Nothing is forwarded: Ze stopped the VPP it started. The failure handling was confirmed on 2026-12-14 |
| At a commit that first needs VPP, or a new VPP plugin | Unchanged: the commit is refused after 45 s and the previous VPP settings come back. If that needs a new VPP process, its links wait for the previous firewall |
| After VPP was lost | Ze goes on trying. `ze show doctor` shows what is pending |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door of every change | "A backend that cannot apply a config exactly refuses it at verify. It never" | agrees | Verify is unchanged. A table that VPP cannot hold is refused with VPP away too (AC-6) |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | After a VPP restart | a page this spec modifies | "The backend waits until the interface component has put the interfaces back" | agrees | The interface still comes first. It now comes down, and goes up after its ACL |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Startup ordering | a page this spec modifies | "the firewall after VPP whenever both components are selected, so VPP completes" | agrees | The order of the startup tiers stays |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Startup ordering | a page this spec modifies | "failure still refuses the VPP firewall apply; no timeout or readiness check is" | departs | The decision of 2026-11-24 says to record the desired state and to program it on the connect event. The apply answers "not ready", and the tables are queued |
| `docs/architecture/firewall/README.md` | Multi-owner table registry and ownership rules | a page this spec modifies | "`ReconcileQueued` when a filter restore owns the writer and nothing reached the kernel" | agrees | A backend that is not connected is a second reason for the same answer, and nothing reached the data plane there either. The page gains the second reason |
| `docs/architecture/firewall/README.md` | Backend abstraction, concurrency, and deadlines | a page this spec modifies | "An error of `Apply` MUST say what the dataplane holds." | agrees | The new error says that nothing was sent. A connection lost during the apply keeps today's errors |
| `docs/architecture/config/apply-ordering.md` | Management and routing | the order this design rests on | "Apply interface changes first, then SSH access and" | agrees | Interfaces stay first. Only the moment a link goes up moves |
| `docs/architecture/hub-architecture.md` | Management before routing | a page this spec modifies | "Start without waiting for VPP firewall programming." | agrees | SSH does not wait. The hub is not changed |
| `docs/architecture/hub-architecture.md` | Management before routing | a page this spec modifies | "keeps its own links down until their ACLs are installed" | departs | It holds for each link that Ze sets up, PPPoE sessions included. It does not hold for a link that is already up when Ze connects to an external VPP, nor for a link that is up while the firewall plugin restarts: taking those down would cut all traffic for an unchanged configuration. The page gets both limits |
| `standards/rfc/short/rfc4862.md` | Compliance Checklist | requirement tests in `internal/component/iface` | "[RFC4862-5.4-3] [SHOULD] Each individual unicast address SHOULD be tested for uniqueness (§5.4)" | agrees | The Linux TAP of a VPP link is down while the link waits, so the kernel tests its IPv6 addresses when both go up. No address skips the test: it starts later (A-5) |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | primary page of `internal/component/vpp` | "it warns and still starts VPP" | agrees | The hold does not decide whether VPP starts |
| `docs/research/vpp-deployment-reference.md` | Design decisions | page of the VPP lifecycle | "Ze refuses to run VPP unmanaged" | agrees | The hold works in both modes, and adds no mode |
| `docs/research/vpp-deployment-reference.md` | Design decisions | page of the VPP lifecycle | "through a systemd unit, or by starting the binary directly" | agrees | A restarted external VPP is a new process, so its links wait too |
| `docs/research/vpp-deployment-reference.md` | Design decisions | page of the VPP lifecycle | "forwarding continued, and Ze reconnects and can read the state it configured" | agrees | The marks and the waiting links belong to the process and not to the manager. After a reconnect, or a commit that replaces the manager of an external VPP, no link goes down and none is forgotten (AC-9) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | page of the VPP lifecycle | "Ze reflects it in its own model and makes sure IGP and BGP peers are updated" | agrees | The later rows narrow this one: peers are updated only when Ze cannot recover. When VPP refuses the rules or the link, no try of Ze is left, and this spec itself publishes `interface/down` (AC-20). While Ze still tries, it publishes nothing. Reporting the loss of VPP itself, and a VPP that runs and never answers the firewall, stays with `spec-vpp-failure-lifecycle.md`, which is not built |
| `docs/research/vpp-deployment-reference.md` | Design decisions | page of the VPP lifecycle | "One timer: the alive test and the loss declaration use the same time" | agrees | That time is about finding a lost VPP. The 30 s of this design is another thing: the wait before an unanswered apply is sent again to a VPP that is connected. It declares no loss |
| `docs/research/vpp-deployment-reference.md` | Design decisions | page of the VPP lifecycle | "As soon as a loss is declared, Ze makes sure the process is terminal" | agrees | The hold neither kills nor restarts VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | page of the VPP lifecycle | "(kill through the retained pidfd, exit proof) followed by a correct reconfiguration, exactly as at boot" | agrees | The firewall is part of a correct reconfiguration, and the links wait as at boot. An apply that got no answer can still succeed 30 s later, so this form can still succeed and nothing is withdrawn (AC-21). A refusal ends the reconfiguration, because the same rules would be refused again, and only then is "down" published |
| `docs/research/vpp-deployment-reference.md` | Design decisions | page of the VPP lifecycle | "Blackholing during the restart is accepted." | agrees | The wait adds the time of the firewall apply to that interval, and of every try after a missing answer. No "down" is published during it. A refusal ends it: Ze cannot recover the link by itself, and this row forbids keeping it advertised then |
| `docs/research/vpp-deployment-reference.md` | Design decisions | page of the VPP lifecycle | "Ze reads the unit's effective settings each time it acts on VPP" | agrees | The hold acts on links and never on the unit |
| `docs/research/vpp-deployment-reference.md` | Design decisions | page of the VPP lifecycle | "A second, separate limit then bounds the reconnect-and-verify attempt" | agrees | The hold does not extend that attempt: the marks of the same process stand |
| `docs/research/vpp-deployment-reference.md` | Design decisions | page of the VPP lifecycle | "adopts on the presence of data" | agrees | Adoption keeps the process, and so the marks and the links |
| `docs/research/vpp-deployment-reference.md` | Design decisions | page of the VPP lifecycle | "A recovery deadline and a crash-loop limit" | agrees | Ze takes no link down while its own tries go on, so nothing is withdrawn inside the limits. Neither limit exists yet: `spec-vpp-failure-lifecycle.md` builds them, and past either it takes the links down in Ze's model. Until then a VPP that runs and never answers the firewall leaves the links waiting with no end, and `doctor-firewall-reapply` reports it (Known Limitations). This design restarts no VPP. A refusal is no recovery in progress: no try is left that a limit could bound |
| `docs/research/vpp-deployment-reference.md` | Design decisions | page of the VPP lifecycle | "After a withdrawal Ze keeps retrying recovery with a growing backoff" | agrees | Each new process starts with no mark, and the signal applies the firewall again |
| `docs/research/vpp-deployment-reference.md` | Design decisions | page of the VPP lifecycle | "The VPP loss itself triggers no withdrawal" | agrees | The monitor publishes no "down" while Ze still has a try to come, although VPP sends an event for the creation (A-7). What publishes "down" is a refusal by VPP, and not the loss of VPP or a missing answer |
| `docs/research/vpp-deployment-reference.md` | Design decisions | page of the VPP lifecycle | "is reported, never refused or killed" | agrees | The hold does not look at which unit the process belongs to |
| `docs/research/vpp-deployment-reference.md` | Design decisions | page of the VPP lifecycle | "no installation of Ze is without it" | agrees | No package changes. The lab runs Ze's own build |
| `docs/research/vpp-deployment-reference.md` | Design decisions | page of the VPP lifecycle | "Ze starts only its own VPP, the one installed with Ze." | agrees | How VPP is found and started does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | page of the VPP lifecycle | "Every Ze patch is ported to VPP version 26" | agrees | No VPP patch is needed. The facts were read in v26.06 |
| `docs/research/vpp-deployment-reference.md` | Design decisions | page of the VPP lifecycle | "Every appliance image carries Ze's VPP" | agrees | No image changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | page of the VPP lifecycle | "nFPM stays the tool that assembles the package" | agrees | No packaging changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | page of the VPP lifecycle | "VPP is post-release." | agrees | This spec is post-release |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | anchored to the startup features | "a live VPP that Ze cannot adopt is killed and restarted" | agrees | The links of the new process wait, and so does each session made on it. PPPoE keeps its own cleanup |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | anchored to the startup features | "over the new connection of the same pidfd-proven process, and cleaned there" | agrees | The hold keeps no PPPoE owner and deletes none |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | anchored to the startup features | "A declared loss is never adopted: Ze kills the process through the retained pidfd" | agrees | A mark lives as long as the process, which is what adoption proves |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | anchored to the startup features | "enough to adopt it, and the PPPoE sessions are kept" | agrees | An adopted process keeps its marks and its waiting sessions, under a new manager too. A waiting session is raised over the new connection |
| `docs/features/interfaces.md` | Design decisions | page of the interface VPP backend | "`ze init` claims every discovered device by default" | agrees | `ze init` is not touched |
| `docs/features/interfaces.md` | Design decisions | page of the interface VPP backend | "takes only an explicit answer" | agrees | `ze init` is not touched |
| `docs/features/interfaces.md` | Design decisions | page of the interface VPP backend | "are declarative through configuration editing and `commit`" | agrees | The configuration still decides the state. The hold delays "up" and adds no command |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Rule 1a: one call changes a set and applies it | a page this spec modifies | "applies a change that got no answer again" | agrees | The worker of the firewall VPP backend does the same for links that wait, with the same 30 s. The page gains that case |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to the firewall registry | "Static policy groups hold values without per-entry expiry." | agrees | No group changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to the firewall registry | "share its learned addresses" | agrees | Dynamic groups are not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to the firewall registry | "Refresh the shared expiry of a learned address" | agrees | Dynamic groups are not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to the firewall registry | "restrict each `dynamic` address group to at most one firewall table" | agrees | Dynamic groups are not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to the firewall registry | "remaining timeouts across unrelated firewall reloads" | agrees | The kernel backend and its reloads do not change |
| `docs/architecture/address-group-owner.md` | Design decisions | anchored to the firewall component | "Replace `firewall domain-group` with an address group" | agrees | No group syntax or plugin changes |
| `docs/architecture/address-group-owner.md` | Design decisions | anchored to the firewall component | "Move the bounded change log for sourced address groups" | agrees | No history is written |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | That check runs before any apply, and stays |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "is refused at daemon start as well as at commit" | agrees | The verdict on a mismatch does not change |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | The verifier is not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | The hold follows the value `vpp` of `firewall backend`, and adds no selector |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | BGP policy is not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "next-hop rewriting through one underlying `policychain.Sets`" | agrees | BGP policy is not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "are BGP engine steps compiled into `policychain.Chain`" | agrees | BGP policy is not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "use standard last-write-wins folding" | agrees | BGP policy is not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | BGP policy is not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | BGP policy is not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "is published through one queryable implied-filter seam" | agrees | BGP policy is not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "Ze always starts. The configuration of one service never makes" | agrees | The firewall is not such a service, by the row of 2026-11-29 |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "that feature stays off, and `ze doctor` reports the mismatch with its fix" | agrees | The hold reads the configuration that the start accepted |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "hold the boot: when one fails at boot, ze does not start in service" | agrees | A firewall that VPP refuses at boot still fails the start (AC-8) |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "Each plugin registers its own implied entry" | agrees | Superseded by the row of 2026-12-14. Nothing here uses it |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "ze keeps only the management plane running" | agrees | Superseded by the row of 2026-12-14. Nothing here uses it |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "Keep existing plugin failure handling." | agrees | The boot with a VPP that never connects ends as today |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "reaches the peers without the reactor lock" | agrees | The BGP reactor is not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "choose their peers under the lock, release it, and then write" | agrees | The BGP reactor is not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "An incomplete BGP peer definition" | agrees | BGP peers are not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "retries every BGP neighbour whose effective definition requires re-establishment" | agrees | BGP peers are not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "`source-address` and `destination-address` are leaf-lists" | agrees | No firewall syntax changes |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | No route path is touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Authorization is not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "A BGP prefix-list entry may name an address group" | agrees | BGP policy is not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | BGP peers are not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "Ze never starts with a policy route" | agrees | Same direction: no traffic passes against the configuration without notice |
| `docs/architecture/core-design.md` | Design decisions | anchored to the firewall and VPP code | "A plugin that fails while it starts still stops startup as before." | agrees | `vpp` and the firewall fail the start as before |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to the interface component | "Every engine operation names the message it carries" | agrees | No engine operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to the interface component | "never drops events on queue overflow" | agrees | The hold relies on `connected` and `reconnected`, and adds no event |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to the interface component | "a plugin that only an optional dependency edge loads" | agrees | The configuration names the firewall, and `firewall backend vpp` needs `vpp`, so neither is dropped |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to the interface component | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | BGP plugins are not touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | anchored to the registrations | "With no daemon running, a command that parses a config starts each declared" | agrees | Offline validation does not change |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to a VPP lab test | "checks only the kernel capabilities it actually requires" | agrees | The proof is a VPP lab scenario, and no Docker suite |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to a VPP lab test | "End the historical 4.2 api-flow comparison" | agrees | That test is not touched |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to a VPP lab test | "Repair the scoped VPN helper startup race in spec #4." | agrees | That test is not touched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | anchored to the interface commands | "The token-position rule for operational commands stays unchanged." | agrees | No command is added |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | anchored to the interface commands | "are `bgp epe` and `bgp ls-export`" | agrees | BGP configuration is not touched |
| `docs/architecture/fleet-config.md` | Design decisions | anchored to the interface component | "installs it on the running listener at that reload" | agrees | No listener is touched |
| `docs/architecture/fleet-config.md` | Design decisions | anchored to the interface component | "Allow first provisioning and later edits from the device’s web Config tab" | agrees | Fleet editing is not touched |
| `docs/architecture/provisioning/image-server.md` | Design decisions | anchored to the interface component | "An enabled image server names the interfaces it listens on" | agrees | The image server is not touched |
| `docs/architecture/update-building.md` | Design decisions | anchored to the interface component | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | BGP messages are not touched |
| `docs/architecture/update-building.md` | Design decisions | anchored to the interface component | "is a same-session write that carries the stored sent receipt" | agrees | BGP messages are not touched |
| `docs/features/dns-resolver.md` | Design decisions | anchored to the interface component | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | DNS is not touched |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to the configuration of these components | "The short form at the edge of the tree is a screen display only." | agrees | No syntax or display changes |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to the configuration of these components | "prints its entry on the list's own line" | agrees | No syntax or display changes |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to the configuration of these components | "A validation hint whose line is the line that opens a context" | agrees | The editor is not touched |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to the configuration of these components | "A deactivated list entry never shares its key with another entry" | agrees | The parser is not touched |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to the configuration of these components | "refuses a config name the folder's store holds as a stored config" | agrees | The editor is not touched |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to the configuration of these components | "holds `password` alone" | agrees | BGP configuration is not touched |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to the configuration of these components | "an address belongs to the peer or to the group, never to both" | agrees | BGP configuration is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "store the hash of the yang we pre-compiled" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "A fresh download generates the built-in YANG cache on its first build." | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "follow shell key conventions" | agrees | The editor is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "MUST be defined by X's module" | agrees | No leaf is added, so no module gains another's setting |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | BFD configuration is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "Standardize all BFD clients on the BGP form" | agrees | The BFD syntax of static routes is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "offers adoption when it opens" | agrees | Editor sessions are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "The adoption offer is by identity (account and origin)." | agrees | Editor sessions are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "Adopting requires the `config set` permission" | agrees | Editor sessions are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "Only the sessions of the same user and the same origin are offered" | agrees | Editor sessions are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "The config editor's session verbs are verb first" | agrees | Editor sessions are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "are checked by the service itself, on the connection or datagram it receives" | agrees | Service lists do not use the firewall, so they hold while its tables wait |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "offers the same allow and deny source lists, and the firewall enforces them" | agrees | That table is one owner in the registry, and queues with the others |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "is Ze's one named list of addresses and prefixes" | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "that names an empty address group is refused at commit" | agrees | Verify is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "may stand alone in any address list and means nobody" | agrees | Verify is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "whose own address list is the literal `[ none ]` is accepted" | agrees | Verify is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "is superseded where it refuses a blocking rule naming a group" | agrees | Verify is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "Every named definition a config references by `@name` lives under `policy`" | agrees | No named definition is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "An address group names each source of its members by the form of its entries" | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "A list may name a defined empty group alongside other members." | agrees | Verify is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "Keep `address-group` with `cidr`" | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "is refused even beside usable literals or groups" | agrees | Verify is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "The longest matching prefix wins across service `allow-from` and `deny-from`." | agrees | Service lists are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "Equal-length matches on both service lists deny access." | agrees | Service lists are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "requires a confirmed commit with automatic rollback" | agrees | The check of a commit does not change. A plain commit that VPP refuses later does not lock its operator out: the previous firewall comes back and releases the links (AC-8). A commit that adds rules against his access is judged by the same check, with VPP connected or not. R-2 names what is left, where no commit is the cause |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | Nothing is pruned |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "Investigate chained set lookups and XFRM marks" | agrees | IPsec is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "An address group has at most one membership source" | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "accepts HTTP and HTTPS without a scheme warning" | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "Use the group-level `invert yes` modifier" | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "Refuse inversion on an empty placeholder or explicit `none`." | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "refuse `invert yes` on `dynamic` address groups at commit" | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "stay separate from unary `address-group`" | agrees | Superseded on 2026-12-20. No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "firewall rules match unary `policy address-group` definitions" | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "When the same YANG structure or type is needed in two places" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "Use `tcp-mss` for the fixed MSS" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "Every service that contacts a configured server states the source address" | agrees | No outside server is contacted |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "it is required where Ze initiates the connection" | agrees | No outside server is contacted |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "Ze has no built-in server." | agrees | No outside server is contacted |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "follows the source address rule of a server" | agrees | IPsec is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "Completion lists the well-known public DNS servers" | agrees | Completion is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "On a service that binds its own listeners" | agrees | No listener is touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to the YANG of these components | "startup never cuts or prunes `policy`" | agrees | Nothing is pruned |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "The pipe wins: a command path names the subject and stops" | agrees | No command or pipe is added |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "A pipe operation works on the answer of the command before it." | agrees | No command or pipe is added |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "reserve storage for its restart marker before it is needed" | agrees | BGP restart is not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "a list holding a single object renders vertically" | agrees | No rendering changes |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "are retired into `show bgp`" | agrees | BGP commands are not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "are declarative through configuration editing and `commit`; no `request interface` command" | agrees | No command raises a waiting link. The next firewall apply does |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "they change the machine's state directly, in place of the Unix commands" | agrees | These commands stay. Known Limitations names a Linux TAP that a person sets up during the wait |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "Each operational subject owns one rich, logically nested data tree." | agrees | No answer changes shape |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "are standard pipe commands across subjects" | agrees | No command or pipe is added |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "fits the terminal horizontally" | agrees | No rendering changes |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "Identity-keyed maps no longer exist" | agrees | No answer changes shape |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "Carry both fields with distinct meanings on all five commands" | agrees | BGP commands are not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "Uniform route payload shape and pipe lookup" | agrees | Route answers are not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "keys declares one default selector" | agrees | No command or pipe is added |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "names a view that command registers" | agrees | No view is added |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "A word left over after a command's declared grammar" | agrees | No grammar changes |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "The type belongs to the command's key" | agrees | No key is added |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "the value is a registered BGP address-family name only" | agrees | BGP commands are not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "Before the first release Ze owes no backward compatibility" | agrees | No command is renamed |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "A command may not register a view" | agrees | No view is added |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "A configured object whose name is the word of a child command" | agrees | No command is added |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "is an IP form and only an IP form" | agrees | BGP commands are not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "is pre-processing: it narrows the command's own data" | agrees | No command or pipe is added |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "The BGP peers are their own subject" | agrees | BGP commands are not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "answers the peer rows themselves, a list, not the overview record" | agrees | BGP commands are not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "answers the BGP summary as the summary command of the other NOSes does" | agrees | BGP commands are not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "the state cell of each peer of" | agrees | BGP commands are not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "names the configured peer in `name`, not `peer`" | agrees | BGP commands are not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | No key or heading is added |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "the default key is `name`" | agrees | BGP commands are not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "matching one remote IPv4 or IPv6 address" | agrees | BGP commands are not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "selects peers in remote AS 65001" | agrees | BGP commands are not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "`name` selects a configured name only" | agrees | BGP commands are not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the show commands of these components | "A named commit holds announcements through its own action" | agrees | BGP commands are not touched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The configuration: `interface { backend vpp; }` and `firewall { backend vpp; }`, delivered as config sections at boot and at a commit.
- The VPP events `connected` and `reconnected`, on the EventBus.

### Transformation Path
1. The VPP component evaluates the registered features on the candidate, publishes the connector, and says whether the link hold is on.
2. The interface component applies its configuration. Its VPP backend creates each interface, sets its addresses, and leaves the link waiting.
3. The firewall component merges the tables of every owner and runs the verifier. Its VPP backend writes and binds the ACLs.
4. The firewall component lets the backend mark the interfaces it bound.
5. The hold asks the interface VPP backend to set each marked waiting link up.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config to VPP component | Config sections, and the registered predicate | No |
| Interface component to its followers | The in-process follower registry of `restored.go` | No |
| Firewall backend and interface backend to the VPP component | Go calls in one process, as `GetActiveConnector` is today. The firewall and interface components run in the daemon process | No |
| VPP component to VPP | GoVPP binary API, the messages that exist today | No |

### Changed-Wire Census

**Search evidence:** searched `internal`, `pkg` and `api` for `SwInterfaceSetFlags`, `sw_interface_set_flags`, `ReconcileQueued` and `vppevents.Event`. Control: `ACLInterfaceSetACLList` was found at its known sender in `internal/plugins/firewall/vpp`. No message, event payload, configuration leaf or RPC changes its form. The moment of two existing requests changes, and the ACL messages of the firewall backend carry one more ACL for a waiting tunnel, in their existing form.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `sw_interface_set_flags` (GoVPP) | writer | `internal/plugins/iface/vpp/ifacevpp.go`, `SetAdminUp`, `SetAdminDown` | The senders for interfaces | Form preserved. The request to set a link up is sent later while the hold is on |
| `sw_interface_set_flags` (GoVPP) | writer | `internal/component/l2tp/pppoe/dataplane/vpp/api.go`, `setAdmin`, called by `SetAdminUp`, `closeNative` and `openWithOps` | The sender for PPPoE sessions | Form preserved. The request to set a session up is sent later while the hold is on |
| `feature_enable_disable` (GoVPP) | writer | `internal/component/l2tp/pppoe/dataplane/vpp/api.go`, `setIP` | The receive gates of a session | Form preserved. The gates open later while the hold is on |
| `feature_enable_disable` (GoVPP) | reader | VPP | VPP alone decodes it | Preserved |
| `sw_interface_set_flags` (GoVPP) | reader | VPP; `internal/test/cli/cmd_vpp_stub_interfaces.go` | The stub decodes it and logs it | Preserved |

### Integration Points
- `StartupFeature` (`internal/component/vpp`) - one new declaration, "links wait for this feature", with the function that binds the deny ACL of a tunnel and the one that removes it.
- `Install` and the connection of a manager (`internal/component/vpp`) - tell the hold whether it is on, and which process answers.
- `DataplaneRestarted` (`internal/plugins/iface/vpp`) - takes its answer from the hold.
- `followRestoredInterfaces` (`internal/plugins/firewall/vpp`) - gets the timer that tries again after no answer.
- `SetAdminUp`, `SetAdminDown`, `finishCreate` and the delete path (`internal/plugins/iface/vpp`) - ask and tell the hold.
- `SetAdminUp`, `Connect`, `openWithOps` and `closeNative` (`internal/component/l2tp/pppoe/dataplane/vpp`) - ask and tell the same hold.
- `handleEvent` (`internal/plugins/iface/vpp/monitor.go`) - asks the hold whether Ze still has a try to come for the link. The hold tells the backend when it has none.
- The firewall component (`reapply.go`) - gets the test "the cause holds a missing answer", beside `refusedTables`, which does not change. The report of `applyPass` raises `doctor-firewall-reapply` for each failed pass while links wait, and tells the backend how the pass ended.
- `applyMerged` (`internal/component/firewall`) - calls the optional step of the backend after a pass that may mark, and says whether it is the firewall apply of a commit (`OnConfigApply` of the engine).
- `openReloads` (`internal/component/iface`) - its first open and its last end reach the hold, through the interface backend.
- The two raise functions - answer in the form that the VPP component defines.
- `notifyDataplaneRestored` (`internal/component/iface`) - called after the first connection, and at the end of a commit or a pass that left links waiting.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Every apply stays in `applyPass`, and both functions that set a VPP link up ask the hold |
| No unintended coupling (components stay isolated) | Yes | The interface backend, the firewall backend and the PPPoE VPP data plane import the VPP component today. None imports another for the hold |
| No duplicated functionality (extends existing, does not recreate) | Yes | One signal, one reapply, one queue answer. See Existing Mechanisms |
| Zero-copy preserved where applicable (refs, not copies) | N-A | No packet or route path is touched |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | The firewall backend declares the hold in its own registration. The VPP component holds no feature name |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | The doctor codes register beside their owner (`diagnostic.Register`), as `doctor-firewall-reapply` does; `internal/core/diagnostic/codes.go` was searched and lists neither code. The VPP stub learns ACL messages, which is a decoder of one VPP message each |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | At boot VPP is connected before the interface stage and the firewall stage | Read: `vppLifecycle.Start` waits for readiness, `joinStartupInitialization` joins it, and both plugins are ordered after `vpp` | The queue and the signal still apply the firewall, and the links wait longer | Confirmed by `test/vpp/vpp-firewall-links-wait-boot.ci` (PASS in `./le test functional vpp` at `56b26eed86`) and real-VPP v26.06 `firewall-links-wait` Boot (`denied=0 permitted=85`) and Boot+SNAT (`denied=0 permitted=1534`) | confirmed |
| A-2 | VPP leaves a new interface down until it is asked: a TAP, a loopback and a VLAN. A PPPoE session is the known exception, and `openWithOps` sets it down before the client learns its session number | VPP default, and the reason `SetAdminUp` exists | A link is up before Ze can hold it | Measured with `fwprobe.sh` on VPP v26.06, 2026-12-24: a new TAP, VLAN and loopback are down. 0 of 1046 packets cross the TAP, and 0 of 2348 the VLAN under a parent that is up. VPP refuses to set a VLAN up while its parent is down. Control: packets cross when each is up. `docs/research/vpp-deployment-reference.md`, "Facts", 2026-12-24: the row on a sub-interface refused up while its parent is down, and the row on a new PPPoE session that VPP sets up | confirmed |
| A-3 | VPP accepts an ACL binding on an interface that is down, and the ACL filters from the first packet after the link goes up | `acl_interface_set_inout_acl_list` in `src/plugins/acl/acl.c` reads no link state (v26.06) | The order of the design is impossible | Measured with `fwprobe.sh` on VPP v26.06, 2026-12-24: VPP binds the ACL to the link that is down, and 0 of 1440 packets cross. After the link goes up, 1107 permitted and 0 denied packets cross. Control: 2969 packets of the denied kind cross a link without the ACL. `docs/research/vpp-deployment-reference.md`, "Facts", 2026-12-24: the row on an ACL bound to an interface that is down | confirmed |
| A-4 | Making the LCP pair does not set a VPP link up that is down, not for a moment, and leaves the Linux TAP down. Nothing in Ze sets that TAP up | `lcp_itf_pair_create` copies the state of the link to the TAP. But VPP makes the TAP up first (`src/plugins/tap/tap.c`), and `lcp_router_link_add` sets the VPP link up when Linux reports the TAP up. `lcp_router_lip_ts_check` compares the time at which VPP read that report, so a report from before the pair can count | The link is up for a moment past the hold. Then a link that gets a pair is treated as a waiting tunnel: the deny ACL is bound before the pair is made | Measured with `fwprobe.sh` on VPP v26.06, 2026-12-24, with `lcp-sync` on: ten pairs made, no link went up, not for a moment, 0 packets crossed, and every Linux TAP was down. The TAP follows a link that goes up. A TAP set up by hand in Linux sets its VPP link up (Known Limitations). AC-5 reads both states again with Ze. `docs/research/vpp-deployment-reference.md`, "Facts", 2026-12-24: the row on `lcp-sync` and the TAP of a pair | confirmed |
| A-5 | A binder in the same commit accepts an address on a link that is still down | Read: the commit waits for the event `addr-added`. `emitAddress` in `internal/plugins/iface/vpp/monitor.go` publishes it when VPP answers that it has the address, and looks at no link state. So the commit does not wait for the link. What is left is the Linux side: binding a socket to the address while the TAP is down, where IPv6 duplicate detection has not run yet | A BGP session of the same commit fails to bind, and comes up at its next try after the link is up | Confirmed on real VPP v26.06 in `firewall-links-wait` Row 8 (`56b26eed86`): commit adding `in3` + IPv4/IPv6 BGP peers succeeded while `in3` was down, and both `bgp4` (IPv4) and `bgp6` (IPv6) reached `Established` once `in3` went up | confirmed |
| A-6 | The interface part of a commit runs before the firewall part | `docs/architecture/config/apply-ordering.md`, "Management and routing" | The links wait for the signal at the end of the commit. They are never up early | Confirmed by `test/vpp/vpp-firewall-links-wait-commit.ci` (PASS at `56b26eed86`), `TestOpenCommitEndsForTheHold` (`internal/component/iface/restored_test.go`), and real-VPP v26.06 `firewall-links-wait` Row 3/Row 4 (`denied=0`, FlowSpec pass observed between interface and firewall commit parts) | confirmed |
| A-7 | VPP sends an event without the up flag when an interface is created, so the monitor must stay silent for a link that waits | `sw_interface_add_del_function` in `src/vnet/interface_api.c` (v26.06) signals each creation, and `send_sw_interface_event` sets no flag for it. The comment on `emitCreated` in `internal/plugins/iface/vpp/monitor.go` says the opposite, and phase 2 corrects it. The function stays | If no event comes, nothing would be published anyway, and the guard in the monitor is not written | Measured with `fwprobe.sh` on VPP v26.06, 2026-12-24: the creation of a loopback sends 1 event without the up flag. Control: setting it up sends one with the flag. The guard in the monitor is needed. `docs/research/vpp-deployment-reference.md`, "Facts", 2026-12-24: the row on `sw_interface_event` at a creation | confirmed |
| A-8 | A VPP tunnel that is down passes the packets it receives, and a deny ACL on it stops them | No read of the admin state was found in `src/vnet/ipip/node.c` and `src/plugins/pppoe/pppoe_decap.c` (v26.06) | If a tunnel that is down passes nothing, the deny ACL is not built. If the ACL does not stop the packets, the tunnel gets its address only when it is released, and phase 3 settles what a commit then answers | Measured with `fwprobe.sh` on VPP v26.06, 2026-12-24: 776 packets cross an IPIP tunnel that is down, and 0 with the deny ACL. Control: they cross again when it is up without the ACL. The deny ACL is needed. GRE, WireGuard and a PPPoE session were not measured: AC-18 and AC-15 test them in the lab. `docs/research/vpp-deployment-reference.md`, "Facts", 2026-12-24: the row on an IPIP tunnel that is down, and the row on the PPPoE decapsulation, which was read and not measured | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A link waits for ever, because a firewall apply keeps failing | `doctor-firewall-reapply` or `doctor-firewall-pending` | With no answer from VPP, Ze tries again every 30 s (AC-21). With a refusal the link stays closed, which is the intended direction, and `interface/down` tells the routing protocols on the link (AC-20). Both are reported with the link names and what to do. A VPP that runs and never answers the firewall keeps the links waiting, and the routing protocols are not told: `spec-vpp-failure-lifecycle.md` owns the limits that end this |
| R-2 | The operator manages the router through a VPP link. After a VPP restart, VPP refuses both the new firewall and the one that ran before, and he is locked out | No SSH over that link after a VPP restart | A refusal of the new firewall alone does not lock him out (AC-8). For the rest the guide says: use the console, or a management link outside VPP. An exception for one link would be a link without rules |
| R-3 | A lock cycle: the firewall pass sets links up, and an interface pass signals the firewall | A test that hangs | The signal only wakes a worker. The step that sets links up takes locks of the interface VPP backend and never `operationMu` or `reconcileMu`. The bind of a deny ACL runs inside an interface pass, so it takes only the ACL lock of the firewall backend, and the holder of that lock calls neither the hold nor the interface backend |
| R-4 | A link, or the deny ACL of a tunnel, stays after the operator deletes the firewall or the limit that made it fail. The risk is an external VPP: the manager is new and the process is not, so the interface component asks for no link again | A link down with no finding | The waiting links outlive the manager. With the hold off they are released, the deny ACL first. With the hold on the firewall apply of the commit raises them (AC-9). A VPP that Ze started is a new process, and its links are asked for again |
| R-5 | A deep MTU change takes a link down and up (`mtu.go`) in a Ze that just restarted beside a running VPP, before the first firewall apply | A link down for the time until that apply | Accepted: closed, and short |
| R-6 | A firewall with `snat` or `dnat` fails at its second apply today, because VPP answers that the address or the mapping exists, and the undo can remove what the first apply added. The signal after the first connection makes a second apply at every boot | `doctor-firewall-reapply` after a boot | This spec lands after `spec-vpp-nat44-pool-ownership`, whose AC-5 makes a second apply with the same NAT succeed. No code of this spec starts before that |
| R-7 | Each PPPoE session that comes up asks for a firewall apply, and many sessions make many applies | Subscriber traffic starts late while many sessions connect | One worker, and one apply for all sessions that wait when it starts. Phase 5 measures 100 sessions that connect together and records the wait |
| R-8 | An apply that fails keeps new PPPoE sessions closed. A `limit-rate` anywhere in the firewall is enough today: the backend refuses every limit when VPP has an interface of a kind it does not know, and a session is one | `doctor-firewall-reapply` names the sessions that wait | Closed, and reported. The guide says that `limit-rate` and a PPPoE server on VPP do not work together. Verify cannot refuse it, because it does not see the interfaces of VPP |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Links of a VPP router stay down, or are up without rules |
| How is it reverted? | One revert for each phase. No configuration changes |
| Who else touches this path? | `spec-vpp-failure-lifecycle.md` (restart of VPP); `spec-vpp-reply-deadline-iface-fib-static.md` (interface commits, in progress in the same files of `internal/component/iface`); `spec-finish-vpp-stub.md` (ACL messages of the stub, its AC-12); `spec-vpp-nat44-pool-ownership` (the same backend. Its late outside interface, AC-17, asks for a reapply when an interface appears: the signal of this spec already comes for each new link that waits, so this spec, which lands second, uses the one that spec added or moves its caller to this one, and leaves one); `spec-nat44-customer-napt.md` (subscriber NAT, on the same sessions) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze start` with `interface { backend vpp; }` and `firewall { backend vpp; }` | → | The link hold, `SetAdminUp`, the mark after the firewall pass | `test/vpp/vpp-firewall-links-wait-boot.ci` |
| A commit that adds an interface | → | The signal at the end of the commit, `ReapplyBackend` | `test/vpp/vpp-firewall-links-wait-commit.ci` |
| VPP restarts | → | The dropped marks, the interface pass, the signal | `test/vpp/vpp-firewall-links-wait-restart.ci` |
| A firewall commit while VPP is lost | → | `ErrBackendNotReady`, the queue, `doctor-firewall-pending` | `test/vpp/vpp-firewall-pending.ci` |
| The same, and VPP refuses the rules when it is back | → | `fallBack`, the release with the previous firewall, `doctor-firewall-late-refusal` | `test/vpp/vpp-firewall-late-refusal.ci` |
| `ze request plugin restart firewall` | → | The flush that drops the marks, the engine start | `test/vpp/vpp-firewall-links-wait-plugin-restart.ci` |
| With `vpp { external true; }`, a commit that removes the last `limit-rate`, and one that removes `firewall { backend vpp; }`, while links wait | → | `Install` with a new manager, the hold of the same process, the release, the removal of the deny ACL | `test/vpp/vpp-firewall-external-commits.ci` |
| VPP restarts and leaves one ACL request unanswered | → | The test for a missing answer, the timer of the worker, the silence of the monitor | `test/vpp/vpp-firewall-one-unanswered.ci` |
| A PPPoE session comes up | → | The hold in `SetAdminUp` and `Connect`, the wake of the firewall | `TestSessionWaitsForItsFilter`, and the PPPoE part of the lab scenario |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Boot with `interface { backend vpp; }` and `firewall { backend vpp; }`. A sender sends, before VPP starts and without a pause, packets that the rules deny and packets that they permit | The receiver gets the permitted packets once the links are up, and 0 denied packets during the whole run. VPP gets the request to set a link up only after the ACLs, limits and NAT of that link are in | Packets under Known Limitations, which VPP filters differently from the kernel also when the rules are in |
| AC-2 | A commit that turns on `vpp`, the interfaces and the firewall in a running Ze, and a commit that adds `firewall { backend vpp; }` to a running VPP that Ze started | As AC-1, with the sender on during the commit. The second one restarts VPP | Packets that cross before the second commit restarts VPP: the operator had no firewall then. None cross the new VPP process |
| AC-3 | A commit that adds an interface and changes no firewall rule | The new link goes up after its ACLs are bound, with no firewall commit. The links that were up stay up. This holds with `snat` and `dnat` in the firewall too | None: the link did not exist before the commit, and it is closed until its ACLs are bound |
| AC-4 | A commit that adds an interface and a rule that denies its traffic, where the previous rules permit it. The sender sends denied and permitted packets during the commit. Passes of other owners run between the interface part and the firewall part of the commit: a FlowSpec rule, a PPPoE session that comes up, and the retry after no answer. In a second run the commit sets up a link that was disabled. In a third one the firewall part fails and the commit is undone | The link goes up with the new rules on it. **No pass of another owner in the open commit marks it, raises it or publishes anything about it**, and the PPPoE session goes up meanwhile. After the undone commit the new link is gone, and it never went up. In the request log of VPP, the ACL that holds the denying rule is bound to the interface before the request to set it up. The receiver gets the permitted packets and 0 denied ones | None: the link did not exist before the commit, so no packet under the previous rules is owed |
| AC-5 | VPP is killed while Ze runs, with the sender on | As AC-1 for the new process. During the wait, the VPP link and its Linux TAP are both down | None: the killed process forwards nothing, and the new one starts with no link up |
| AC-6 | A firewall commit, or a table of another owner, while VPP is not connected | The apply answers at once, with no wait under the reconcile lock. The registry holds the new tables, and `show firewall ruleset` does not claim that VPP has them. `doctor-firewall-pending` says what is not in VPP, which links wait and what to do. Verify still refuses a table that VPP cannot hold | A VPP that kept running and lost only its connection keeps filtering with the previous rules. The finding says so |
| AC-7 | VPP connects after AC-6, for the first time or again | The recorded tables are applied after the interfaces, the links go up, and the finding is cleared | None: every recorded table is applied, and one that VPP refuses is AC-8 |
| AC-8 | A firewall commit is queued because VPP is not connected. VPP then connects as a new process and refuses the new tables | The previous firewall is applied, and the waiting links go up with it. The operator reaches the router over a VPP link that the previous firewall permitted, with no action. `doctor-firewall-late-refusal` names the refused tables, the reason from VPP, the links that came up with the previous firewall, and the fix: correct the configuration and commit before Ze restarts, because the saved one still holds the refused rules and a start with them fails. The next accepted commit clears it. When VPP refuses the previous firewall too, or none was accepted before, the links stay down, `interface/down` is published for each, and the finding (`doctor-firewall-reapply`, or the same late refusal) names them, the reason and the fix: correct what the error names, then commit. No finding tells the operator to restart the firewall plugin. At boot, the start fails as today | Packets that the refused rules would have denied and the previous firewall permits: the operator had that firewall until this commit, and the finding says it is the one in force. Links that were up in the same VPP process stay up with the previous rules |
| AC-9 | No firewall, `firewall { backend kernel; }`, a build without the firewall, or a commit that removes `firewall { backend vpp; }` | The links go up in the interface pass. After the removal, the links that waited go up. **The same holds with `vpp external true`, where the VPP process goes on under a new manager.** Two commits prove it, each on a VPP where an Ethernet link, its VLAN and a tunnel wait: (a) a `limit-rate` beside the tunnel makes the apply fail, and a commit removes that limit: the firewall apply of the commit marks the links and sets them up, with the remaining rules on them. (b) A commit removes `firewall { backend vpp; }`: the links go up and no deny ACL is left in VPP. In both, no operator action follows the commit, the links that were up stay up, `interface/up` is published, and the findings that named the links are cleared | Traffic with no VPP rule after the removal: the operator asked for no firewall on VPP |
| AC-10 | Before this start of the engine registered its configuration, another owner applies, or the reapply runs. Or the tables of the configuration are refused and no earlier ones were accepted | The waiting links are still down after that pass, and the next pass with the tables of the configuration sets them up | A configuration with `backend vpp` and no table releases the links after its own apply, because the operator asked for no rule |
| AC-11 | An interface is deleted, and VPP gives its index to a new one, also while a firewall apply runs. Or a waiting link is set down | The new interface waits for its own ACL, then goes up. The link that was set down stays down after the next firewall apply | None: a mark never moves from one interface to another |
| AC-12 | The first connection of a VPP process ends the interface pass | The followers hear the signal, as after a reconnect. A named-table static route that was skipped because VPP was not connected is in VPP, with no commit, and `doctor-static-route-skipped` is cleared | A route that VPP itself refuses stays skipped and reported, as after a reconnect |
| AC-13 | A traffic control commit while VPP is not connected | It answers at once, the configuration is recorded, `doctor-traffic-pending` is raised, and the signal applies it | A backend change that leaves VPP is not held by a VPP that does not answer, as today |
| AC-14 | Owed on a real VPP since 2026-12-23, for `limit-rate` as built | In a packet trace, the ACL node comes before the policer node, and the NAT node after the ACL node. A denied packet takes nothing from the rate: with the rate filled by denied packets, permitted ones still pass at the full rate. Later fragments of a limited flow, and frames with VLAN id 0 on a main interface, are held to the rate: at twice the rate, the receiver gets the rate within 10 %. A packet that misses in every classify table passes | The packets under `docs/architecture/firewall/fw-6-firewall-vpp.md`, "Packets that pass without their limit". The order of NAT and the policer has no expected value: VPP declares none, and the lab records it on that page |
| AC-15 | A subscriber opens a PPPoE session on VPP while the firewall is in, and sends denied and permitted packets from the moment PPP is up | PPP comes up at once. The session goes up, and its receive gates open, only after its own ACLs are bound, with no commit. The receiver gets the permitted packets and 0 denied ones. A session that reuses the index of a closed one waits too | None: the session did not exist before, and it is closed until its ACLs are bound |
| AC-16 | `ze request plugin restart firewall`, with the sender on. During the gap, one link that was up is untouched, and one link asks to go up | The flush drops every mark and sets no link up, and tables that other owners get back release none. The link that asked waits, and goes up after the engine applied its configuration again. The links that were up are filtered again from that apply on | Denied packets on the links that were up, between the flush and that apply: the gap that `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` states for every backend. Taking the links down would cut permitted traffic at each restart |
| AC-17 | A parent and its VLAN wait together. And VPP refuses to set one waiting link up | The parent goes up before the VLAN. The refused link stays down and the other links go up. The pass answers that the firewall is applied, `doctor-firewall-pending` names the link and the reason from VPP, `interface/down` is published for it (AC-20), and the next successful pass sets it up and clears the finding | A VLAN under the refused parent stays down with it, because VPP refuses it |
| AC-18 | A commit adds a GRE, IPIP or WireGuard interface whose far end already sends denied packets | 0 denied packets cross while the tunnel waits, during an apply of another owner in that time, and after it goes up. Permitted packets cross after it goes up | None: the tunnel did not exist before the commit |
| AC-19 | An owner of firewall tables applies while VPP is not connected, and another one while a filter restore runs | Each text that reports the queued tables names the reason that holds: VPP is not connected, or a filter restore is in progress | None: one of the two reasons always holds |
| AC-20 | An interface is created and waits, also after a VPP restart. In a second run, VPP refuses the rules and the previous ones, or refuses to raise the link. In a third one, VPP leaves the pass or the raise unanswered, several times in a row, for an interface and for a PPPoE session, and once the socket breaks during the pass | While Ze still has a try to come, no `interface/down` is published for the link, and no route is withdrawn because of it. This holds for the whole third run. In the second run `interface/down` is published once, after the refusal, and OSPF on that link reports its interface down. `interface/up` comes when the link goes up, at once or at a later try. A pass that began before the link existed publishes nothing | A link that was up and goes down publishes `interface/down` as today |
| AC-21 | VPP restarts, takes the interfaces, and leaves one request of the firewall apply unanswered. It answers every later one | The links stay down after that pass, no `interface/down` is published, and `doctor-firewall-reapply` says that VPP did not answer, which links wait, and that Ze tries again every 30 s. With no operator action the next try, 30 s after the failed one, puts the rules in, sets the links up, publishes `interface/up` and clears the finding. **The same holds, and the finding says "no answer" and not "refused", when the unanswered request is a NAT request that ends the apply, the removal of a replaced ACL or limit, or a request of the undo**, although the error then wraps `sdk.ErrRunningConfigLost`. A second run in which VPP refuses the rules shows no further try, and `interface/down` is published. A third one, in which VPP leaves the raise unanswered, once of an interface and once of a PPPoE session, sets that link up at the next try. In a fourth one VPP answers the probe of its connection and never the firewall: the tries go on, the finding stays, and no `interface/down` is published. In a fifth one the pass that got no answer is one of another owner: the finding and the next try come all the same | Routes over the links stay announced while Ze tries, so traffic for them can be lost: the page of the VPP lifecycle accepts this during a restart. The limits that end it belong to `spec-vpp-failure-lifecycle.md`. No unfiltered packet passes: the links are closed until the rules are in |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Starts the router while an attacker sends to it | boot, held link, ACL, link up | lab scenario `firewall-links-wait`, boot part |
| 2 | Adds a customer port with a commit | interface apply, end of commit, reapply, link up | `test/vpp/vpp-firewall-links-wait-commit.ci`, and the lab scenario |
| 3 | Commits a rule while VPP restarts, and asks why it is not in force | queue, finding, connect, apply | `test/vpp/vpp-firewall-pending.ci` |
| 4 | Commits a rule that VPP refuses later, over a VPP link | queue, connect, refusal, previous firewall, links up, finding | `test/vpp/vpp-firewall-late-refusal.ci` |
| 5 | Connects as a PPPoE subscriber | session made, held, ACL, gates open | lab scenario `firewall-links-wait`, PPPoE part |
| 6 | Removes the firewall, or the limit that made it fail, beside an external VPP | new manager, same process, release or apply, links up | `test/vpp/vpp-firewall-external-commits.ci`, and the external part of the lab scenario |
| 7 | Does nothing while VPP restarts and leaves one request unanswered | unanswered pass, finding, next try, links up, with no `interface/down` | `test/vpp/vpp-firewall-one-unanswered.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestLinkHoldKeepsAnUnfilteredLinkDown` | `internal/component/vpp/link_hold_test.go` | The table of events of the hold | Passed (Linux -race) |
| `TestLinkHoldForgetsAReusedIndex` | `internal/component/vpp/link_hold_test.go` | AC-11, with a create and a delete between the ticket and the mark | Passed (Linux -race) |
| `TestLinkHoldOfAnotherProcess` | `internal/component/vpp/link_hold_test.go` | Marks and waiting links end with the process, and with one that cannot be told apart. They stay when the same process connects again. `DataplaneRestarted` gives the same answer each time | Passed (Linux -race) |
| `TestLinkHoldOutlivesItsManager` | `internal/component/vpp/link_hold_test.go` | AC-9: a commit replaces the manager over the same process, with the hold on before and after, turned off, and turned on | Passed (Linux -race) |
| `TestHoldTurnedOffReleasesTheWaitingLinks` | `internal/component/iface/restored_test.go` | AC-9 (b): the release comes after the interface pass and the commit, a commit that is undone releases nothing, and a release with no answer is tried again | Passed (Linux -race) |
| `TestRaiseUsesTheConnectionOfTheMoment` | `internal/plugins/iface/vpp/link_hold_test.go`, `internal/component/l2tp/pppoe/dataplane/vpp/link_hold_test.go` | A link and a session made over one connection are raised over the next one | Passed (Linux -race) |
| `TestDenyACLGoesWithTheFirewall` | `internal/plugins/firewall/vpp/link_hold_linux_test.go` | AC-9 (b): removed with no firewall plugin running, before the raise. One left by an earlier Ze goes too. The operator's other ACLs stay | Passed (Linux -race) |
| `TestDenyACLAndAPassShareOneLock` | `internal/plugins/firewall/vpp/link_hold_linux_test.go` | A bind between the read and the write of a pass is not lost, and the reverse | Passed (Linux -race) |
| `TestReapplyTriesAgainAfterNoAnswer` | `internal/plugins/firewall/vpp/restored_linux_test.go` | AC-21, with a clock the test drives. A further try, and a finding that says "no answer", after a missing answer from: an ACL request, a raise, a NAT request, the removal of the replaced rules, and the undo, both after a refused request and after an unanswered one. The same after a pass of another owner. No further try after an answered refusal, with no waiting link, with only links of an open commit, with no connection, after a socket that broke during the pass, and after the stop of the worker | Passed (Linux -race) |
| `TestUnansweredRaiseIsAMissingAnswer` | `internal/plugins/iface/vpp/link_hold_test.go`, `internal/component/l2tp/pppoe/dataplane/vpp/link_hold_test.go`, `internal/plugins/firewall/vpp/link_hold_linux_test.go` | AC-20 and AC-21, third runs, with the real errors of both owners: a GoVPP channel that runs out its reply time, and a stream that stays silent until its deadline, at a gate and at the request to go up. Both reach the retry as `firewall.ErrKernelTimeout`. A refusal by VPP and a broken connection each keep their own form | Passed (Linux -race) |
| `TestLinksOfAnOpenCommitWait` | `internal/component/vpp/link_hold_test.go`, `internal/component/firewall/not_ready_test.go` | AC-4: each row of the table under "Links of an open commit". Between the interface part and the firewall part a pass of another owner succeeds, is refused, and gets no answer: no mark, no raise and no event for the link | Passed (Linux -race) |
| `TestOpenCommitEndsForTheHold` | `internal/component/iface/restored_test.go` | The hold hears the end of a commit that is accepted, one that is undone, and one with no firewall part, and the signal comes after it | Passed (Linux -race) |
| `TestMissingAnswerIsNotTheFallbackTest` | `internal/component/firewall/not_ready_test.go` | The two tests give their own answers for an error that wraps both `sdk.ErrRunningConfigLost` and a missing answer: `refusedTables` still says "refused", and the test of the retry says "no answer". When the fallback then succeeds, the late refusal gives the missing answer as its reason | Passed (Linux -race) |
| `TestSetAdminUpWaitsForTheFilter` | `internal/plugins/iface/vpp/link_hold_test.go` | No request leaves while the link waits; a set down cancels it | Passed (Linux -race) |
| `TestEveryCreateDropsTheMark` | `internal/plugins/iface/vpp/link_hold_test.go` | Each kind of interface Ze makes | Passed (Linux -race) |
| `TestApplyMarksOnlyWhatItBound` | `internal/plugins/firewall/vpp/link_hold_linux_test.go` | A failure in each step marks nothing | Passed (Linux -race) |
| `TestApplyWithoutVPPAnswersAtOnce` | `internal/plugins/firewall/vpp/link_hold_linux_test.go` | AC-6, no wait | Passed (Linux -race) |
| `TestNotReadyBackendQueuesTheTables` | `internal/component/firewall/not_ready_test.go` | Registry, snapshot, finding, and the undo of a queued commit | Passed (Linux -race) |
| `TestLinksWaitForTheConfiguredTables` | `internal/component/firewall/not_ready_test.go` | AC-10, each of its cases | Passed (Linux -race) |
| `TestFirstConnectionTellsTheFollowers` | `internal/component/iface/restored_test.go` | AC-12, with and without an owed apply | Passed (Linux -race) |
| `TestWaitingLinksSignalAtTheEndOfTheCommit` | `internal/component/iface/restored_test.go` | No signal while a commit is open | Passed (Linux -race) |
| `TestStaticSkippedRouteGoesInAtTheFirstConnection` | `internal/plugins/static/restored_test.go` | AC-12 for static | Passed (Linux -race) |
| `TestTrafficWithoutVPPIsRecorded` | `internal/component/traffic/reapply_test.go` | AC-13 | Passed (Linux -race) |
| `TestLateRefusalReleasesWithThePreviousFirewall` | `internal/component/firewall/not_ready_test.go` | AC-8, each row of the table under "When VPP refuses a queued commit later", with the text of the finding | Passed (Linux -race) |
| `TestFlushDropsEveryMark` | `internal/component/firewall/not_ready_test.go` | AC-16: no release by the flush, nor by a pass of another owner before the engine registered its configuration again | Passed (Linux -race) |
| `TestLinkHoldRaisesAParentFirst` | `internal/component/vpp/link_hold_test.go` | AC-17, with a refused parent, a refused VLAN and a retry | Passed (Linux -race) |
| `TestRaiseRunsOutsideTheLockOfTheHold` | `internal/component/vpp/link_hold_test.go` | R-3, with a session that closes during the raise | Passed (Linux -race) |
| `TestSessionWaitsForItsFilter` | `internal/component/l2tp/pppoe/dataplane/vpp/link_hold_test.go` | AC-15: no request to set the session up and no open gate before the mark; a closed session is not raised; a reused index waits | Passed (Linux -race) |
| `TestWaitingTunnelKeepsTheDenyACL` | `internal/plugins/firewall/vpp/link_hold_linux_test.go` | AC-18: before the first address, through a flush and a pass of another owner, and gone at the release | Passed (Linux -race) |
| `TestQueuedTextsNameTheReason` | one test in the package of each reader named under Current Behavior | AC-19 | Passed (Linux -race) |
| `TestMonitorIsSilentForAWaitingLink` | `internal/plugins/iface/vpp/link_hold_test.go` | AC-20, first and third run: each moment of the table under "What the interface monitor says" that publishes nothing, with several unanswered passes and raises in a row | Passed (Linux -race) |
| `TestLinkLeftDownIsPublishedDown` | `internal/plugins/iface/vpp/link_hold_test.go` | AC-20, second run: one "down" for a refusal and for a refused raise, also when several passes are refused, and when the refusal follows an unanswered pass. "Up" at a later pass | Passed (Linux -race) |
| `TestMonitorThatStartsReadsTheWaitingLinks` | `internal/plugins/iface/vpp/link_hold_test.go` | A link that went up while no monitor listened gets its "up" | Passed (Linux -race) |

### Boundary Tests (numeric inputs)
N-A: the change takes no numeric input. The 30 s wait is a constant.

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `vpp-firewall-links-wait-boot` | `test/vpp/vpp-firewall-links-wait-boot.ci` | Boot. In the log of the stub, each request to set a link up follows the ACL binding of the same interface | Passed (`./le test functional vpp`) |
| `vpp-firewall-links-wait-commit` | `test/vpp/vpp-firewall-links-wait-commit.ci` | AC-3 and AC-4, by the order and the content of the requests | Passed (`./le test functional vpp`) |
| `vpp-firewall-links-wait-restart` | `test/vpp/vpp-firewall-links-wait-restart.ci` | The stub is killed and started again | Passed (`./le test functional vpp`) |
| `vpp-firewall-pending` | `test/vpp/vpp-firewall-pending.ci` | The stub is gone, a commit adds a rule, the doctor shows it as pending, the stub is back and has the rule | Passed (`./le test functional vpp`) |
| `vpp-firewall-none-no-wait` | `test/vpp/vpp-firewall-none-no-wait.ci` | AC-9: with no firewall, links go up in the interface pass | Passed (`./le test functional vpp`) |
| `vpp-firewall-late-refusal` | `test/vpp/vpp-firewall-late-refusal.ci` | AC-8: the stub is gone, a commit adds a rule, the stub is back and refuses it. The links go up with the previous ACLs, and the doctor shows the refusal | Passed (`./le test functional vpp`) |
| `vpp-firewall-links-wait-plugin-restart` | `test/vpp/vpp-firewall-links-wait-plugin-restart.ci` | AC-16, by the order of the requests | Passed (`./le test functional vpp`) |
| `vpp-firewall-external-commits` | `test/vpp/vpp-firewall-external-commits.ci` | AC-9 with `vpp external true`: the stub runs through both commits. Links wait because the apply failed. The log shows the raise after each commit, and the deny ACL gone before the raise of the tunnel in (b) | Passed (`./le test functional vpp`) |
| `vpp-firewall-one-unanswered` | `test/vpp/vpp-firewall-one-unanswered.ci` | AC-20 and AC-21: the stub restarts and leaves one ACL request unanswered. A plugin that subscribes to the interface events sees no `interface/down` from the restart until the links are up. The doctor shows the finding with "no answer". Then the links go up with no command. In a second run the stub refuses the ACL request each time: the plugin sees one `interface/down`, after the refusal, and the log of the stub shows no further try | Passed (`./le test functional vpp`) |

The stub does not know the ACL messages today. Phase 1 adds the five that an apply with
filter chains sends: add or replace, delete, dump, interface list dump, and set interface
list. These are the ACL part of AC-12 of `spec-finish-vpp-stub.md`: whichever spec lands
first adds them. The stub can leave a request unanswered since commit 7550e86e0c (`--inject`,
`internal/test/cli/cmd_vpp_stub_inject.go`), and `vpp-firewall-one-unanswered` uses that.

### Proof on a real VPP

A scenario `firewall-links-wait` joins `./le test deployment vpp`, run in the lab of the
Linux server by the main thread. VPP sits between two veth links, and Ze starts VPP. The
sender numbers each packet and sends one denied and one permitted packet each millisecond.
It starts before Ze and stops after the last check. The rules hold no NAT, except in one
more run of the boot and of the third link, with a `snat` term (AC-3).

| Part | Checks |
|------|--------|
| Boot | Received denied packets: 0. Received permitted packets: more than 0, which shows that the path works |
| Commit that turns on `vpp`, the interfaces and the firewall, and commit that adds the firewall to a running VPP (AC-2) | The same, counted from the start of the new VPP process |
| Commit that adds a third link, with and without a new rule | The same on that link |
| The same commit with a new rule, while a BGP peer announces and withdraws a FlowSpec rule without a pause (AC-4) | The same on that link. The log shows at least one FlowSpec pass between the interface part and the firewall part of the commit. If it shows none, the run proves nothing and is repeated |
| VPP killed | The same after the restart, and the state of the VPP link and of its TAP during the wait |
| Commit that adds an IPIP, a GRE and a WireGuard tunnel whose far ends already send (AC-18) | Received denied packets: 0. Received permitted packets: more than 0 |
| External VPP (AC-9): VPP is started by hand and runs through both commits, with an Ethernet link, its VLAN and an IPIP tunnel that wait. Commit (a) removes the `limit-rate` that made the apply fail beside the tunnel. In a second run, commit (b) removes the firewall | The process id of VPP is the same before and after. (a) All three links go up, and the receiver gets 0 packets that the remaining rules deny. (b) All three go up, both kinds of packets arrive, and VPP lists no ACL with the tag of the deny ACL |
| Commit that adds a link and, on it, an IPv4 and an IPv6 BGP session (A-5) | The commit succeeds while the link is down, and both sessions come up after it is up |
| OSPF on a link whose firewall VPP refuses, new and previous tables (AC-20) | OSPF reports its interface down after the refusal, and not before |
| PPPoE subscriber that sends from the moment PPP is up (AC-15), then 100 sessions together (R-7) | The same on each session, and the longest time from PPP up to the first permitted packet |
| Control, once, recorded in the spec | The same run with the hold turned off in the code. Denied packets arrive. If none do, the test proves nothing and is made stricter |

### Interop Tests (Scope: protocol)
N-A: Scope is plugin, no protocol is touched.

## Subsystems changed
- `internal/component/vpp` - the link hold, and its declaration on a startup feature
- `internal/plugins/iface/vpp` - asks the hold before it sets a link up, drops marks, publishes no "down" while Ze still has a try to come for a link, and publishes it when VPP refused
- `internal/component/l2tp/pppoe/dataplane/vpp` - a session asks the hold before it goes up and before its receive gates open
- `internal/component/iface` - one signal, after the first connection too and after a pass that left links waiting; the moment of the release when the hold is off
- `internal/plugins/firewall/vpp` - no wait for VPP, the declaration, the mark, the deny ACL and its lock, the retry after no answer
- `internal/component/firewall` - the not-ready answer, the pending finding, when links may go up, the test for a missing answer
- `internal/plugins/traffic/vpp` - no wait for VPP
- `internal/component/traffic` - the recorded configuration and its finding

The readers of `ReconcileQueued` named under Current Behavior change one text each.
`internal/plugins/static` gets a test and no code. The stub (`internal/test/cli`), the
fixtures of the `.ci` tests and the lab (`internal/le/test/deployment`) get the proof.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No leaf: the operator chose the firewall, and a switch to go without it at boot would be an unsafe option |
| YANG validation constraints | N-A | No leaf |
| YANG custom validators | N-A | No leaf |
| CLI commands/flags | No | `ze show doctor` and `ze show warnings` show the findings |
| CLI grammar (keyword before value) | N-A | No command |
| Editor autocomplete | N-A | No leaf |
| Functional test for new RPC/API | N-A | No RPC. The functional tests are above |
| Pipe completeness | N-A | No command |
| Env var registration | No | The two waits are deleted, and they had no variable |
| Doctor check for runtime dependencies | No | No new dependency |
| Doctor code per problem class | Yes | `doctor-firewall-pending` and `doctor-traffic-pending`, runtime findings on the report bus. `doctor-firewall-reapply` gains the links that wait, says "no answer" with the next try apart from a refusal, also in the three cases where the error wraps `sdk.ErrRunningConfigLost`, no longer says that traffic is unfiltered when the links are down, and gets a new fix in place of `reapplyFix`: correct what the error names, then commit. `doctor-firewall-late-refusal` gains the firewall that is in VPP and its links, and its fix says "before Ze restarts". Texts under Design presentation |
| Prometheus counters/metrics | Yes | `applyResultOf` (`internal/component/firewall/metrics.go`) gets a value of its own for a queued pass, so a VPP that is away is not counted as a failed apply |
| BGP family surface (new SAFI / capability / attribute) | N-A | No family |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/vpp-firewall-backend.md`: links wait for the rules |
| 2 | Config syntax changed? | No | - |
| 3 | CLI command added/changed? | No | - |
| 4 | API/RPC added/changed? | No | - |
| 5 | Plugin added/changed? | No | No plugin or registration name changes |
| 6 | Has a user guide page? | Yes | `docs/guide/vpp.md`, `docs/guide/firewall.md`, `docs/guide/pppoe.md` |
| 7 | Wire format changed? | No | - |
| 8 | Plugin SDK/protocol changed? | No | - |
| 9 | RFC behavior implemented, changed, or newly proven? | No | - |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md`: the ACL messages of the stub, and the lab scenario |
| 11 | Affects daemon comparison? | No | VPP is not presented as supported |
| 12 | Internal architecture changed? | Yes | `docs/architecture/firewall/fw-6-firewall-vpp.md` ("Startup ordering", "After a VPP restart", and a new section on the wait), `docs/architecture/firewall/README.md` (the not-ready answer), `docs/architecture/traffic/fw-7-traffic-vpp.md`, `docs/architecture/static-routes.md` (the first connection), `docs/features/interfaces.md`, `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` (Rule 1a: the retry of the VPP backend; Rule 3: what the flush does to the marks; the late refusal), `docs/architecture/l2tp/bng-5-pppoe.md` (a session on VPP waits for its rules), `docs/architecture/hub-architecture.md` (the sentence about the links gets its two limits, and its link to this spec becomes a link to the firewall page), `docs/research/vpp-deployment-reference.md` (the declaration on a startup feature) |
| 13 | Route metadata keys added/changed? | No | - |
| 14 | Prometheus counters added/changed? | Yes | The page that lists the values of the reconcile metric, found by its name in phase 4 |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | - |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived by `./le spec citation anchors spec <this file>` at implementation |
| 17 | Existing docs show config/CLI/API examples for this area? | No | No syntax changes |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/vpp-firewall-backend.md` | The wait of the links is missing | 2 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/vpp.md` | "Until the firewall is back, VPP forwards traffic that no rule filters" and "until the next firewall commit" become wrong; the pending codes are missing. The page also says two new things. Turning `vpp` off beside an external VPP leaves its waiting links down, and `vppctl set interface state <name> up` raises one. For a waiting tunnel the page also gives the `vppctl` command that takes the deny ACL off, which phase 3 checks on v26.06. And while VPP does not answer, the links wait, Ze tries every 30 s and the routing protocols are not told: when the finding stays, restart VPP | 3 and 4 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/firewall.md`, `docs/features/interfaces.md` | A link that is down because it waits; the two cases outside the guarantee; the previous firewall after a late refusal | 2 and 4 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/pppoe.md` | On VPP, a subscriber's traffic starts when the firewall is on his session; `limit-rate` beside a PPPoE server on VPP (R-8) | 3 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none: grep -rn "backend vpp" website/use-cases/ website/faq/ website/labs/ website/guides/` returned 0 hits; `website/labs/index.html` and `website/labs/vpp-dataplane/index.html` read and verified current | - | 5 |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: VPP is not presented as supported | - | - |
| Wiki (`grep -il "vpp" ../wiki/*.md`) | The pages that follow `docs/guide/vpp.md` and `docs/guide/firewall.md` | As above | wiki sync |

## Design presentation

### What changes

With `firewall { backend vpp; }`, a VPP link goes up only when the firewall is on it. This
holds at boot, after a VPP restart, and for an interface that a commit adds. If VPP is not
connected when a firewall is committed, Ze keeps the rules, says so in `ze show doctor`, and
applies them when VPP connects.

The operator writes nothing new:

```
vpp { enabled true; }
interface { backend vpp; ethernet wan { unit 0 { ipv4 { address 192.0.2.1/24; } } } }
firewall {
  backend vpp;
  table edge { chain in { type filter; hook input; policy drop;
    term ssh { from { protocol tcp; destination-port 22; } then { accept; } } } }
}
```

How the parts fit:

```
interface component          VPP component            firewall component
  make wan, set address
  set wan up  ------------->  link hold: wan waits
  "interfaces are in" ------------------------------>  apply the rules
                              wan is filtered  <-----  ACLs bound to wan
  set wan up in VPP  <------  wan may go up
```

### Before and after

1. **Boot.** Before: `wan` is up, and VPP forwards everything until the firewall stage. After: `wan` is down until the rules are in, then it goes up. Nothing to do or to read.
2. **A commit that adds a port.** Before: the port has no firewall until the next firewall commit. After: the port goes up with the firewall on it, a moment after the commit.
3. **A firewall commit while VPP restarts.** Before: the commit waits up to 10 s and fails with `firewall-vpp: vpp not reachable`. After: the commit succeeds, and `ze show doctor` prints:

   ```
   doctor-firewall-pending: the committed firewall is not in VPP, because VPP is not
   connected. Ze applies it when VPP connects. These links stay down until then: wan, lan.
   If VPP still runs, it filters with the previous rules.
   fix: ze show diagnostic doctor-firewall-pending
   ```

   That command explains the finding and how to bring VPP back: read the VPP findings of
   `ze show doctor`, and start the VPP service when it is external. `doctor-vpp-process`
   gives its fix in the same form today.
4. **VPP refuses that commit when it is back.** Before: this could not happen, because the commit failed. After: the firewall that ran before the commit is applied, the links go up with it, and the operator keeps his SSH session's path. `ze show doctor` prints:

   ```
   doctor-firewall-late-refusal: VPP refused the firewall that was committed while it was
   not connected: table edge: <the reason from VPP>. The previous firewall is in VPP, and
   these links are up with it: wan, lan.
   fix: correct table edge in the configuration and commit before Ze restarts. The saved
   configuration still holds the refused rules, and Ze does not start with them
   ```
5. **VPP refuses the rules that ran before a restart.** Before: the traffic passes with no rule. After: `wan` and `lan` stay down, and Ze tells the routing protocols. `doctor-firewall-reapply` names the two links and the reason from VPP, with the fix: correct what the error names, then commit.
6. **A PPPoE subscriber on VPP.** Before: his session has no rules until the next firewall commit. After: PPP comes up as before, and his traffic starts when the rules are on his session.
7. **VPP restarts and does not answer one request.** Before: the traffic passes with no rule until the operator restarts the firewall plugin. After: the links stay down, `doctor-firewall-reapply` says that VPP did not answer, which links wait and that Ze tries again every 30 s, and the next try sets the links up. The routing protocols hear nothing meanwhile, as for the rest of the restart. If VPP runs and never answers the firewall, the links go on waiting and the finding stays, until the limits of `spec-vpp-failure-lifecycle.md` exist.
8. **The operator removes the firewall while links wait, beside a VPP that he runs himself.** Before: no link waited. After: the links go up a moment after the commit.

### What stays open

Two cases are outside the guarantee, before and after this design:

- **An external VPP with links that are already up** (`vpp external true`). They stay up without rules until the first firewall apply of Ze.
- **A restart of the firewall plugin.** `ze request plugin restart firewall` removes the rules and puts them back. The links that are up forward without rules in between, as on the kernel. A link that comes up in between waits.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Wait for VPP in the apply | The decision of 2026-11-24 says "without waiting". The wait also holds the lock of every firewall owner |
| Refuse the commit when VPP is not connected | The same decision says to record it. Boot would need an exception |
| Apply the firewall before the interfaces | An ACL binds to an interface that exists |
| Bind the ACLs inside `SetAdminUp`, one interface at a time | The interface apply would run a firewall pass under its own locks, with the rules of the previous commit. Limits and NAT are planned over all interfaces |
| Let the interface component read `firewall backend` | It would name another feature. The registered predicate exists |
| A setting to turn the wait off | It would be a switch that opens the router at boot |
| Take down a link that Ze finds up without a rule | A Ze restart beside a running VPP would cut all traffic for an unchanged configuration. See Known Limitations |
| Hold links for traffic control and static routes | A packet without its rate or its route is no exposure |
| Leave the links down when VPP refuses a queued commit | The commit said success, and it would lock its operator out. His decision of 2026-12-12 forbids that for a plain commit. The previous firewall is safe: it ran until then |
| Ask for a confirmed commit whenever VPP is not connected | Ze cannot know at the commit what VPP will answer, so it would ask every time. The previous firewall gives the same protection without a question |
| End the hold with its manager, and let each new manager ask again for every configured link and session | An external VPP goes on under a new manager. Asking again means a pass over every interface in the interface component and another over every session in PPPoE, and each must know which links the configuration wants up. Keeping the short list of waiting links needs neither |
| Publish `interface/down` after the first unanswered apply | The next try can still succeed, and the decisions on the VPP lifecycle forbid taking links down while a restart is recovering |
| Let `refusedTables` decide the retry | It counts a missing answer as a refusal in three cases. Changing it would change the fallback |
| Try a refused firewall again on a timer | VPP would refuse the same rules again. The fallback and the operator settle a refusal |
| Leave PPPoE sessions out of the hold | A session has no ACL until the next apply, and the ACL of the access link does not see the packets inside |
| Hold a link by its ACL alone, and set it up at once | The decision of 2026-11-24 says that links stay down. The deny ACL is kept for the links that pass packets while they are down |

### Documents departed from

`docs/architecture/firewall/fw-6-firewall-vpp.md`, "Startup ordering":

| | Text |
|-|------|
| The page says | "Connection failure still refuses the VPP firewall apply; no timeout or readiness check is relaxed." |
| The page will say | A VPP that is not connected does not refuse the apply. Ze records the tables, reports `doctor-firewall-pending`, and applies them when VPP connects. A link that has no rules yet stays down |
| Why | His decision of 2026-11-24, at the top of this spec, orders it. The page describes the code from before that decision was built |

`docs/architecture/hub-architecture.md`, "Management before routing":

| | Text |
|-|------|
| The page says | The VPP firewall "keeps its own links down until their ACLs are installed" |
| The page will say | The VPP firewall keeps each link that Ze sets up down until its ACLs are installed, PPPoE sessions included. Two cases are outside this. A link that is already up when Ze connects to an external VPP stays up, and is filtered from the first firewall apply on. While the firewall plugin restarts, the links that are up stay up without rules |
| Why | Ze would have to take down links that carry traffic, at each restart beside an external VPP and at each plugin restart, for a configuration that did not change |

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| - | None. His decision of 2026-11-24 picks the answer, the confirmation of 2026-12-14 keeps the failure handling at boot, and his decision of 2026-12-12 on a commit that locks its operator out settles the late refusal | - | - |

## Implementation Steps

`spec-vpp-nat44-pool-ownership` lands before phase 1 (R-6). The facts about VPP that the
design rests on were measured on 2026-12-24, before any code: A-2, A-3, A-4, A-7 and A-8.

1. **Phase: Wiring (MANDATORY FIRST)** -- the declaration on the startup feature, the published hold (which lets every link through), the ACL messages of the stub, and the `.ci` tests of the Wiring Test table
   - Tests: every `.ci` row of the Wiring Test table
   - Verify: they fail, because the links go up before the ACLs, the commit without VPP is refused, and nothing tries again after a request with no answer
2. **Phase: Boot** -- the hold, the interface backend, the mark, which pass may mark, the order of the release, the flush, the monitor (silent while Ze still has a try to come, "down" after a refusal), and the deny ACL of a waiting tunnel with its lock. The comment on `emitCreated` in `internal/plugins/iface/vpp/monitor.go` is corrected: VPP does send an event without the up flag when an interface is created (A-7)
   - Tests: the hold, interface backend and firewall unit tests, `vpp-firewall-links-wait-boot`, `vpp-firewall-none-no-wait`, `vpp-firewall-links-wait-plugin-restart`
   - Verify: AC-1, AC-9 with a VPP that Ze starts, AC-10, AC-11, AC-16, AC-17, AC-20
3. **Phase: One signal** -- after the first connection, at the end of a commit, and after other interface passes; the links of an open commit; the one form in which a raise answers; the release when the hold is turned off, and the hold across managers of one external VPP; the retry after no answer; then the PPPoE sessions and their wake
   - Tests: the interface, static and PPPoE unit tests, `vpp-firewall-links-wait-commit`, `vpp-firewall-links-wait-restart`, `vpp-firewall-external-commits`, `vpp-firewall-one-unanswered`
   - Verify: AC-3, AC-4, AC-5, AC-9 with an external VPP, AC-12, AC-15, AC-18, AC-20 with no answer, AC-21
4. **Phase: No wait** -- the not-ready answer of the firewall and of traffic control, the queue, the late refusal, the findings, the texts of the readers, the metric. The two waits and their constants are deleted
   - Tests: the not-ready unit tests, `vpp-firewall-pending`, `vpp-firewall-late-refusal`
   - Verify: AC-6, AC-7, AC-8, AC-13, AC-19
5. **Phase: Real VPP** -- the lab scenario with its control run, AC-2, A-5, and the runs owed by AC-14
   - Tests: `./le test deployment vpp`
   - Verify: every part of "Proof on a real VPP"

Phases 2 and 3 land together. With phase 2 alone, a link that a commit adds would wait
until the next firewall commit.

Phases 3 and 4 touch files of `internal/component/iface` that
`spec-vpp-reply-deadline-iface-fib-static.md` changes now. They start after its interface
half has landed.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | Every path that ends with a link up went through the hold. Search the senders of `sw_interface_set_flags` again |
| Direction of failure | For each error in the hold, the mark and the signal: the link stays down |
| Operator errors and doctor codes | Each finding names the links, the reason and one fix, and is cleared by the pass that repairs it |
| Rule: no layering | No wait for the connector is left in the firewall and traffic backends |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Links wait at boot, commit and restart | the `.ci` tests, and the lab scenario with 0 denied packets |
| The test can fail | the recorded control run |
| No wait is left | `grep -rn waitConnector internal/plugins` finds nothing |
| Findings | `ze show diagnostic doctor-firewall-pending` answers |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Fail closed | A crash of the firewall engine, a refused apply, a reused index and a lost event each leave a waiting link down |
| Bypass | The Linux TAP (A-4), an interface that VPP sets up itself, a link that was up before Ze |
| Early release | No pass without the tables of the running configuration marks a link, and no pass but the firewall apply of a commit marks a link of that commit while it is open |

### Failure Routing
| Failure | Route To |
|---------|----------|
| AC-5 shows a link that its LCP pair set up | Phase 2: the deny ACL is bound before the pair is made, as for a tunnel |
| The control run shows no denied packet | Fix the test before any claim |
| Compilation error | Fix in the phase that introduced it |
| Test fails on behavior mismatch | Read the source in Current Behavior again. If misunderstood, RESEARCH |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- An interface that exists and an interface that is up are two states in VPP. The rule "interfaces first, then the firewall" needs only the first one.
- The gap after a commit that adds an interface was the longest of the three, and no event ended it.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `plan/journal/plugin-startup-barrier-deadlock.md` | 2026-08-10 | firewall vpp backend waits for VPP in the config stage |
| `plan/journal/plugin-startup-barrier-deadlock.md` | 2026-11-11 | traffic vpp backend waits for VPP in the config stage |
| `plan/journal/probe-inability-read-as-absence.md` | 2026-11-11 | static picks the kernel backend once, while VPP is still starting. The code is fixed; the row closes with AC-12 |
| `plan/journal/bound-wraps-before-it-refuses.md` | 2026-10-06 | `bindAllACLs`, fixed in 99b7e21f43 |
| `plan/journal/guard-added-to-one-half-of-a-pair.md` | 2026-09-27 | VPP firewall verifier refuses ARP and ND matches nft lowers, fixed in 99b7e21f43 |
| `plan/journal/one-members-bad-input-fails-every-member.md` | 2026-12-22 | GTSM `publishFilter`: a refused GTSM filter blocks every firewall commit (fixed in `738d338f96`) |

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The hold lives in the VPP component | In the interface component, or in the firewall backend | Both backends already use the VPP component. It knows the configuration before VPP starts, and which process is connected |
| The waiting links belong to the VPP process, and not to the manager | Each new manager asks for every link again | An external VPP goes on when a commit replaces the manager. See "Alternatives set aside" |
| The function that removes the deny ACL is declared on the startup feature | The firewall plugin removes it at its stop | The plugin does not run when the firewall is gone, and its flush must keep the deny ACL of a tunnel that still waits |
| Only a pass with no answer is tried again on a timer | Every failed pass | VPP would refuse the same rules again |
| "Down" is published only when Ze has no further try of its own | After every failed pass | A restart that is still recovering must not take links down |
| The firewall component decides which pass may mark | The backend, after any success | Only the component knows whose tables were in the pass |
| The signal comes at the end of a commit | At once, when a link starts to wait | The link would go up with the previous rules |
| A link of an open commit waits for the firewall apply of that commit, or for its end | Any pass with the tables of the running configuration raises it | Another owner can apply between the interface part and the firewall part, with the previous rules |
| A queued pass is `ReconcileQueued` and no error | A new result | Owners already handle it |

## Known Limitations

Of this design:

- A link that is already up when Ze connects stays up. This happens with `vpp external true` only: the operator's own VPP set it up, or Ze restarted beside it. Ze puts the rules on it in its first firewall apply. When Ze stops, `flush-on-shutdown` removes the rules from such a VPP by default, as with the kernel.
- While the firewall plugin restarts, the links that are up have no rules, from the flush to the first apply. `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` states the same gap for the kernel.
- An interface that VPP sets up by itself does not wait: the VPP side of an LCP pair. It carries what Linux on the router sends.
- A PPPoE session that comes up starts a firewall apply, and its traffic waits for it (R-7). A `limit-rate` in the firewall makes that apply fail, so sessions on VPP stay closed beside it (R-8).
- A link that VPP refuses to set up, or whose rules VPP refuses, stays down until the next firewall apply or interface change. A timer tries again only when VPP gave no answer (AC-21).
- A VPP that answers the probe of its connection and never the firewall leaves the links waiting with no end. `doctor-firewall-reapply` stays, Ze tries every 30 s, and no `interface/down` is published, so routes over these links stay announced until the timers of the routing protocols run out. The limits that end this belong to `plan/post-release/features/spec-vpp-failure-lifecycle.md`.
- When VPP refuses and a link stays down, OSPF, IS-IS, LDP, RSVP-TE and VRRP learn it. A static route over an ordinary interface, and the connected route of the link, do not react to `interface/down` in Ze, on any backend. So a backup static route does not take over by this event alone.
- A commit that turns `vpp` itself off beside an external VPP leaves its waiting links down. Ze no longer manages that VPP, and sends it nothing. `docs/guide/vpp.md` says so, with the `vppctl` command that raises a link.
- A person who sets the Linux TAP up by hand during the wait also sets the VPP link up (measured on v26.06, A-4).
- The rules of FlowSpec and of other plugins come when their source delivers them, after the links are up.

These differences from the kernel firewall were found on 2026-12-22. They were read
in the code and on the firewall page, and not observed on a real VPP. Each one needs
a design before VPP is announced as supported:

- The chains of one direction are not combined by priority. Verify refuses a second chain that differs from the first.
- `hook input` also filters forwarded traffic, because an ACL is bound to an interface and not to the local host.
- Arriving IPv4 multicast traffic is never filtered. Other multicast traffic was not checked.
- A fragment that is not the first one matches a rule on protocol and addresses alone, whatever port, ICMP type or TCP flags the rule names.
- A packet with fewer than 8 octets after its IP header skips every rule that names a protocol.
- VPP reads the ACLs of arriving packets before NAT. The kernel translates a destination before its input and forward chains, so the same rule can see another address.
- No NAT form of this backend translates yet (`spec-vpp-nat44-pool-ownership`, found on 2026-12-24).
- One tunnel or loopback interface in VPP makes Ze refuse every limit of the configuration, and only at apply: verify does not see the interfaces. With this design, a commit that adds such an interface beside a limit succeeds, and the new link stays down with `doctor-firewall-reapply`.
- A bridge or a NAT that is turned on after an apply is found only at the next apply. Until then packets can pass without their limit.
- An undo that fails in part can leave limits bound that no rule needs, with their root classify table. The next apply looks for them in VPP. An empty root table also stays in VPP after the last limit, by design.

## RFC Documentation (Scope: protocol)
N-A: Scope is plugin.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit, and the full verification is Thomas's release check. A red CI reports gets a fix commit
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied: lint fixed rather than disabled, the focused check for the changed behavior run once with its OUTPUT PASTED, and any red named with the one-line reason it is scaffolding
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

---

## Implementation Summary

### What Was Implemented
- **Phase 1 (Wiring, `fb26af73ef`, `c76b97a09e`):** Added `LinksWait`, `BindWaitingTunnel`, and `RemoveWaitingTunnel` to `vpp.StartupFeature` (`internal/component/vpp/startup_feature.go`), published the process-scoped `LinkHold` (`internal/component/vpp/link_hold.go`, `link_hold_release.go`), implemented the 5 VPP stub ACL message handlers (`internal/test/cli/cmd_vpp_stub_acl.go`), and added all 9 `.ci` functional tests (`test/vpp/vpp-firewall-*.ci`) plus fixtures (`internal/test/fixture/vpp_fixture_firewall_wait*.go`).
- **Phase 2 (Boot & Link Hold, `01cddebd53`, `f5821eab46`, `dbad4c2c74`):** Implemented process-scoped `LinkHold` state machine with index generation tracking (`Ticket`, `Mark`, `Release`, `OnProcess`, `OnHoldOff`), parent-before-VLAN release ordering, lock-free raise callbacks, firewall backend `aclMu`-serialized `ze-hold/deny` tunnel ACL binding/removal (`internal/plugins/firewall/vpp/deny_acl_linux.go`, `link_hold_linux.go`), interface backend `SetAdminUp`/`SetAdminDown`/`finishCreate`/delete integration and `monitor.go` deferred-down suppression (`internal/plugins/iface/vpp/link_hold.go`, `monitor.go`), and firewall `MayMark`/`FlushAllTables` gating (`internal/component/firewall/reconcile_pass.go`, `registry.go`).
- **Phase 3 (One Signal, External VPP, Retry, PPPoE, `9b837bc80f`, `03a575eb31`):** Extended `notifyDataplaneRestored` (`internal/component/iface/restored.go`) to fire on first VPP connection and at end of commit / after passes leaving links waiting; wired open-commit link quarantine (`BeginCommit`/`EndCommit`), release-on-hold-off across external VPP manager replacements, `firewall.ErrKernelTimeout` normalization across interface and PPPoE raise paths (`internal/plugins/iface/vpp/link_hold.go`, `internal/component/l2tp/pppoe/dataplane/vpp/link_hold.go`), 30 s missing-answer retry worker (`internal/plugins/firewall/vpp/restored_linux.go`), PPPoE session hold on `SetAdminUp` and `Connect` (`internal/component/l2tp/pppoe/dataplane/vpp/link_hold.go`, `session.go`), and static route first-connection test (`internal/plugins/static/restored_test.go`).
- **Phase 4 (No Wait & Pending/Late-Refusal, `c6aeda4bfd`, `6a579a5189`, `da79bdd6c8`):** Deleted `waitConnector` / `waitConnected` waits from both VPP firewall and VPP traffic backends (`internal/plugins/firewall/vpp/backend_linux.go`, `internal/plugins/traffic/vpp/backend_linux.go`), introduced `ErrBackendNotReady` queueing (`ReconcileQueued` with `QueuedReason`), `doctor-firewall-pending`, `doctor-traffic-pending`, updated `doctor-firewall-reapply` and `doctor-firewall-late-refusal`, added queued reconcile metric value (`internal/component/firewall/metrics.go`), and updated all 8 `ReconcileQueued` readers to report the active reason (`AC-19`).
- **Phase 5 (Real VPP Proof & Reload Fixes, `26a4dd8aba`..`f046aa647d`):** Built `firewall-limit-rate` (AC-14) and `firewall-links-wait` (Rows 1-9 + Control) plus opt-in `firewall-links-wait-pppoe` (`internal/le/test/deployment/vppevidencefirewallwait*.go`, `vppevidencelimitrate.go`), fixed two real product bugs surfaced by real-VPP reload testing (`f33d26a2d7`, `5010d3f098`), and recorded the AC-14 packet-trace order in `docs/architecture/firewall/fw-6-firewall-vpp.md`.

### Bugs Found/Fixed
- **VPP reload ordering & backend flush (`f33d26a2d7`):** Adding or removing `firewall { backend vpp; }` on a live reload flushed the wrong backend or ran reload auto-load before the firewall plugin reloaded. Fixed in `resolveReloadBackend` (`internal/component/firewall/engine.go`) and `partitionReloadAutoLoad` (`internal/component/plugin/server/reload_dataplane_writer.go`); covered by `internal/component/plugin/server/reload_deferred_dep_test.go` (`617599e3bf`) and real-VPP AC-2 / AC-9.
- **VPP startup restart ordered after interface operations on reload (`5010d3f098`):** Adding `firewall { backend vpp; }` to a running Ze-managed VPP executed interface config before restarting VPP with `acl_plugin.so`. Fixed by registering `operationApplyVPPStartup` ahead of interface operations (`internal/component/vpp/operation.go`, `internal/component/vpp/register.go`); covered by `internal/component/vpp/operation_test.go` and real-VPP AC-2 (b) (`909->966`, `denied=0 permitted=433`).
- **Unhandled VPP stub reply marshalling (`0dee7064a5`):** VPP stub returned malformed replies for unhandled messages under fault injection; fixed in `internal/test/cli/cmd_vpp_stub.go` and covered by `internal/test/cli/cmd_vpp_stub_test.go`.
- **Reapply warning unwrapped cause (`6a579a5189`):** Unwrapped underlying error cause in `doctor-firewall-reapply` warning text; covered by `internal/component/firewall/not_ready_test.go`.

### Documentation Updates
- **Architecture & reference docs:** Updated `docs/architecture/firewall/fw-6-firewall-vpp.md` (Startup ordering, After a VPP restart, Links wait for their ACLs, AC-14 trace order, fixed anchor `recordPassReports` in `internal/component/firewall/reconcile_pass.go`), `docs/architecture/firewall/README.md`, `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` (fixed anchor `recordPassReports`), `docs/architecture/hub-architecture.md` (Management before routing), `docs/architecture/traffic/fw-7-traffic-vpp.md`, `docs/architecture/traffic/fw-7b-backend-hardening.md`, `docs/architecture/traffic/cp-survival-2-copp-port179.md`, `docs/architecture/static-routes.md`, `docs/architecture/l2tp/bng-5-pppoe.md`, `docs/architecture/gtsm.md`, `docs/architecture/core-design.md`, `docs/architecture/testing/ci-format.md`, `docs/functional-tests.md` (VPP stub ACLs + `firewall-links-wait` + `firewall-links-wait-pppoe`), and `docs/research/vpp-deployment-reference.md`.
- **`./le doc check all` result:** Zero errors in any file owned by this spec after fixing the 3 stale anchors found at closure (`recordReapplyReport` -> `recordPassReports` in `fw-6-firewall-vpp.md` and `table-ownership-and-shutdown-flush.md`; removed deleted `WaitConnected` in `docs/guide/traffic-control.md` and `features/vpp-traffic-control-backend.md`).
- **Public pages (every row of `### Public Pages`):**
  - `features/vpp-firewall-backend.md` (updated in `f5821eab46`), `features/vpp-traffic-control-backend.md` (updated in closure Commit A for AC-13).
  - `docs/guide/vpp.md`, `docs/guide/firewall.md`, `docs/features/interfaces.md`, `docs/guide/pppoe.md` (updated in `f5821eab46`, `9b837bc80f`, `c6aeda4bfd`), `docs/guide/traffic-control.md` (updated in closure Commit A for AC-13).
  - Website-only: `none: grep -rn "backend vpp" website/use-cases/ website/faq/ website/labs/ website/guides/` returned 0 hits. Fragment `website/changes/fragments/firewall-vpp-apply-before-connect.md` created with `checked: website/labs/index.html, website/labs/vpp-dataplane/index.html` (both read and verified current).
  - Comparison: `none: VPP is not presented as supported` (`website/compare/nos.md` verified).
- **Wiki pages left behind until next wiki sync:** `docs/guide/vpp.md`, `docs/guide/firewall.md`, `docs/guide/pppoe.md`, `docs/guide/traffic-control.md`, `docs/features/interfaces.md` (sandbox blocks `../wiki`; main thread verifies exact `../wiki` list via `./le doc pages list spec firewall-vpp-apply-before-connect` in owed commands).

### Deviations from Plan
- **Row 10 real-VPP PPPoE proof (`checkFWWaitPPPoE`, AC-15 & R-7) split to opt-in scenario `firewall-links-wait-pppoe` (`f046aa647d`) and homed in `plan/post-release/features/spec-pppoe-vpp-dataplane.md` (owner-approved Option A, 2026-12-26):** Today's `ze-vpp-deployment:latest` image runs VPP v26.06 (`third_party/vpp-patches-v26.06/`), while Ze's PPPoE VPP patches (`0013`, `0014`, `0025`, `0031`, `ze/0101`, `ze/0104`) live only on VPP v25.10 (`third_party/vpp-patches/`, which omits `acl_plugin.so`) until `spec-vpp-embedded-runtime` Phase 1 ports them. Unit proof of AC-15 (`TestSessionWaitsForItsFilter`, `TestRaiseUsesTheConnectionOfTheMoment`, `TestUnansweredRaiseIsAMissingAnswer`) already passes under `-race` on Linux.
- **Traffic control user doc & feature doc also updated at closure:** `docs/guide/traffic-control.md` and `features/vpp-traffic-control-backend.md` still described the deleted 5 s `WaitConnected` behavior; both were updated in Commit A to document AC-13 (`ErrBackendNotReady` + `doctor-traffic-pending`).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Adding `firewall { backend vpp; }` on a live reload ran interface operations before restarting VPP with `acl_plugin.so` and flushed the wrong backend | VPP startup restart must precede interface operations on reload, and reload auto-load must partition deferred dependents | Real-VPP `firewall-links-wait` Row 2 (AC-2 b) | Fixed in `f33d26a2d7` (`engine.go`, `reload_dataplane_writer.go`) and `5010d3f098` (`vpp/operation.go`, `vpp/register.go`) with unit tests |
| approach | Phase 3b/4a doc edits anchored `recordReapplyReport` (which had been renamed to `recordPassReports`) and missed `docs/guide/traffic-control.md` + `features/vpp-traffic-control-backend.md` for AC-13 | The symbol is `recordPassReports` in `internal/component/firewall/reconcile_pass.go`, and traffic-control user/feature docs still referenced deleted `WaitConnected` | `./le doc check all` during `/ze-close` | Fixed in Commit A across all 4 files |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Links stay down until VPP firewall ACLs are installed (boot, restart, commit) | Done | `internal/component/vpp/link_hold.go`, `internal/plugins/iface/vpp/link_hold.go`, `internal/plugins/firewall/vpp/link_hold_linux.go` | Proven by unit tests, 9 `.ci` tests, and real-VPP `firewall-links-wait` (`denied=0`) |
| PPPoE sessions on VPP wait for their ACLs before going up / opening receive gates | Partial | `internal/component/l2tp/pppoe/dataplane/vpp/link_hold.go`, `session.go` | Code + `-race` unit tests done; real-VPP Row 10 homed in `spec-pppoe-vpp-dataplane.md` (owner-approved 2026-12-26) |
| Firewall apply without VPP records desired state and answers at once (`doctor-firewall-pending`) | Done | `internal/plugins/firewall/vpp/backend_linux.go`, `internal/component/firewall/reconcile_pass.go`, `register_doctor_codes.go` | `waitConnector` deleted; `vpp-firewall-pending.ci` PASS |
| Traffic control apply without VPP records desired state and answers at once (`doctor-traffic-pending`) | Done | `internal/plugins/traffic/vpp/backend_linux.go`, `internal/component/traffic/reapply.go`, `register.go` | `waitConnector` deleted; `TestTrafficWithoutVPPIsRecorded` PASS |
| Named-table static routes skipped before VPP connects install on first connection | Done | `internal/component/iface/restored.go`, `internal/plugins/static/restored_test.go` | `TestStaticSkippedRouteGoesInAtTheFirstConnection` PASS |
| Document the two cases outside the guarantee (external VPP links already up; firewall plugin restart) | Done | `docs/architecture/hub-architecture.md`, `docs/architecture/firewall/fw-6-firewall-vpp.md`, `docs/guide/vpp.md`, `docs/guide/firewall.md` | Verified against "The page will say" |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `test/vpp/vpp-firewall-links-wait-boot.ci`, real-VPP Boot (`denied=0 permitted=85`), Boot+SNAT (`denied=0 permitted=1534`), Control (`denied=262 permitted=263`) | Passes on Linux & VPP v26.06 |
| AC-2 | Done | Real-VPP AC-2 (a) enable all `denied=0 permitted=23`, (b) add firewall restarted VPP `909->966` `denied=0 permitted=433` | Fixed by `5010d3f098` & `f33d26a2d7` |
| AC-3 | Done | `test/vpp/vpp-firewall-links-wait-commit.ci`, real-VPP Row 3 without rule change (`denied=0 permitted=540`) & Boot+SNAT (`denied=0 permitted=1534`) | Passes |
| AC-4 | Done | `TestLinksOfAnOpenCommitWait`, `test/vpp/vpp-firewall-links-wait-commit.ci`, real-VPP Row 4 (FlowSpec pass observed between commit parts, `denied=0 permitted=538`) | Passes |
| AC-5 | Done | `test/vpp/vpp-firewall-links-wait-restart.ci`, real-VPP Row 5 (`1777->1849`, TAP down during wait, `denied=0 permitted=138`) | Passes |
| AC-6 | Done | `TestApplyWithoutVPPAnswersAtOnce`, `TestNotReadyBackendQueuesTheTables`, `test/vpp/vpp-firewall-pending.ci` | Passes |
| AC-7 | Done | `TestFirstConnectionTellsTheFollowers`, `test/vpp/vpp-firewall-pending.ci` | Passes |
| AC-8 | Done | `TestLateRefusalReleasesWithThePreviousFirewall`, `TestMissingAnswerIsNotTheFallbackTest`, `test/vpp/vpp-firewall-late-refusal.ci` | Passes |
| AC-9 | Done | `TestLinkHoldOutlivesItsManager`, `TestHoldTurnedOffReleasesTheWaitingLinks`, `TestDenyACLGoesWithTheFirewall`, `test/vpp/vpp-firewall-none-no-wait.ci`, `test/vpp/vpp-firewall-external-commits.ci`, real-VPP Row 7 (PIDs `2324`/`2526` unchanged, all 3 links up, `denied=0`, no `ze-hold/deny` ACL left) | Passes |
| AC-10 | Done | `TestLinksWaitForTheConfiguredTables` (`internal/component/firewall/not_ready_test.go`) | Passes |
| AC-11 | Done | `TestLinkHoldForgetsAReusedIndex`, `TestSetAdminUpWaitsForTheFilter`, `TestEveryCreateDropsTheMark` | Passes |
| AC-12 | Done | `TestFirstConnectionTellsTheFollowers`, `TestStaticSkippedRouteGoesInAtTheFirstConnection` | Passes |
| AC-13 | Done | `TestTrafficWithoutVPPIsRecorded` (`internal/component/traffic/reapply_test.go`), `internal/plugins/traffic/vpp/apply_test.go` | Passes |
| AC-14 | Done | Real-VPP v26.06 `firewall-limit-rate` (`617599e3bf`): 6/6 PASS; `nat-before-policer` packet trace recorded in `docs/architecture/firewall/fw-6-firewall-vpp.md` | Passes |
| AC-15 | Partial | `TestSessionWaitsForItsFilter`, `TestRaiseUsesTheConnectionOfTheMoment` (`internal/component/l2tp/pppoe/dataplane/vpp/link_hold_test.go`) PASS `-race`; real-VPP Row 10 (`firewall-links-wait-pppoe`) homed in `spec-pppoe-vpp-dataplane.md` | Owner-approved Option A (2026-12-26) |
| AC-16 | Done | `TestFlushDropsEveryMark`, `test/vpp/vpp-firewall-links-wait-plugin-restart.ci` | Passes |
| AC-17 | Done | `TestLinkHoldRaisesAParentFirst` (`internal/component/vpp/link_hold_test.go`) | Passes |
| AC-18 | Done | `TestWaitingTunnelKeepsTheDenyACL`, `TestDenyACLAndAPassShareOneLock`, real-VPP Row 6 (IPIP `perm=466`, GRE `perm=464`, WG `perm=374`, all `denied=0`) | Passes |
| AC-19 | Done | `TestQueuedTextsNameTheReason` across all 8 reader packages | Passes |
| AC-20 | Done | `TestMonitorIsSilentForAWaitingLink`, `TestLinkLeftDownIsPublishedDown`, `TestMonitorThatStartsReadsTheWaitingLinks`, `test/vpp/vpp-firewall-one-unanswered.ci`, real-VPP Row 9 (OSPF kept `in0` point-to-point across VPP loss, moved to `Down` after VPP refused `limit-rate` on `loop0`) | Passes |
| AC-21 | Done | `TestReapplyTriesAgainAfterNoAnswer`, `TestUnansweredRaiseIsAMissingAnswer`, `test/vpp/vpp-firewall-one-unanswered.ci` | Passes |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| All 33 planned unit tests | Done | `internal/component/{vpp,firewall,iface,traffic,l2tp/pppoe/dataplane/vpp,gtsm}`, `internal/plugins/{iface/vpp,firewall/vpp,static,traffic/vpp,anomaly/shape,copp,ddos/local,flowspec-firewall,policyroute}` | Every planned test exists with exact name and passed under `-race` on Linux |
| All 9 planned `.ci` functional tests | Done | `test/vpp/vpp-firewall-*.ci` | All 22 `test/vpp/*.ci` PASS in `./le test functional vpp` at `56b26eed86` |
| Lab scenario `firewall-limit-rate` | Done | `internal/le/test/deployment/vppevidencelimitrate.go` | 6/6 PASS on real VPP v26.06 (`617599e3bf`) |
| Lab scenario `firewall-links-wait` (Rows 1-9 + Control) | Done | `internal/le/test/deployment/vppevidencefirewallwait.go`, `vppevidencefirewallwait_advanced.go` | 11/11 non-PPPoE checks PASS on real VPP v26.06 (`56b26eed86`) |
| Lab scenario `firewall-links-wait-pppoe` (Row 10) | Partial | `internal/le/test/deployment/vppevidencefirewallwait_advanced.go` (`checkFWWaitPPPoE`) | Split to opt-in scenario in `f046aa647d`; execution homed in `spec-pppoe-vpp-dataplane.md` (owner-approved 2026-12-26) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/vpp/{link_hold.go,link_hold_release.go,operation.go,register.go,runtime_stats.go,startup_feature.go,startup_lifecycle.go,startup_requirements.go,vpp.go}` + tests | Done | Link hold, startup feature declaration, reload startup restart ordering |
| `internal/plugins/iface/vpp/{ifacevpp.go,kept.go,link_hold.go,monitor.go,mtu.go,register.go}` + tests | Done | Admin-up hold, tunnel deny ACL bind, monitor silence & refused-down publish |
| `internal/component/l2tp/pppoe/dataplane/vpp/{factory.go,link_hold.go,register.go,session.go}` + tests | Done | Session hold on `SetAdminUp` and `Connect`, firewall wake |
| `internal/component/iface/{config_apply.go,instance_owed.go,register.go,restored.go}` + tests | Done | First-connect & end-of-commit signal, open-commit quarantine, hold-off release |
| `internal/plugins/firewall/vpp/{backend_linux.go,deny_acl_linux.go,deny_acl_other.go,link_hold_linux.go,reconcile_linux.go,register_startup.go,restored_linux.go,timeout_linux.go}` + tests | Done | No wait, mark after apply, `ze-hold/deny` ACL with `aclMu`, 30 s missing-answer retry |
| `internal/component/firewall/{answer.go,backend.go,contribution.go,engine.go,metrics.go,reapply.go,reconcile_pass.go,register_doctor_codes.go,registry.go,restore.go,sourced_reader.go}` + `plugins/wireguard/apply.go` + tests | Done | `ErrBackendNotReady`, `QueuedReason`, `MayMark`, `doctor-firewall-pending`, late refusal |
| `internal/component/traffic/{backend.go,leave.go,reapply.go,refused.go,register.go}` & `internal/plugins/traffic/vpp/backend_linux.go` + tests | Done | No wait, recorded desired state, `doctor-traffic-pending` |
| `internal/component/gtsm/{doctor.go,gtsm.go}`, `internal/plugins/{anomaly/shape,copp,ddos/local,flowspec-firewall,policyroute}` + tests | Done | `QueuedReason` reader text updates (AC-19) |
| `internal/plugins/static/restored_test.go` | Done | AC-12 static skipped-route first-connection proof |
| `internal/component/plugin/server/reload_dataplane_writer.go` + test | Done | Added to fix VPP reload deferred-dep bug (`f33d26a2d7`) |
| `internal/test/cli/cmd_vpp_stub*.go`, `internal/test/fixture/*firewall_wait*.go`, `test/vpp/vpp-firewall-*.ci`, `internal/le/test/deployment/vppevidence*.go` | Done | VPP stub ACLs, 9 `.ci` functional tests, real-VPP lab scenarios |
| Docs, feature files, change fragment, journal rows, sibling spec citation updates | Done | All updated and checked cleanly |

### Audit Summary
- **Total items:** 21 ACs + 33 unit tests + 9 `.ci` tests + 2 lab scenarios (12 checks)
- **Done:** 20 ACs, 33 unit tests, 9 `.ci` tests, 17/18 lab checks (6/6 `firewall-limit-rate` + 11/11 `firewall-links-wait`)
- **Partial:** 1 (AC-15 / Row 10 real-VPP PPPoE execution; unit proof done; real-VPP run homed in `spec-pppoe-vpp-dataplane.md` per Thomas's Option A approval on 2026-12-26)
- **Skipped:** 0
- **Changed:** 2 (Row 10 split to `firewall-links-wait-pppoe`; `docs/guide/traffic-control.md` & `features/vpp-traffic-control-backend.md` updated for AC-13)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| No denied packet crosses a VPP link from the first moment it is up (boot, commit, restart, tunnels, external VPP) | Real-VPP deployment lab + control + functional tests | Real VPP v26.06 `firewall-links-wait` (`56b26eed86`): Control (hold disabled) `denied=262 permitted=263` proves non-vacuity; Boot `denied=0 permitted=85`; Boot+SNAT `denied=0 permitted=1534`; AC-2 (a) `denied=0 permitted=23`, (b) VPP restart `909->966` `denied=0 permitted=433`; AC-3 `denied=0 permitted=540`/`535`; AC-4 FlowSpec pass observed `denied=0 permitted=538`; AC-5 VPP killed `1777->1849` TAP down `denied=0 permitted=138`; AC-18 IPIP `perm=466`, GRE `perm=464`, WG `perm=374` all `denied=0`; AC-9 external VPP PIDs `2324`/`2526` unchanged `denied=0`; A-5 dual-stack BGP `bgp4`+`bgp6` `Established`; AC-20 OSPF `Down` only after refusal; all 9 `test/vpp/vpp-firewall-*.ci` PASS |
| Firewall and traffic commits while VPP is not connected answer at once, queue desired state, surface `doctor-*-pending`, and apply on connect/reconnect | Unit (`-race`) + functional `.ci` + grep | `grep -rn waitConnector internal/plugins` empty; `TestApplyWithoutVPPAnswersAtOnce`, `TestNotReadyBackendQueuesTheTables`, `TestLateRefusalReleasesWithThePreviousFirewall`, `TestTrafficWithoutVPPIsRecorded` PASS `-race`; `vpp-firewall-pending.ci` and `vpp-firewall-late-refusal.ci` PASS |
| Named-table static routes skipped before VPP connects install on first connection | Unit (`-race`) | `TestFirstConnectionTellsTheFollowers` (`internal/component/iface/restored_test.go`) and `TestStaticSkippedRouteGoesInAtTheFirstConnection` (`internal/plugins/static/restored_test.go`) PASS `-race` |
| Owed AC-14 real-VPP `limit-rate` packet trace and rate enforcement | Real-VPP deployment lab | Real VPP v26.06 `firewall-limit-rate` (`617599e3bf`): 6/6 PASS; `nat-before-policer` packet trace recorded in `docs/architecture/firewall/fw-6-firewall-vpp.md` |
| Two cases outside the guarantee documented clearly | Architecture & user docs | `docs/architecture/hub-architecture.md`, `docs/architecture/firewall/fw-6-firewall-vpp.md`, `docs/guide/vpp.md`, `docs/guide/firewall.md` match "The page will say" |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Real-VPP Row 10 execution (`firewall-links-wait-pppoe` / `checkFWWaitPPPoE`: 1 and 100 concurrent PPPoE subscribers on real VPP v26.06 measuring `max_ppp_up_to_first_permit_ms` for AC-15 & R-7) | Today's `ze-vpp-deployment:latest` image (VPP v26.06, `third_party/vpp-patches-v26.06/`) does not yet carry Ze's PPPoE patches (`0013`, `0014`, `0025`, `0031`, `ze/0101`, `ze/0104` remain on VPP v25.10, which omits `acl_plugin.so`) until `spec-vpp-embedded-runtime` Phase 1 ports them. Unit proof of AC-15 (`TestSessionWaitsForItsFilter`) already passes on Linux `-race`. Owner approved Option A on 2026-12-26 | `plan/post-release/features/spec-pppoe-vpp-dataplane.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/firewall-vpp-apply-before-connect-866cf3d0-3c39-4a08-998f-9ce07908a2ab.md` |
| `./le spec review check` | `review_gate: OK (116 code files, clean, hashes match tmp/review/firewall-vpp-apply-before-connect-866cf3d0-3c39-4a08-998f-9ce07908a2ab.md)` + `internal/component/iface/register.go` HEAD blob `4a0a05fd...` verified bit-for-bit |
| Rounds | 1 |
| Reviewer lenses used | Inline `/ze-review` + `/ze-review-spec`: wiring, logic, security, edge-cases, design-documents, Go style, spec completeness |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | ISSUE (docs) | Stale source anchor `recordReapplyReport` (renamed to `recordPassReports` in `internal/component/firewall/reconcile_pass.go`) | `docs/architecture/firewall/fw-6-firewall-vpp.md`, `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Updated both anchors to `recordPassReports` in Commit A |
| doc-2 | ISSUE (docs) | Stale 5 s `WaitConnected` / `vpp not connected after 5s` documentation missed AC-13 (`ErrBackendNotReady` + `doctor-traffic-pending`) | `docs/guide/traffic-control.md`, `features/vpp-traffic-control-backend.md` | Updated Operational Notes, Failure Modes, description, and anchors in Commit A |
| doc-3 | NOTE (docs/comments) | `docs/functional-tests.md` and deployment evidence comments still listed Row 10 inside `firewall-links-wait` and cited full `.md` spec path | `docs/functional-tests.md`, `internal/le/test/deployment/vppevidencefirewallwait.go`, `vppevidencelimitrate.go` | Documented `firewall-links-wait-pppoe` and changed comments to bare stem `spec-firewall-vpp-apply-before-connect` in Commit A |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| All 47 added files from `Spec-work: firewall-vpp-apply-before-connect` + `website/changes/fragments/firewall-vpp-apply-before-connect.md` | Yes | `ls -l website/changes/fragments/firewall-vpp-apply-before-connect.md $(git log --fixed-strings --grep="Spec-work: firewall-vpp-apply-before-connect" --diff-filter=A --name-only --format="" \| sort -u) \| wc -l` -> `48` |
| `test/vpp/vpp-firewall-links-wait-boot.ci`, `-commit.ci`, `-restart.ci`, `-plugin-restart.ci`, `vpp-firewall-pending.ci`, `vpp-firewall-none-no-wait.ci`, `vpp-firewall-late-refusal.ci`, `vpp-firewall-external-commits.ci`, `vpp-firewall-one-unanswered.ci` | Yes | `ls -l test/vpp/vpp-firewall-*.ci` -> all 9 files present (1029..1705 bytes) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-5, AC-9, AC-18, AC-20 | Links held until ACLs bound; tunnels keep deny ACL; external VPP & OSPF refusal | `git grep -n "SwInterfaceSetFlags" internal/ pkg/ cmd/` confirms all 3 shipped senders go through `LinkHold`; real-VPP `firewall-links-wait` 11/11 PASS (`56b26eed86`), Control `denied=262 permitted=263`; all 22 `test/vpp/*.ci` PASS |
| AC-6, AC-7, AC-8, AC-13 | No wait on missing VPP; queue + pending findings + late refusal fallback | `grep -rn waitConnector internal/plugins` -> empty; `TestApplyWithoutVPPAnswersAtOnce`, `TestNotReadyBackendQueuesTheTables`, `TestLateRefusalReleasesWithThePreviousFirewall`, `TestTrafficWithoutVPPIsRecorded` PASS `-race`; `vpp-firewall-pending.ci` & `vpp-firewall-late-refusal.ci` PASS |
| AC-10, AC-11, AC-12, AC-16, AC-17, AC-19, AC-21 | Config-table gate, reused index, static first connect, flush drops marks, parent-first raise, queued reason texts, 30 s retry | All 33 planned unit tests present by exact symbol name and PASS `-race` on Linux; `vpp-firewall-links-wait-plugin-restart.ci` & `vpp-firewall-one-unanswered.ci` PASS |
| AC-14 | Real-VPP `limit-rate` trace and rate enforcement | Real VPP v26.06 `firewall-limit-rate` (`617599e3bf`): 6/6 PASS; trace recorded in `docs/architecture/firewall/fw-6-firewall-vpp.md` |
| AC-15 | PPPoE session waits for ACLs before going up / opening receive gates | `TestSessionWaitsForItsFilter`, `TestRaiseUsesTheConnectionOfTheMoment` (`internal/component/l2tp/pppoe/dataplane/vpp/link_hold_test.go`) PASS `-race`; real-VPP Row 10 homed in `spec-pppoe-vpp-dataplane.md` (owner-approved 2026-12-26) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze start` with `interface { backend vpp; }` and `firewall { backend vpp; }` | `test/vpp/vpp-firewall-links-wait-boot.ci` | Read in full: asserts ACL bind precedes `sw_interface_set_flags` admin-up; PASS at `56b26eed86` |
| Commit adding interface (with/without new rule, open-commit quarantine) | `test/vpp/vpp-firewall-links-wait-commit.ci` | Read in full: exercises AC-3 & AC-4 ordering and request content; PASS at `56b26eed86` |
| VPP restart | `test/vpp/vpp-firewall-links-wait-restart.ci` | Read in full: kills & restarts VPP stub, verifies marks dropped and ACLs precede raise; PASS at `56b26eed86` |
| Firewall commit while VPP is lost | `test/vpp/vpp-firewall-pending.ci` | Read in full: verifies immediate return, `doctor-firewall-pending`, and install on reconnect; PASS at `56b26eed86` |
| Queued commit refused when VPP returns | `test/vpp/vpp-firewall-late-refusal.ci` | Read in full: verifies previous ACLs installed, links raised, and `doctor-firewall-late-refusal`; PASS at `56b26eed86` |
| `ze request plugin restart firewall` | `test/vpp/vpp-firewall-links-wait-plugin-restart.ci` | Read in full: verifies flush drops marks without raising waiting link until reapply; PASS at `56b26eed86` |
| `vpp { external true; }` removing `limit-rate` and removing `firewall` | `test/vpp/vpp-firewall-external-commits.ci` | Read in full: verifies hold outlives manager, raises links, removes `ze-hold/deny` ACL before tunnel raise; PASS at `56b26eed86` |
| Unanswered ACL request vs answered refusal | `test/vpp/vpp-firewall-one-unanswered.ci` | Read in full: verifies no `interface/down` + retry on missing answer, single `interface/down` + no retry on refusal; PASS at `56b26eed86` |
| No firewall / non-VPP firewall | `test/vpp/vpp-firewall-none-no-wait.ci` | Read in full: verifies links go up in interface pass with no hold; PASS at `56b26eed86` |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `vpp-firewall-links-wait-boot.ci` PASS + real-VPP Boot (`denied=0 permitted=85`) & Boot+SNAT (`denied=0 permitted=1534`) |
| A-2 | confirmed | Measured on VPP v26.06 with `fwprobe.sh` (2026-12-24); recorded in `docs/research/vpp-deployment-reference.md` |
| A-3 | confirmed | Measured on VPP v26.06 with `fwprobe.sh` (2026-12-24); recorded in `docs/research/vpp-deployment-reference.md` |
| A-4 | confirmed | Measured on VPP v26.06 with `fwprobe.sh` (2026-12-24) and re-confirmed in real-VPP Row 5 (TAP down during wait) |
| A-5 | confirmed | Real-VPP Row 8 (`56b26eed86`): commit succeeded while `in3` down, both `bgp4` (IPv4) & `bgp6` (IPv6) reached `Established` |
| A-6 | confirmed | `vpp-firewall-links-wait-commit.ci` PASS + `TestOpenCommitEndsForTheHold` PASS + real-VPP Row 3/Row 4 (`denied=0`) |
| A-7 | confirmed | Measured on VPP v26.06 with `fwprobe.sh` (2026-12-24); `emitCreated` comment updated in `internal/plugins/iface/vpp/monitor.go` |
| A-8 | confirmed | Measured on VPP v26.06 (IPIP 776 -> 0 with deny ACL) and re-confirmed on IPIP/GRE/WG in real-VPP Row 6 (all `denied=0`) |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| #1 Feature declarations | `features/vpp-firewall-backend.md`, `features/vpp-traffic-control-backend.md` updated to match `LinkHold` & `ErrBackendNotReady` | Yes |
| #2-#5, #7-#9, #13, #15, #17 (No syntax/CLI/RPC/plugin/wire/SDK/RFC/metadata/registry changes) | Changed-Wire Census: no YANG leaf, CLI verb, RPC, or plugin name added; doctor codes register via `diagnostic.Register` | Yes |
| #6 User guides | `docs/guide/vpp.md`, `docs/guide/firewall.md`, `docs/guide/pppoe.md`, `docs/guide/traffic-control.md`, `docs/features/interfaces.md` updated | Yes |
| #10 Test infrastructure | `docs/functional-tests.md` & `docs/architecture/testing/ci-format.md` document VPP stub ACLs, `firewall-links-wait`, and `firewall-links-wait-pppoe` | Yes |
| #11 Daemon comparison | `website/compare/nos.md` checked: VPP not presented as supported | Yes |
| #12 Internal architecture (incl. departed pages) | `docs/architecture/firewall/fw-6-firewall-vpp.md` and `docs/architecture/hub-architecture.md` match "The page will say"; all 11 architecture/research docs updated | Yes |
| #14 Prometheus metric | `applyResultOf` queued result in `internal/component/firewall/metrics.go` documented in `docs/architecture/firewall/README.md` | Yes |
| #16 Source anchors & citations | `./le doc check all` clean on all spec-owned docs; `git grep -n "firewall-vpp-apply-before-connect\.md"` -> 0 tracked `.md` citers | Yes |

## Core Insight
Separating "interface exists in VPP" from "interface is admin-up in VPP" through a process-scoped `LinkHold` closes the boot, commit, and VPP-restart unfiltered windows without reversing the interface-before-firewall apply order or holding locks across a disconnected VPP. (Already captured in `docs/architecture/firewall/fw-6-firewall-vpp.md#links-wait-for-their-acls`.)
