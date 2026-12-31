# Spec: bgp-graceful-restart-rfc-defects-1-deferral-forwarding

| Field | Value |
|-------|-------|
| Status | blocked |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | RFC 4724 Section 4.1 requires a Restarting Speaker to retain BGP forwarding state across restart while route selection is deferred; competing IGP routes currently overwrite retained BGP routes in the kernel during deferral. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-31 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Split from `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects.md` (D7,
recorded 2026-11-24 from journal row
`reconciler-claims-state-another-owner-installed`). Each item has one owner:

- **The parent** owns D11, D12, D16 to D19, D22 to D26, V2, the NOTIFICATION
  half of I1, its own acceptance criteria and its journal rows. Its phase 5b
  (D11 and D16) is in the tree since `74d081b883`, and D18 is there too.
- **The second child**, `spec-bgp-graceful-restart-rfc-defects-2-llgr-egress`,
  owned D5a, D5b, D8, D9, D10, D20, D21 and V1. That work has landed and its
  spec is closed (`9f54712155`, `7e98ff62fa`).
- **This child** owns D7 and, since 2026-12-22, D13, D14 and D15 (below). Since
  2026-12-29 it owns D27 (the default bound) and D28 to D30 (BGP in named
  network instances, which landed on 2026-12-27). It owns the acceptance
  criteria AC-1 to AC-35 and the journal rows in `## Owned journal rows`.
- **Child 2**, `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-2-restart-marker.md`,
  owns D31: when Ze's own End-of-RIB leaves after a restart.

**Words.** A *named instance* is a network instance (a VRF) other than the
default one. Each has a route table, 1000 to 1999. Each rule below holds for the
default instance and for every named one, with the differences stated in
`### Design: the same rules in each network instance`.

"Today", "What Ze does today" and "Before" mean the code before this spec, read at
`HEAD` on 2026-12-07 and checked again on 2026-12-29. Most of the design is in the
tree since `a8a273f431`, and AC-35 since `28644b1db5`, so a symbol named there can be
gone.

AC-1 to AC-8 and AC-16 cover the retained routes. AC-9 and AC-10 carry
what the parent's D11 (its AC-11, the Forwarding State bit) reads from this
child: the record-valid fact, the recorded prefixes the kernel no longer holds,
and a record written at every stop that opens a retention window and preserves
forwarding, even one whose Loc-RIB holds no BGP route. One such stop writes no
record: a planned restart that comes while BGP still selects its routes after the
restart before (the parent's AC-11 (q)). AC-11 to AC-15 cover
when a start is a Restarting Speaker's, and what it defers by default.

**The defect.** `ze` restarts as an RFC 4724 Section 4.1 Restarting Speaker
after `request restart`: the restart marker is armed, `fib kernel` keeps its
routes (`flush-on-stop` false) and `bgp update-delay max-delay` is set.
`fib-kernel` keeps the previous run's protocol-250 kernel routes and waits for
`SelectionComplete` before it sweeps them, and `bgp-rib` defers route selection
per family until End-of-RIB or `Selection_Deferral_Timer` expiry. During that
window `bgp-rib` publishes nothing to the daemon's Loc-RIB, so the Loc-RIB holds
no BGP candidate for a prefix P whose BGP route is still in the kernel. An OSPF,
IS-IS or static route for P therefore wins selection at once, even when BGP's
administrative distance beats it. `sysrib` publishes it, `fib-kernel` finds P
and its table in `staleRoutes`, treats the install as a replace, and the retained BGP
route is gone before BGP has selected anything. Traffic leaves BGP's path for
the whole deferral window. RFC 4724 Section 4.1:

- "When the Restarting Speaker restarts, it MUST retain, if possible, the
  forwarding state for the BGP routes in the Loc-RIB and MUST mark them as
  stale. It MUST NOT differentiate between stale and other information during
  forwarding." (`RFC4724-4.1-1`, `RFC4724-4.1-2`, `RFC4724-4.1-3`)
- "It is noted that prior to route selection, the speaker has no routes to
  advertise to its peers and no routes to update the forwarding state."
- "After the BGP speaker performs route selection, the forwarding state of the
  speaker MUST be updated and any previously marked stale information MUST be
  removed." (`RFC4724-4.1-6`)

**The fix.** The retained BGP routes stay selection candidates in the daemon's
Loc-RIB, marked stale, until BGP's own selection replaces or removes them.

1. **A record of the retained routes, written with the restart marker.** When
   an operator's `request restart`, `request reboot` or accepted full-store
   restore prepares the restart marker, BGP also hands the storage owner the
   BGP paths the Loc-RIB has selected and the kernel holds a route of Ze's for.
   It does so for every route table, and each route names its network instance.
   The storage owner keeps them all in one
   private host-local file beside the marker, next to `database.lock`, and the
   marker record names that file by digest and length. The record is written
   at every stop that opens a retention window, in any instance, while the
   running configuration
   preserves forwarding state, even when no BGP route qualifies: it then holds
   its format version and the kernel boot identity alone, which is still the
   evidence that this stop left the forwarding plane in place on this boot.
   Nothing is written when no FIB writer that runs keeps its routes
   (`flush-on-stop` true, for example), and nothing is written on a stop
   that opens no retention window: `SIGTERM` or `request shutdown`, which tell
   the peers that the session ended, so they drop Ze's routes, and a planned
   restart where every Restart Time and every Long-Lived Stale Time is zero. The
   window is the longest sum of the two for one family of one peer (the parent's
   D16). Nothing is written either by a planned restart that comes while BGP still
   selects its routes after the restart before (`SelectsAfterRestart`, the
   parent's AC-11 (q)): the routes that restart kept or lost are not selected yet,
   so a record would hide them. The next start is a Restarting
   Speaker's in each of these cases (D14, D15); it retains nothing.
   From the moment the restart closes its first session, the daemon's Loc-RIB
   takes no further change from BGP, so the closing sessions withdraw nothing
   from the kernel.
2. **Consumed once, before any plugin starts.** At the next start BGP consumes
   the marker before the first plugin tier is started. The storage owner
   returns the retained routes only with an unexpired grant this router
   recorded for this database, and only once. Whenever bytes come back, BGP
   decodes them and compares their boot identity with the running kernel's,
   and hands the reactor, beside the consumed grant, the record-valid fact:
   the record came back, decoded whole, and carries the running kernel's boot
   identity. For a valid record it also asks the forwarding plane which of the
   recorded prefixes it still holds, and hands the reactor the ones that are
   missing. Neither answer depends on `bgp update-delay max-delay`; the
   parent's AC-11 reads both for the Forwarding State bit. BGP seeds the routes
   the kernel still holds into the Loc-RIB as stale candidates when the record
   is valid, this start preserves forwarding state and its `max-delay` is not
   `0`. A recorded prefix the kernel no longer holds is never seeded: its
   candidate would keep a waiting IGP route out of a kernel that forwards
   nothing for it. Otherwise it seeds nothing. This is the default instance. A
   named instance is judged and seeded when BGP is configured, once Ze knows
   that its device outlived the restart
   (`### Design: the same rules in each network instance`).
3. **Selection while deferred.** A stale candidate competes at BGP's real
   administrative distance (`ebgp` or `ibgp`, under `rib { distance }`) and
   metric. A competing route with a worse distance loses and never reaches the
   kernel. A competing route with a better distance, or a prefix with no stale
   candidate, is programmed at once. `sysrib`, internal or forked, records a
   stale winner it has not programmed without writing the FIB: the kernel
   already forwards on it, and the RFC forbids updating forwarding state before
   selection.
4. **Release.** `bgp-rib` announces each family it releases, with or without
   routes, in a new bus event, and announces `SelectionComplete` as today. Fresh
   BGP paths replace the stale ones they re-learn, which refreshes the kernel
   route. The daemon removes the stale candidates that were not re-learned,
   per family and then for all, so a waiting IGP route is promoted. The discard
   route of a BGP aggregate is retained and released in the same way, with unicast.
   A `bgp-rib` that starts removes the discards that an earlier `bgp-rib` of the
   same daemon run left, and leaves a stale one alone (`removeLeftAggregates`).
   `fib-kernel` sweeps what nothing refreshed when the system RIB has answered a
   replay request that `fib-kernel` sent after `SelectionComplete`. A timer derived from the deferral
   bound (D13) removes them if `bgp-rib` never completes.

### Scope added on 2026-12-22 (D13, D14, D15)

Found by a review of the graceful restart code against RFC 4724, RFC 9494 and
RFC 8538. Each was read in the source and none was run.

Two names are used from here on. A **restarting start** is a start of a router
whose BGP ran with graceful restart before, on this database, however that run
ended: a planned restart (`request restart`, `request reboot`, an accepted
full-store restore), `SIGTERM`, `request shutdown`, a crash, a kill or a power
loss (D15). Every other start is a **cold start**: the first start ever, the
first one with graceful restart, and one that finds no usable record of this
database. The **deferral bound** is the longest time a start defers
route selection and holds its first advertisement: the value of RFC 4724's
`Selection_Deferral_Timer`.

| ID | RFC text | What Ze does today, and where | What must change |
|----|----------|-------------------------------|------------------|
| D13 | RFC 4724 Section 4.1 (`RFC4724-4.1-5`): "However, it MUST defer route selection for an address family until it either (a) receives the End-of-RIB marker from all its peers [...] or (b) the Selection_Deferral_Timer referred to below has expired." (`RFC4724-4.1-8`): "an implementation MUST support a (configurable) timer that imposes this upper bound" | With graceful restart configured and `bgp update-delay max-delay` unset, a restarted Ze defers nothing. `updateDelayHold.arm` (`internal/component/bgp/reactor/update_delay.go`) answers false unless `max-delay` is above zero. `installConfig` (`internal/component/bgp/plugins/rib/config_tx.go`) arms the deferral only for a value above zero, and `parseSelectionDeferralConfig` answers 0 for an absent leaf, so absent and `0` cannot be told apart. The schema gives the leaf `default 0`. So Ze selects and advertises from the first routes it hears, on the default configuration | A restarting start defers by default. `max-delay` unset: a restarting start uses the default bound, and a cold start holds nothing, as today. `max-delay 0`: no start defers, which is the operator's explicit choice. `max-delay` above zero: every start holds for up to that value, as today. The daemon decides the bound once, and both halves use that one answer: the reactor's first-advertisement hold and the selection deferral of `bgp-rib`, internal or forked. `show bgp update-delay` reports a hold that runs on the default, its value, and that the value is the default. A session that ends while the hold keeps its peer-up back is announced up and then down, once each, so `bgp-rib` removes or retains the routes that it stored for that session, and a peer-up that the release is still delivering is finished before the down (`Peer.settlePeerUp`). The kept up of a neighbor that was removed is never delivered, because the down of the removal is told already, and that down waits for an up that is being delivered. The handler of an event that ends the wait for a family (an End-of-RIB, a negotiated event, a down) decides the release and elects nothing. The goroutine that settles the release of a reload elects the family and announces it, one release after the other in the order they were decided (`settleOwed`). The engine gives the handler of a forked `bgp-rib` a limited time (`ze.plugin.delivery.timeout`), and electing a whole table can take longer |
| D14 | RFC 4724 Section 4.1 (`RFC4724-4.1-4`): "To re-establish the session with its peer, the Restarting Speaker MUST set the "Restart State" bit in the Graceful Restart Capability of the OPEN message." Section 3, for a capability that lists no family: "In that case, the value of the "Restart Time" field advertised by the sender is irrelevant." | `prepareGRMarker` (`internal/component/bgp/config/register.go`) arms no marker when `grmarker.RestartWindow` answers 0. That window is read from the Restart Time of code 64 alone, which is `0` when a peer declares only `long-lived`, or an empty `graceful-restart { }`. The next OPEN then carries R clear after `request restart`, although `StopForRestart` closed every session in silence so that peers could retain. R is also dropped when the window runs out (`pluginCapabilitySnapshot`, `internal/component/bgp/reactor/peer.go`) | R follows the restart, never a time window: every restarting start sets it for each peer that declares graceful restart, until that peer's session is first Established in this run. The window keeps its other two uses, how long the retained routes and the Forwarding State bit are valid, and this spec does not change its length. The parent's D16 widened it by the Long-Lived Stale Time in the commit that made F depend on evidence (`74d081b883`): widened alone, the F rule of before, which read the configuration only, would have claimed preserved forwarding for up to 194 days |
| D15 | RFC 4724 Section 4: "`Restarting Speaker` refers to a router whose BGP has restarted", and `RFC4724-4.1-4` as above | After a crash, a kill, a power loss, `SIGTERM` or `request shutdown` no restart preparation ran (`acceptStop`, `internal/component/plugin/server/daemon_restart.go`, runs it for a restart, a reboot and a restore only), so the marker is cold and the first OPEN carries R clear | After every such stop, the start is a restarting start: R set, F clear for every family of code 64, and the default deferral applies. The F bit of code 71 is a constant 1 today (`internal/component/bgp/plugins/gr/gr_llgr.go`), so it is wrong after such a stop as after any cold start. The parent's D16 corrected it: a family has one answer for both codes (`restartFlagsFor`) |
| D27 | `RFC4724-4.1-8`, as in D13. The RFC names no number | No default bound exists | The default bound is 120 seconds. A decision of the main session, under `### Choices for Thomas` |
| D28 | `RFC4724-4.1-5` and `RFC4724-4.1-8`, as in D13, for the peers of each instance | The `bgp update-delay` of a named instance is parsed and never armed. `Reactor.updateDelay` is armed once, with the setting of the default instance and the peers of all instances. `startInitialRoutes`, `updateDelayPeerDown`, `updateDelayEndOfRIB` and `replaceExpected` (`register_peer_start.go`) read that one hold, and `instanceBGPConfig.updateDelay` is read by `report` (`update_delay.go`) alone. So a VRF's hold is silently ignored, and the default instance's hold also holds the peers of every VRF | The reactor arms one hold for each instance, with that instance's setting and peers, and each peer obeys the hold of its own instance |
| D29 | `RFC4724-4.1-6`: "any previously marked stale information MUST be removed", after "the BGP speaker performs route selection" | `waitAndSweepStale` (`internal/plugins/fib/kernel/fibkernel.go`) ignores `NetworkInstance` in both events, reads `ActiveSelectionDeferral`, which answers for the default instance only, and sweeps every table at the first `SelectionComplete`. The first instance to finish removes the retained routes of the others. A deferral of a VRF alone is not seen at all when it was noted before `fib-kernel` started | One deadline for each instance. A completion leads to the sweep of the tables of its own instance only, once the system RIB answered a replay request sent after it (AC-28) |
| D30 | `RFC4724-4.1-5`, as in D13 | `isDeferred` is asked in `rib_structured.go` and `rib_validation.go`, before the election. `electRoute` (`rib_bestchange.go`) does not ask. `reselectLeakedPrefix`, `reselectVPNImportedPrefix`, `reevaluateDefaultTableBGPVRFImports` and `reselectAIGPRoutes` therefore elect and publish a route of a family that is still deferred. A change of the default table starts the third one, a seeded stale candidate included | The question moves into `electRoute`, the one door of every election, and the release also reselects leaked and imported prefixes |

**Why D15 is a breach and not a choice.** The definition says "restarted" and
makes no difference between a planned restart, an unplanned one and a service
that was stopped and started. The sentence on R is a MUST with no exception.
Three passages could be read as one, and none is:

- Where Section 4.1 speaks of restarts that were not planned, it changes the
  other bit only: "If one wants to apply graceful restart only when the restart
  is planned (as opposed to both planned and unplanned restart), then one way to
  accomplish this would be to set the Forwarding State bit to 1 after a planned
  restart, and to 0 in all other cases."
- `SIGTERM` and `request shutdown` send a NOTIFICATION, and "the normal BGP
  procedures MUST be followed when the TCP session terminates due to the sending
  or receiving of a BGP NOTIFICATION message" (Section 4). That says what
  becomes of the routes of the session that ended. It says nothing about the
  next OPEN.
- Section 4.2 keeps R clear "unless the Receiving Speaker has restarted", which
  is the same test.

Section 4 writes these procedures for a speaker that advertised the capability
before it restarted. A first start, and the first start with graceful restart,
advertised none, so they stay cold.

**What a peer does differently.** Section 3: R "indicates that the BGP speaker
has restarted, and its peer MUST NOT wait for the End-of-RIB marker from the
speaker before advertising routing information to the speaker". A peer that is
itself restarting therefore stops waiting for Ze, where two routers could each
wait for the other. Every other peer treats Ze's routes as before: after an
orderly stop it already dropped them at the NOTIFICATION, and F is clear.

**What it costs.** `RFC4724-4.1-5` binds the same Restarting Speaker, so the
default deferral (D13) applies after `SIGTERM` and `request shutdown` too. The
peers hold no route of Ze then, and get none until the deferral ends: at the
last End-of-RIB, or at the bound when a peer stays down. `max-delay` shortens
the wait, and `max-delay 0` turns it off (R-20).

**What D15 needs.** Ze must know at start that its BGP ran with graceful restart
before. The RFC and the decision of 2026-12-01 ("A backup never arms another
router", `docs/architecture/storage-backends.md`) settle these properties of
that fact:

- It is kept by the storage owner beside `database.lock`, outside the restorable
  key space, and bound to this database tree, as the restart marker is.
- It is durable before the first OPEN that carries graceful restart, and no stop
  removes it. It never replaces the permission of a planned restart or of a
  restore that is still to be used.
- It grants R and the deferral, never F and never the retained routes: nothing
  proves what the kernel kept.
- A failure to write it is reported under `doctor-bgp-gr-marker` and never keeps
  Ze from starting. A daemon with no database on disk cannot keep it, and its
  start after any stop is cold.

### Design: the restart marker also says that BGP ran

This is the drafting agent's choice, to be judged with the rest of the spec. No
recorded decision settles it.

The marker record that authorizes a planned restart gains one more mode,
**running**. It says: BGP ran with graceful restart on this database. It carries
no expiry and names no retained-routes file, so it can never grant forwarding
state. The record keeps its place, its owner, its binding to the database tree,
its publication by atomic rename and its absence from every backup. The cold
mode cannot carry this fact, because a cold record names no database tree.

Three moments write the record, and no other does:

| Moment | What the record becomes | What it may replace | Who writes it |
|--------|-------------------------|---------------------|---------------|
| BGP starts | Running | A cold record, or a running, planned or restored one of this tree. Never a pending restore or a record of another tree | The storage owner, in the atomic publication it makes before it answers BGP |
| A peer first declares graceful restart on a router that has no usable record | A new pair, created running | A missing or damaged pair, or one of another format version | The marker reservation (`reserveGRMarker`), as today |
| A planned restart is accepted while at least one peer declares graceful restart | Planned, with the expiry and the routes. It is written even when the retention window is zero, with an expiry already past (D14) | Any, as today | The marker preparation, as today |

Two more writes finish one of these three. When the start could not publish, the
next reservation or preparation publishes the running record first. An accepted
restore binds its record to the new database tree.

When no peer declares graceful restart there is no pair to write to and no
capability that could carry R, so the preparation writes nothing and the restart
goes on, as today. Every other end of BGP (`SIGTERM`, `request shutdown`, a
kill, a crash, a power loss, BGP removed by a reload) writes nothing either, so
the record stays running.

Two properties follow, and the storage owner enforces both, whoever calls it:

- **Running never replaces a permission that is still to be used.** The
  reservation leaves an intact pair alone, whatever its mode, unless this process
  already read it and could not save that (below). The plugin server
  calls it at every declaration, reload and release of a plugin, also between
  the acceptance of `request restart` and the stop, and it cannot tell these
  apart. Only the start, which uses the permission, replaces it.
- **Nothing writes cold any more.** A cold record is one an older Ze left. It
  names no database tree, so it proves nothing: the start that reads it is cold
  and publishes running in its place. Where a failed publication is compensated
  by a cold record today, the compensation publishes running. A removal of
  graceful restart changes no record either: with none in the configuration no
  code 64 is sent, so nothing carries the bit, and the bound is zero.

The storage owner's answer to BGP holds two things: whether BGP ran before, and
the grant (expiry and routes) when one is still valid. The first makes the start
a restarting start.

| Record found at the start | Restarting start? | Grant |
|---------------------------|-------------------|-------|
| none, or cold (left by an older Ze) | no | none |
| running: BGP ran, and no planned restart was accepted after | yes | none |
| planned or restored, not expired | yes | expiry and routes, once |
| planned or restored, expired | yes | none |
| pending restore, whose tree was not replaced yet | yes | none, and the record stays |
| of another database tree, or damaged | no, and it is reported | none |
| of another format version, older or newer | no, and it is reported | none |

The last row is what `consumeRestartMarkerTables` does today: a warning under
`doctor-store-integrity`, no error, a cold start (`warnUnknownRestartVersion`).
It stays. Ze cannot read the layout, so it cannot know whether the record says
that BGP ran. The reservation then replaces the pair, created running, when a
peer declares graceful restart.

**One record for the router, one window for each route table.** Whether BGP ran
is one fact of the router. The grant is a map: each route table has its own
expiry, as `localDeadlines` answers today. Where this spec says "the expiry" or
"the grant", it means that of the instance's table.

**The record format is `ZGR3`.** It replaces `ZGR2`, and Ze keeps no reader for
the old one (nothing is released). It has room for the windows of the parent's
D16, so its phase 5b changed no format. The largest window D16 can ask
for is 4095 + 16,777,215 = 16,781,310 seconds, which needs 25 bits.

| Bytes (8192, big-endian) | Content |
|--------------------------|---------|
| 0 to 72 | As in `ZGR2`: format version, mode (running is the new value), sequence, tree identity, time of the restart, recovery identity |
| 72 to 4076 | 1001 windows of 4 bytes, in seconds: the default table, then tables 1000 to 1999. A value above 16,781,310 makes the record damaged |
| 4076 to 4108 | SHA-256 digest of the retained-routes file. All zero: no file |
| 4108 to 4116 | Length of that file |
| 4116 to 8160 | Zero |
| 8160 to 8192 | SHA-256 digest of the bytes before it |

The owner reads the format version before it judges the size. Today
`openRestartRecord` checks the size first, so a `ZGR2` file of 4096 bytes would
be reported as damaged and not as another version.

**The record is consumed once per start, at one place.** Today there are two:
`consumeStartupGRMarkers` when a named instance has a `bgp` block, and
`readGRMarker` otherwise. With the running mode, a second consumption in the same
start would answer "BGP ran before" on a first start ever. The start hook
replaces both for the first reactor. The single-table calls
`PrepareRestartMarker` and `ConsumeRestartMarker` go, and the calls for all
tables stay.

**When the start cannot write.** The owner read the record, so the start is
still a restarting start and sets R, but it gives no grant: a permission that
cannot be used up is not used. Whatever happens to the record, the owner tries
to remove the retained-routes file, which a full disk still allows. Each later
write of the run finishes the failed consumption first, and until one does, the
owner grants nothing from that record. If the store stays
read-only for the whole run, the planned record survives it, and so does the file. A later start can
then still use it, but only until its expiry, only on the same kernel boot, and
only for prefixes the kernel holds at that time.

**When BGP starts a second time in one daemon run** (BGP removed and added again
by a reload, or its plugin restarted), the start hook does not run again. The
first reactor takes what the hook found, and only the first. A later reactor
asks the storage owner itself, when it is built. The record is running by then,
so when the first BGP ran with graceful restart the later one is a restarting
start with F clear. It never has a grant, seeds nothing, and gets its own
deferral bound.

A failure of any of these writes is reported under `doctor-bgp-gr-marker` and
never stops the daemon, except a failed preparation, which refuses the restart
as today. The operator sets nothing.

### Design: only what the kernel holds is recorded and seeded

A stale candidate that wins is not programmed, because the kernel already has
its route. That is right only when the kernel does have it. Three things can
make it wrong: `sysrib` left the winner unprogrammed (a withheld route, a next
hop it could not resolve), the restart's own session closes withdrew it, or
another program removed it while Ze was down.

- **One question to the forwarding plane.** `ForwardingStateHeld` sits beside
  `ForwardingStatePreserved` in the plugin registry. Given the configuration,
  the names of the FIB writers that run and
  a set of prefixes, each with its route table, it answers which of them every
  preserving forwarding plugin still holds. At the stop BGP names the writers that
  run, and at the start the ones that the start loads. The record names the table too, so a
  route of a VRF never answers for the same prefix of the main table.
  `fib-kernel` answers from one listing of Ze's own routes, made as
  `startupSweep` makes its own, on a separate socket. When a preserving plugin
  cannot answer, or a listing fails, no prefix is held, and BGP reports it. A listing
  that the kernel interrupted, because the table changed meanwhile, is read again, and
  fails when four in a row were interrupted. When no plugin preserves under the given
  configuration, nobody is asked and no prefix is held. It works before
  `fib-kernel` runs, because
  `fib-kernel` runs in the daemon process only and its registration reads the
  kernel, not its own memory. The parent's D11 asked for this question first; it
  is built here, and D11 reads the answer.
- **A route in the kernel is not always enough.** A route whose every next hop
  is dead is not held. A route that redirects into another route table is held
  only when that table can still forward the prefix
  (`### Design: the same rules in each network instance`).
- **At the stop** BGP asks it for the BGP winners, and records the ones held.
- **At the start** BGP asks it for the recorded prefixes, and seeds the ones
  still held.
- **Between the two**, a planned restart withdraws nothing itself. When BGP
  closes its sessions for a planned restart, `bgp-rib` deletes the routes of
  each peer it does not retain (`applyPeerTransitionLocked`), and a forked
  `bgp-rib` that exits has its routes withdrawn. RFC 4724 Section 4.1 asks for
  retention of "the BGP routes in the Loc-RIB", whatever their peer negotiated.
  So `StopForRestart`, before it closes the first session, tells the daemon's
  Loc-RIB to refuse every later change of source `bgp`. That point is common to
  an internal and a forked `bgp-rib`. The process ends next, so nothing lifts
  it. `Stop` does not do this.

### Design: the same rules in each network instance

The drafting agent's choice, the smallest that reuses what the instance code has.

**One file for all tables.** The routes of every table go into the one
retained-routes file, whenever the window of any instance is above zero. A VRF
can hold BGP routes that it imported from another instance and have no graceful
restart peer, or no `bgp` block, of its own. Each route carries its instance
name, its table, and the path's own instance number in the Loc-RIB: a fresh path
replaces a stale one only under the same `(source, instance)` key, and an import
into a VRF with no `bgp` block uses another number than a BGP best
(`installImportedRouteInVRF`, `buildImportLocRIBPath`). The file is valid until
the longest window ends.

**A VRF that was made anew holds nothing.** The kernel drops the routes of a VRF
whose device or table goes. `networkinstance.InstanceForwardingPreserved`
answers whether the device existed with its table when this Ze started. The
interface plugin records that when it places the interfaces
(`instanceStartupTracker.recordStartup`), after the start hook ran, and an
unknown instance answers no. It also answers no for a device that this run of Ze
made, so it is never asked at the stop. The start asks it, and since the parent's
D16 each OPEN asks it again, because a later commit can make the device anew. A
device that another
program made again, with the right table, before Ze started answers yes
(`instancePlacer.plan` adopts it). The kernel then holds none of Ze's routes in
that table, so `ForwardingStateHeld` finds each recorded prefix missing. The
moments differ:

| Table | Its routes and its Forwarding State input judged | Stale routes seeded |
|-------|--------------------------|---------------------|
| default | in the start hook | in the start hook, before the first plugin phase. A route that redirects into a named instance waits (below) |
| named instance | when BGP is configured, where `applyStartupGRMarkers` decides it today | at the same moment, and only when `InstanceForwardingPreserved` answers yes |

BGP is configured after the interfaces are applied (`StartAfter` of its
registration) and before a route producer publishes: static, OSPF, IS-IS, RSVP-TE
and BGP publish only after `activateBootRoutingPlugins`, which runs after every
plugin phase (A-12). A named instance's Forwarding State input needs three
things: its own unexpired window, a family that every FIB writer of it keeps
(`PreservedFamilies`), and `InstanceForwardingPreserved`. It is an input alone. The
reactor decides the bit of each family when it builds an OPEN
(`forwardingStateKept`, the parent's D11 and D16).

Its routes are seeded when the record is valid, when the instance name and the
table number both match this configuration, and when `max-delay` of that instance
is not `0`. An instance with no `bgp` block follows the default instance's
`max-delay`. `ForwardingStateHeld` is asked about its prefixes at that moment.
When the name, the table or the device does not match, nothing is seeded there,
and each of its recorded prefixes is handed to the reactor as missing. A
`max-delay` of `0` stops the seeding alone: the missing prefixes are still the
ones the kernel lost. An instance can be seeded and then get the bound zero, for
example when none of its peers declares graceful restart. The completion rule
below says when its stale candidates go.

**A missing prefix counts in its own instance.** One missing prefix clears F, in the
network instance whose table held it, for each family that uses that forwarding
table: unicast and labeled unicast of one address family. It leaves the other
tables, and the other instances, alone. RFC 4724 Section 3 defines the bit for
"routes that were advertised with the given AFI and SAFI", and a session
advertises the routes of its own instance. This child hands over each missing
prefix with its instance, table and family. The parent's AC-11 applies the rule to
the bit of code 64 and of code 71.

**A route that redirects to another table.** Most routes name a next hop, and Ze
programs the direct next hop and its interface. The kernel drops such a route
with the device. Some routes of an instance have no next hop of their own: the
kernel looks the packet up again in the route table of another instance. This is
a *redirect* (`nextTableEncap`, `internal/plugins/fib/kernel/nexthop_linux.go`).
Example: `blue` has no `bgp` block and the connected prefix 192.0.2.0/24, and `green`
imports it on the same router. In the table of `green` the route says "look in the table of
`blue`". When `blue` loses the prefix, the redirect stays in the table of
`green` and forwards nothing. So:

- The record keeps the table that a redirect names.
- `ForwardingStateHeld` answers held for a redirect only when the kernel holds
  the redirect, and the table it names holds the same prefix by a route that
  forwards: at least one live next hop, not a discard route, and not a redirect
  itself. When that table has several routes for the prefix, one decides: the one
  with the lowest priority number among those that discard or have a live next hop,
  because the kernel takes it. That route can have any owner. A connected route is
  the kernel's, so
  Ze's own listing cannot answer for it. `fib-kernel` makes the second listing
  only when a route that the first one shows as Ze's is a redirect. A route with
  several next hops needs this for each redirect among them.
- When the table belongs to a named instance, `InstanceForwardingPreserved` of
  that instance must also answer yes, at the start.
- The start hook runs before that answer exists. A route of the default table
  that redirects into a named instance is therefore kept back, and judged and
  seeded with the named instances when BGP is configured. Until then the missing
  prefixes of the default instance are not final either.
- A redirect that is not held is missing in the instance that advertises it, so
  it clears F there and not in the instance that lost the prefix.

One step is enough. No instance passes on a route that is itself a redirect
(`captureLeakSnapshot`, `isNonExportableLocRIBPath`), so no chain of redirects
exists.

**No election while deferred (D30).** `electRoute` asks `isDeferred` first. For a
deferred family it marks the family dirty and elects nothing, whoever called it.
`evaluateReleasesLocked` and `releaseAll` mark a family released before they
reselect it, so the release itself passes. `reselectDeferredFamily` collects the
prefixes of the peers only. It also collects the leaked prefixes and the imported
VPN prefixes from now on, because their elections were refused too.

**When the wait of an instance ends (the completion rule).** An instance is *fed*
by another when its import rules or its import route targets take routes from it.
One rule holds for every instance of a start on which at least one bound is above
zero. The other places of this spec point here.

- `bgp-rib` announces the completion of a family in an instance once that
  instance and each one that feeds it have released the family, and the final
  completion once none of them defers any family.
- An instance whose bound is zero defers nothing, so it counts as having released
  every family from the start. An instance with no `bgp` block has the bound
  zero. Only the feeders of such an instance can keep it waiting. When none of
  them defers, or nothing feeds it, `bgp-rib` announces its final completion as
  soon as it has the bound event.

Without the wait for the feeders, `blue` could finish first, its stale imported
routes would be removed, and the default instance would bring them back a minute
later. `bgp-rib` waits for the release of the feeder, never for the feeder's
announcement, so two instances that feed each other do not wait for ever. Without
the second point nothing would end the wait of an instance with the bound zero:
its stale candidates would hold back a waiting IGP route until the hook's timer.
The main session decided the second point on 2026-12-29.

When the bound of every instance is zero, `bgp-rib` announces nothing, and BGP's
start hook removes the stale candidates
(`### Design: BGP tells bgp-rib the deferral bound over the bus`).

**`fib-kernel` sweeps one instance at a time (D29).** `waitAndSweepStale` runs
`Schedule` of the shared package `internal/component/sysrib/stalesweep`, which keeps
one deadline for each instance. At its start it subscribes to the events, and then
reads `ActiveSelectionDeferralInInstance` for each one of
`networkinstance.GetRegistry().Instances()`, the default one included. A completion
after a `selection-deferred` asks the system RIB for a replay with a token of its
own, and the answer sweeps the tables of the instance: the selected routes come
through the system RIB and can arrive after the completion. One request runs at a
time and serves every instance that completed before it was first sent. It is sent
again every 30 seconds without an answer, and 5 minutes after the completion the
tables are swept without one, with a warning (AC-28). An expired deadline
sweeps the same tables. A table that belongs to no
configured instance goes with the default one. Two events of different instances
must both arrive, and the two events of one instance are read in the order they
were sent: the channels of before held one event and dropped the next, and a
`select` over two channels keeps no order. The labels and the nexthop objects are
swept once, after the last instance, and the refused label sources are replayed
then.

**The bus calls the handlers of one event in the order they subscribed.** Two
handlers in the daemon act on `selection-complete` for the kernel routes: BGP's
start hook removes the stale candidates, and `fib-kernel` asks for the replay whose
answer ends its wait. The hook has to come first. Otherwise the replay can be
answered from a Loc-RIB that still holds a stale candidate, and the route of
another protocol that takes its place is not in the answer. The bus called its
handlers in the order of a Go map, which changes from one event to the next. Now
the in-process handlers of one event run one after the other in subscription order,
a handler that subscribes again goes last, and two concurrent emits are not ordered
with each other. The hook runs before the first plugin phase, so it always
subscribed first. This is a public contract of `ze.EventBus`. It says nothing about
plugins in a process of their own.

**An instance that waited for nothing is swept at `sweep-delay`.** This is the
drafting agent's choice, and the completion rule needs it. `sweepStale` removes
every leftover route of a table, whatever protocol it came from. The completion
of an instance that waits for nothing arrives when BGP starts its peers, before
OSPF, or a BGP peer without graceful restart, can have brought its routes back.
Swept at that moment, the instance would lose routes that `sweep-delay` protects
on a router with no deferral. So `bgp-rib` sends `selection-deferred` only for an
instance that waits, for itself or for a feeder. `fib-kernel` takes a completion
with no `selection-deferred` before it as the end of the noted wait: it sweeps
that instance `sweep-delay` after its own start, or at the answer to a replay
request when that comes later. It cannot tell such an instance from one whose
`selection-deferred` it missed because it started during the wait (AC-33).

**`fib-vpp` follows the same schedule (AC-35).** Before, it removed every stale
route 30 seconds after its start, whatever BGP waited for. Now `fib-kernel` and
`fib-vpp` each run their own `Schedule`, and give it callbacks for what only the
writer can do: ask for a replay (`requestSweepReplay` in `fib-kernel`, `askReplay` in
`fib-vpp`) and remove routes. Both start after `bgp-rib` and `network-instance`,
because the schedule reads the instances once. The `sweep-delay` of `fib-vpp` is fixed
at 30 seconds. It queues routes, so it sends VPP all of them before each sweep.

**A writer that hears nothing of BGP waits for its first replay (AC-35 (e)).** Each
writer sends one replay request as it starts. An instance of which BGP says nothing is
not swept before the system RIB answered that request, 5 minutes at most, and never
before `sweep-delay`. A writer can start long after BGP selected its routes: both of
them after a restart of the plugin (`request plugin restart`, a respawn), and `fib-vpp`
also on `vpp/adopted` or when VPP connects late. No event and no note of BGP tells it
to wait then.

### Design: BGP tells `bgp-rib` the deferral bound over the bus

This too is the drafting agent's choice. The storage owner's answer says whether
the start is a restarting start. The bounds are decided once per start of BGP, in
the reactor, when it arms its own holds: every plugin has declared by then, and
no peer has started. Each instance has its own (D28). It is that instance's
`max-delay` when the operator wrote one, the default when the start is a
restarting start and a peer of that instance declares graceful restart, and
zero otherwise. `ParseUpdateDelay` has to tell an unset `max-delay` from `0`,
which it cannot today. The reactor then publishes one new BGP bus event,
**deferral bound**, with one row for each network instance of the configuration:
its name (left out for the default one), the number of seconds, and whether that
number is the default. An instance with no `bgp` block has a row too, with the
bound zero, because `bgp-rib` is not given the configuration of every such
instance. One event for all, because `bgp-rib` needs every bound to know which
feeders are still deferred and which bound is the longest. It is published once
per start of BGP, although `StartPeers` can run again. An instance that is new to
this start arms nothing. One that this start knew, and that a reload removed and
added again or bound to another table, goes on with the rest of its hold: each
half keeps the end time of its own hold and the neighbors of the start (AC-25).
A bound of zero is published too. `bgp` declares the event in
its sends and `bgp-rib` in its receives, so an internal and a forked `bgp-rib` take it the
same way. `bgp-rib` arms its deferral on the event and no longer reads
`max-delay`. It still reads its static peers from its configuration. The peer
events that follow use the same delivery queue of the same process, so they
arrive after the bound. A `bgp-rib` that never gets the event does not defer
(R-15, R-16); the reactor's own hold does not depend on the event.

When the bound of every instance turns out to be zero although routes were seeded
(the new configuration has no graceful restart left), the hook removes all stale
candidates at that moment. When only some bounds are zero, the completion rule of
`### Design: the same rules in each network instance` covers each instance. The
hook's timer starts at the hook and starts again here, with the longest bound
plus 30 seconds, so a slow start does not use it up.

**`fib-kernel` waits from its first moment.** `fib-kernel` starts before the
bound is known. When its own start ends it reads the deferral of each instance once
(`stalesweep.New`, `ActiveSelectionDeferralInInstance`) and otherwise sweeps
after `sweep-delay`, which the operator may set to `0`, and after the answer to its
first replay request. `fib-vpp` reads the same note in the same way. Today `bgp-rib` notes the
deferral while it is configured, which is early enough inside the daemon and
never happens when it is forked. The bound event comes after every plugin
phase, too late for either. So BGP's start hook, which runs in the daemon before
the first plugin phase, notes the deferral itself, with the call that exists
(`ribevents.NoteSelectionDeferred`):

- It notes one at every start that can defer, whether it seeds routes or not:
  when `max-delay` is above zero, and when `max-delay` is unset on a restarting
  start.
- It judges each instance by its own `max-delay`. When any instance can defer, it
  notes the default instance and every named one
  (`NoteSelectionDeferredInInstance`), because a fed instance waits for another.
- The value is the longest `max-delay` of these instances, or the default bound
  where it is unset, plus the 30 seconds of the hook's own timer. Whenever it
  notes one, the hook also subscribes to the completion events and arms that one
  timer. An event ends the wait, and clears the note, of its own instance.
- The hook clears the note of an instance at its `SelectionComplete`, and every
  note when the bound of every instance is zero, when its timer fires and when it
  is stopped. A forked `bgp-rib` cannot clear a value of the daemon. An internal one
  also notes the wait when it sends `selection-deferred`, and clears that note at
  the completion.

There is no moment, from the start of `fib-kernel` on, in which a start that can
defer looks to it like one that does not. When every bound turns out to be zero
after `fib-kernel` read the note, its first timer stays the longer one, so
leftover routes are swept later than `sweep-delay` that once (R-21).

`selection-deferred` and `selection-complete`, which `bgp-rib` publishes for
`fib-kernel` and `fib-vpp`, keep their form. `selection-complete` has three more
readers now: `fib-vpp`, BGP's start hook, and the reactor, whose own hold also waits
for it (child 2).
`selection-deferred` now follows the bound event.
In every instance it carries the same value: the longest bound of all instances
of this start, plus the same 30 seconds, as the note does. `fib-kernel`
and `fib-vpp` read it, both through `stalesweep.Schedule`, which restarts the deadline of that instance with that value plus
`sweep-delay`: with `sweep-delay 0` and the bare bound, the sweep and the release
at the bound would fall due at the same moment.

The instance's own bound would be too short for a fed one. Example: `blue` has
`max-delay 30` and imports from the default instance, whose bound is 120. Table
1001 would be swept after about 60 seconds with `sweep-delay 0`, and after 90 with
its default of 30, while `blue` can complete at 120. Its prefixes would have no
kernel route in between. The deadline is only the
fallback for a completion that never comes. A normal sweep follows the completion
of the instance, so the longer fallback costs nothing in normal operation. The
main session decided this on 2026-12-29.

A second start of BGP in the same daemon run needs no note, because `fib-kernel`
marks routes as stale only at its own start.

This also corrects a defect found while reading for the design. `installConfig`
arms the deferral at every accepted configuration, so a reload that adds
`max-delay` makes `bgp-rib` stop selecting in the middle of a run. The feature
page says the opposite: "The deferral is armed once per daemon start, and a
reload does not arm it again." (`docs/features/bgp-protocol.md`). With the event,
only the start of BGP's peers arms it.

What the operator writes stays as it is:

| Configuration | Cold start | Restarting start |
|---------------|------------|------------------|
| no `update-delay` | no wait | up to the default bound, 120 seconds (D27) |
| `bgp { update-delay { max-delay 60; } }` | up to 60 seconds | up to 60 seconds |
| `bgp { update-delay { max-delay 0; } }` | no wait | no wait |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - process boundary, shared machinery
  → Constraint: `bgp-rib` and `sysrib` run internal or forked, so deferral release reaches the daemon over the EventBus and the stale mark crosses the `route-view` RPC; a planned restart is authorized through the live database owner's restart-marker operations, never a raw file or a store key
- [ ] `internal/core/rib/README.md`, `internal/core/bgp/README.md` - `internal/core/rib/locrib`, `internal/core/bgp/ribevents`
  → Constraint: `internal/core/` imports no component or plugin, so the stale mark and its sweeps on the Loc-RIB name a source id, never BGP; the restart record lives beside `database.lock` so a copied database authorizes nothing
- [ ] `internal/component/config/README.md` - `internal/component/config/storage`
  → Constraint: `config` holds zero BGP imports; the storage owner stores opaque bytes for the restart owner
- [ ] `internal/component/sysrib/README.md`, `internal/plugins/fib/README.md`, `ai/rules/platform-linux.md` - `sysrib`, `fib-kernel`, kernel route ownership
  → Constraint: protocols never write the kernel; the proof reads the Linux kernel route table inside QEMU, never a backend mock alone
- [ ] `internal/component/bgp/README.md`, `docs/architecture/bgp/README.md`, `internal/component/bgp/plugins/rib/README.md` - `bgp/config`, `bgp/plugin`, `bgp/plugins/rib`
  → Constraint: BGP compiles out with `ze_bgp`, so no always-on package imports it; `bgp-rib` reaches the daemon through the bus only
- [ ] `internal/component/plugin/README.md`, `pkg/plugin/README.md` - `pkg/plugin/rpc`, `plugin/registry`, `plugin/server`
  → Constraint: a JSON tag in `rpc` is wire, so the stale mark is one added optional field; `plugin/registry` and `plugin/server` name no BGP type, so the pre-tier hook is a generic `Registration` field
- [ ] `docs/architecture/hub-architecture.md` - daemon start and stop wiring
  → Constraint: the hub carries no BGP knowledge and is not changed: its existing restart-preparation call is enough, because BGP reads the running configuration from its own reactor
- [ ] `internal/test/README.md`, `docs/architecture/testing/ci-format.md` - test fixtures and `.ci` tests
  → Constraint: a `.ci` that needs a Linux kernel feature carries `option=needs-linux` and runs in the QEMU VM; a compiled fixture returns an error when an assertion fails
- [ ] `docs/architecture/storage-backends.md` - "BGP graceful-restart permission", Design decisions, Facts
  → Decision: the marker stays beside the database, outside the restorable key space, and a backup never arms another router; the retained-routes record follows the same rule
  → Constraint: publication is stage, sync, rename, directory sync; only an accepted private restore carries the local permission across replacement of the database directory
- [ ] `docs/architecture/rib/unified-locrib.md` - the Loc-RIB as the one selection authority
  → Decision: internal and forked `sysrib` behave identically, and cross-protocol selection belongs to the daemon's Loc-RIB alone
- [ ] `docs/architecture/api/commands.md` - Design decisions, restart marker row of 2026-12-01
  → Constraint: a restart whose marker cannot be persisted is refused and the daemon and peers keep running
- [ ] `docs/architecture/plugin/plugin-relationships.md` - startup tiers
  → Constraint: `bgp-rib` starts in the first tier and `bgp`, `rib`, `ospf` and `isis` start together in the next, so seeding inside BGP's own start races the IGPs

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4724.md` and `standards/rfc/full/rfc4724.txt` Section 4.1
  → Constraint: `RFC4724-4.1-1` (retain the forwarding state of Loc-RIB routes), `RFC4724-4.1-2` (mark it stale), `RFC4724-4.1-3` (no difference between stale and other state in forwarding), `RFC4724-4.1-6` (update forwarding state and remove the remaining stale state after route selection)
  → Constraint: `TestRFC4724RestartingSpeakerForwardingState` (`internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go`) was edited once, in commit `d55662dc60`, with the approval of an independent test judge. Every assertion stays. D7's proofs are new tests

**Key insights:**
- The Loc-RIB is the one cross-protocol selection authority for internal and forked `sysrib`, so the retained BGP route has to be a candidate there. A candidate that wins there means `sysrib` sends no install for the losing IGP route, and `fib-kernel` is not asked to replace anything.
- The retained routes are host-local state of one planned restart. They ride the restart marker: same owner, same place, same single consumption. A store key would travel in a backup and seed another router's Loc-RIB.
- A kernel that booted again holds none of the routes the record describes. The record carries the kernel boot identity, and a start on another boot seeds nothing while the marker still sets the Restart State bit.
- `ribevents.ActiveSelectionDeferral` is a process-local value a forked `bgp-rib` cannot set in the daemon, so BGP's start hook, which runs in the daemon, sets it before the first plugin phase and clears it. The release is coordinated on the bus and bounded by a timer the daemon derives from the deferral bound of this start (D13).
- An unprogrammed stale winner is safe only over a kernel that holds the route, so the kernel is asked at the stop and again at the start.
- Neither FRR 10.7.1 nor BIRD 3.4.1 detects its own restart: FRR sets R for 120 seconds after any start, and after a start with `-K` until the restart is complete, and BIRD while it recovers from a start with `-R`. Neither checks the kernel before it claims preserved forwarding (`docs/architecture/testing/interop.md`, Facts). There is no behavior of theirs to copy for D15 or for the seeding.

## Current Behavior (MANDATORY)

**Source files read (at HEAD on 2026-12-07, names and record format checked again on 2026-12-29):**
- [ ] `internal/core/rib/locrib/candidate.go` - `Path` carries the selection and forwarding fields and `Hidden`; `Equal` compares them; `key` is `(Source, Instance)`. It has no stale mark
- [ ] `internal/core/rib/locrib/entry.go` - `selectBest` orders by `AdminDistance` then `Metric` and skips invalid and hidden paths
- [ ] `internal/core/rib/locrib/manager.go` - `Insert`, `InsertForward`, `Remove` and `RemoveBatch` are the only ways a path enters or leaves; `TableSet` (`table_set.go`) holds one such Loc-RIB for each route table; no call inserts a stale path or removes every path of one source
- [ ] `internal/core/rib/locrib/distance.go`, `internal/core/rib/locrib/policy.go` - `resolvedDistance` ranks a BGP path as `ebgp` or `ibgp`; `Reselect` re-judges each stored path from `producerPath`, which copies the whole path and restores only the chain-settable fields
- [ ] `internal/core/bgp/ribevents/ribevents.go` - declares `SelectionDeferred` and `SelectionComplete`; no per-family completion event; `ActiveSelectionDeferral` reads a process-local map under a mutex, which holds one value for each network instance, and answers for the default instance; `ActiveSelectionDeferralInInstance` answers for a named one
- [ ] `internal/component/bgp/plugins/rib/selection_deferral.go`, `internal/component/bgp/plugins/rib/config_tx.go`, `internal/component/bgp/plugins/rib/register.go` - `arm` runs whenever `max-delay` is above zero; `evaluateReleasesLocked` marks every known family released but hands only dirty families to `reselectDeferredFamily`; `releaseAll` walks only dirty families; `reselectDeferredFamily` publishes the family's best changes before it returns; `emitSelectionComplete` fires once all families are released; `ribBusSends` declares the two existing selection events
- [ ] `internal/component/config/storage/restart_marker.go`, `internal/component/config/storage/restart_record.go`, `internal/component/config/storage/restart_recovery.go` - `RestartMarkerStorage` offers `ReserveRestartMarker`, `PrepareRestartMarker` and `ConsumeRestartMarker` for the default route table, and `PrepareRestartMarkerTables` and `ConsumeRestartMarkerTables` for several; the record is a 4 KiB checksummed file pair `database.gr-state` and `database.gr-stage` beside `database.lock`, in the format `ZGR2` since `0e10f94624`: a mode, a sequence, the database tree identity, the time of the restart, a recovery identity, and one restart window in seconds (at most 4095) for the default route table and for each VRF table, 1000 to 1999, with the last 1990 payload bytes unused; an intact record of another format version is reported and the start is cold; consumption publishes a cold record before it returns a grant and refuses a record of another tree; `replaceRestartTree` rebinds the record of an accepted restore to the new tree and discards every other
- [ ] `internal/component/config/infra/bgp.go`, `cmd/ze/hub/infra_setup.go` - `GRMarkerHooks` holds `Reserve` and `Prepare`, taking the accepted capabilities, the store and a recovery identity; the hub installs reserve, prepare, restart and reboot together through `SetCapabilityRestartLifecycle`
- [ ] `internal/component/plugin/server/daemon_restart.go` - `acceptStop` runs the restart preparation for a restart, a reboot and a restore, never for a shutdown, and refuses the stop when it fails
- [ ] `internal/component/plugin/types.go` - the reactor's `GetConfigTree` returns the running map of the whole configuration, which `SetConfigTree` replaces after a successful reload
- [ ] `internal/component/bgp/config/register.go`, `internal/component/bgp/config/loader.go` - `prepareGRMarker` arms the marker with the longest declared restart time of each network instance, in that instance's route table (`grRestartTables`), and writes nothing when all are zero; `createReactorFromCoordinator` consumes the marker through `readGRMarker` while BGP itself starts, and records `RestartUntil` and `ForwardingStatePreserved` on the reactor; failures are reported under `doctor-bgp-gr-marker`
- [ ] `internal/component/bgp/grmarker/grmarker.go` - translates the restart window into the R and F bits; it no longer reads or writes a marker
- [ ] `internal/component/bgp/plugin/register.go` - the BGP registration declares `Receives`, `Dependencies` and `StartAfter`; it declares no hook that runs before the plugin tiers. When a named network instance has a `bgp` block, `consumeStartupGRMarkers` consumes the marker here for every route table, before the reactor is built, and `applyStartupGRMarkers` hands each instance its deadline
- [ ] `internal/component/plugin/registry/registry.go` - `Registration.BootEffect` runs once at daemon start; `PreservesForwardingState` answers `ForwardingStatePreserved(tree)` from the whole lowered configuration
- [ ] `internal/component/plugin/server/startup.go`, `cmd/ze/hub/main.go` - `runPluginStartup` resolves the selected phases and starts them with `runPluginPhase`; `RunBootEffects` is called from the hub after the plugin server is started, so a boot effect runs too late to seed a table the first tier reads
- [ ] `pkg/zefs/keys.go` - holds no graceful-restart key: the marker left the restorable key space
- [ ] `pkg/plugin/rpc/route_view.go` - `RouteViewPath` carries every selected-path field over the `route-view` RPC; it has no stale field
- [ ] `internal/component/sysrib/route_view_path.go`, `internal/component/sysrib/projection_path.go`, `internal/component/sysrib/route_view_forwarding.go` - `routeViewCopyEntry` writes a `locrib.Path` to the wire, `projectionPath` reads it back, `prepareRouteViewSelectedMetadata` builds the `protocolRoute`
- [ ] `internal/component/sysrib/sysrib.go`, `internal/component/sysrib/fibimport.go` - `recomputeForwarding` emits an Add for a new winner, declines an `osInstalled` or withheld winner through `recordOSInstalledWinner` and `recordWithheldWinner`, and treats an unchanged winner as a no-op; `cascadeRecompute`, `trackNextHopGroup`, `applyFIBImport` and `fibStateChange` guard `osInstalled` and FIB permission, and nothing guards a winner the kernel already holds from a previous run
- [ ] `internal/plugins/fib/kernel/fibkernel.go`, `internal/plugins/fib/kernel/backend_linux.go`, `internal/plugins/fib/kernel/register.go` - `startupSweep` records every surviving route, by prefix and table, in `retained` and `staleRoutes`; `ownsSlotLocked` lets an install replace a stale slot; `replaceOwnedRoute` then removes the superseded entry; `waitAndSweepStale` sweeps on `SelectionComplete` or its own timer; `preservesForwardingState` answers from `flush-on-stop`
- [ ] `internal/plugins/traffic/netlink/snapshot_linux.go` - `currentBootID` reads `/proc/sys/kernel/random/boot_id` and binds a saved qdisc snapshot to one kernel boot
- [ ] `internal/component/bgp/reactor/instance.go`, `internal/component/bgp/reactor/update_delay.go`, `internal/component/bgp/reactor/register_peer_start.go` - `instanceBGPConfig` has a setting `UpdateDelay` and a hold `updateDelay` of its own, and nothing arms the hold of a named instance; each of `holdOrStartInitialRoutes`, `startInitialRoutes`, `updateDelayPeerDown`, `updateDelayEndOfRIB` and the `replaceExpected` call of a corrected peer reads the one hold of the reactor; `UpdateDelayStatusInInstance` already reports by instance
- [ ] `internal/core/networkinstance/forwarding_preserved.go`, `internal/component/iface/instance_startup_state.go` - `InstanceForwardingPreserved` answers yes only when the VRF device existed with its table when Ze first placed it; a device that Ze made, or made again for another table, answers no, and so does an unknown instance or the default one
- [ ] `internal/component/bgp/plugins/rib/rib_bestchange.go`, `internal/component/bgp/plugins/rib/rib_vrf_runtime.go` - `electRoute` is the one door of every election and does not ask `isDeferred`; it hands the winner to the leak and L3VPN projections; `ribPlugin` holds one `RIBManager` for each instance with a `bgp` block, in one process, and `installConfig` arms the deferral of each from its own configuration

**Behavior to preserve:**
- A cold start installs IGP and BGP routes at once, as today, unless the operator set `max-delay` above zero. Any start that seeds no stale candidate (a cold start, no valid retained-routes record, `flush-on-stop` true or `max-delay 0`) installs IGP routes at once; whether its BGP routes wait is decided by D13 alone.
- During deferral, a prefix with no stale candidate takes an IGP or static route at once, and so does a prefix whose stale candidate loses on administrative distance.
- `max-delay` above zero holds on every start, cold ones included, and `max-delay 0` holds on none. `establish-wait` without a `max-delay` stays refused.
- The marker's own behavior: reservation, the refusal of a restart whose marker cannot be persisted, and single consumption. The Restart State bit changes as D14 and D15 say. This spec itself changes no Forwarding State bit. The parent's D11 and D16 decide it for each family of code 64 and code 71 (`forwardingStateKept`): the grant is unexpired, every FIB writer of the family that runs keeps its routes, the record is valid, no recorded prefix of its forwarding table is missing, and the wait of the family still runs, and the end of the other family of that table removed no route of the last run. A restarting start with no grant therefore sends F clear, except for a family under `forwarding-state-always`.
- `fib-kernel`'s `startupSweep`, `staleRoutes` and `retained` are untouched. `TestRFC4724RestartingSpeakerForwardingState` keeps every assertion: commit `d55662dc60` edited it with the approval of an independent test judge. On a router with no named instance `waitAndSweepStale`, through `stalesweep.Schedule`, keeps the one deadline it has today. It sweeps no earlier than the answer to its first replay request when BGP says nothing (AC-35 (e)), and after the completion it waits for the answer to its replay request (AC-28); with one, D29 changes it too.
- The Forwarding State input of a named instance: `applyStartupGRMarkers` (`internal/component/bgp/plugin/register.go`) sets it through `Reactor.SetInstanceRestartMarker`, as today. It reads whether any family is kept by every FIB writer of it, and `InstanceForwardingPreserved`.
- Internal and forked `sysrib`, and internal and forked `bgp-rib`, select and forward identically.

**Behavior to change:**
- After a planned restart that preserved forwarding state, the previous run's selected BGP paths are stale candidates in the Loc-RIB until BGP's deferred selection replaces or removes them.
- `sysrib` writes nothing to the FIB for a stale winner it has not programmed, and follows the Loc-RIB when the stale candidate is replaced or removed.
- A planned restart withdraws no BGP route from the kernel through its own session closes, and records and seeds only prefixes the kernel holds.
- D13: a restarting start with `max-delay` unset defers route selection and its first advertisement up to the default bound.
- D14: every restarting start sets the Restart State bit, whatever the Restart Time, until the peer's session is first Established in this run.
- D15: a start after any stop that was not a planned restart (a crash, a kill, a power loss, `SIGTERM`, `request shutdown`) is a restarting start when BGP ran with graceful restart before, with the Forwarding State bit clear.
- The first timer of `fib-kernel`'s stale sweep allows for the deferral at every start that can defer, whatever `sweep-delay` is and whether `bgp-rib` is internal or forked, because BGP's start hook notes the deferral before the first plugin phase.
- `bgp-rib` arms its deferral on the bound BGP publishes, once per start of BGP's peers. A reload that changes `max-delay` no longer arms one in the middle of a run.
- D28: `bgp update-delay` of a named instance holds that instance's peers, and the default instance's holds no peer of a VRF.
- D29: the end of the deferral in one instance sweeps the stale kernel routes of that instance only.
- `fib-vpp` removes the stale routes of a VPP that kept running by the same schedule as `fib-kernel`, and no longer 30 seconds after its start whatever BGP waits for (AC-35).
- A FIB writer that hears nothing of BGP for an instance sweeps it no earlier than the answer to the writer's first replay request, 5 minutes at most (AC-35 (e)).
- An instance with the bound zero, beside one with a bound above zero, is completed by `bgp-rib` too: at once, or when the instances that feed it have released. `fib-kernel` sweeps it no earlier than `sweep-delay` when it waited for nothing.
- `selection-deferred` carries the longest bound of all instances of the start plus 30 seconds, not the instance's own `max-delay`.
- D30: no import, leak or AIGP change elects a route of a deferred family.
- The retained routes of a VRF compete in its own Loc-RIB as those of the default table do, unless its device or table was made anew.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Modes of the marker record | `internal/component/config/storage/restart_record.go` `restartMarkerRecord`; `restart_marker.go` `ConsumeRestartMarkerTables` | A record is cold, local, pending restore or restored. Consumption publishes a cold record before it answers | Extends (D14, D15): a fifth mode, running, with no expiry and no routes. Consumption publishes running in place of cold, for a cold record too, and answers whether BGP ran before |
| Marker reservation at each publication of capabilities | `internal/component/bgp/config/register.go` `reserveGRMarker`; called through `SetCapabilityRestartLifecycle` when `publishCapabilities` runs (`internal/component/plugin/server/capability_observer.go`), at every declaration, reload and release of a plugin | Makes sure a marker could be written later, whenever a peer declares graceful restart. It keeps an intact pair and builds a missing or damaged one, cold | Extends: the pair it builds is running, not cold. An intact pair is still left alone. The plugin server and the hub are unchanged. Peers start after every plugin phase, so the record is durable before the first OPEN |
| Orderly end of BGP | `internal/component/bgp/reactor/reactor.go` `Stop`, `StopForRestart` | `Stop` sends each peer a NOTIFICATION within the shutdown budget and logs an overrun. `StopForRestart` closes in silence | `Stop` is unchanged, and writes no record. Extends `StopForRestart`: it first makes the daemon's Loc-RIB refuse later changes of BGP. It writes no record: the preparation already did |
| Ze's own routes in the kernel | `internal/plugins/fib/kernel/backend_linux.go` `listZeRoutes`; `internal/component/plugin/registry/registry.go` `Registration.PreservesForwardingState` | One netlink listing of every protocol-250 route outside the MPLS push-context tables, read by `startupSweep`. The registry asks each plugin whether it keeps routes, from configuration | Extends: a sibling registry question, `ForwardingStateHeld`, which `fib-kernel` answers from that listing, at the stop and at the start |
| Why Ze stopped last time | `last_stop.go`, key `meta/plugin/last-stop` | Remembers the reason of an accepted stop | Does not apply: nothing writes it on a kill, and it lives in the key space a backup copies |
| Bus events between BGP and `bgp-rib` | `internal/component/bgp/plugin/register.go` `bgpBusSends`; `ribBusReceives` and `dispatchReplayRequest` in `internal/component/bgp/plugins/rib`; `internal/component/plugin/server/dispatch.go` `deliverEventCapturedInInstance` | `bgp-rib` takes declared bus events, internal and forked, through the queue that also carries its peer events | Extends with one declared event, the deferral bound |
| Arming of the two waits | `internal/component/bgp/reactor/update_delay.go` `updateDelayHold.arm`; `internal/component/bgp/plugins/rib/config_tx.go` `installConfig` | Each reads `max-delay` from its own configuration. The second also arms on a reload | Extends the first, which takes the bound from the start hook. Replaces the second: the event arms the deferral |
| Peer-up notification of a session | `internal/component/bgp/reactor/peer_up_delivery.go` `peerUpDelivery`; `update_delay.go` `runHeldPeerUpDelivery`; `peer_session_end.go` `sessionDown`; `peer_removal.go` `completeRemovals` | Tells the plugins that a session is up. A startup hold keeps it back until the release, and a session that ended meanwhile gave none | Extends (D13): one claim lets the FSM callback, the release or the end of the session deliver it, once (`deliverPeerUp`, `settlePeerUp`). `sessionDown` settles it before the down. `completeRemovals` waits for one that is being delivered, and the kept up of a removed peer is dropped |
| Process-local deferral value | `internal/core/bgp/ribevents/ribevents.go` `NoteSelectionDeferredInInstance`, `ClearSelectionDeferredInInstance`, `ActiveSelectionDeferralInInstance`, and the forms for the default instance | Tells `fib-kernel`, which only runs in the daemon, that an internal `bgp-rib` is deferring. It holds one value for each instance | Extends its callers, not the value: BGP's start hook also notes the longest deferral plus 30 seconds before the first plugin phase, for the default instance and every named one, and clears each. `stalesweep.Schedule` reads each, for `fib-kernel` (D29) and for `fib-vpp` (AC-35). It cannot carry the bound to a forked `bgp-rib`, so the bus event does |
| Restart marker owned by the storage owner | `internal/component/config/storage/restart_marker.go` `RestartMarkerStorage`; `internal/component/config/storage/restart_record.go` `restartMarkerRecord`; `docs/architecture/storage-backends.md`, "BGP graceful-restart permission" | Keeps one router's restart permission in a private file pair beside `database.lock`, bound to the database tree, consumed once | Extends: the record names one more private file, the retained routes, by digest and length; prepare takes the bytes and consume returns them with the grant. Only the calls for all tables stay (`PrepareRestartMarkerTables`, `ConsumeRestartMarkerTables`); the two for the default table alone go. No second owner, place or lifecycle is added |
| Restart preparation seam | `internal/component/config/infra/bgp.go` `GRMarkerHooks`, `PrepareGRMarker`; `cmd/ze/hub/infra_setup.go` `SetCapabilityRestartLifecycle`; `internal/component/plugin/server/daemon_restart.go` `acceptStop` | Runs BGP's marker preparation before a restart, reboot or restore is accepted, and refuses the stop when it fails | Reuses unchanged: BGP's preparation, already called there, also records the routes. It reads the running configuration from the reactor BGP built (`GetConfigTree`), so the seam carries nothing new |
| Marker consumption at BGP start | `internal/component/bgp/config/loader.go` `readGRMarker`, `consumeGRMarker`; `internal/component/bgp/plugin/register.go` `consumeStartupGRMarkers`, `applyStartupGRMarkers` | Consumes the marker while the BGP plugin builds its reactor, in the second startup tier. The second pair does it, for every route table, when a named network instance has a `bgp` block | Replaces both pairs for the first reactor of a daemon run: consumption moves before the first tier, and that reactor takes what was consumed. `applyStartupGRMarkers` stays the place where a named instance gets its deadline, and also seeds it. A later reactor of the same run asks the storage owner when it is built. One consumption per start of BGP remains |
| Forwarding-state prediction | `internal/component/plugin/registry/registry.go` `ForwardingStatePreserved`, `Registration.PreservesForwardingState` | Answers from configuration whether a forwarding plugin keeps its routes after ze stops | Uses it at stop (running configuration) and at start, and changes nothing in it here. Since the parent's D16 the caller names the FIB writers that run: `registry.LoadedPlugins` at the stop, `FIBWritersThatWillRun` at the start. One that Ze loads itself, for `static`, OSPF, IS-IS, LDP, RSVP-TE or `bgp-epe`, counts as a written one, and `fib-kernel` answers with its defaults when no block is written |
| Kernel boot identity | `internal/plugins/traffic/netlink/snapshot_linux.go` `currentBootID`; `docs/architecture/storage-backends.md`, Facts | Binds a saved qdisc snapshot to the kernel boot that it describes | Extends the same rule to the retained routes: the record carries the boot identity and is ignored on another boot. BGP reads the file itself, because a BGP package cannot import a traffic backend |
| Unified Loc-RIB selection | `internal/core/rib/locrib/manager.go` `RIB.Insert`, `Remove`; `internal/core/rib/locrib/entry.go` `selectBest`; `internal/core/rib/locrib/distance.go` `resolvedDistance`, `Reselect` | Selects across protocols by distance then metric for internal and forked `sysrib` | Extends: a stale mark on `Path`, an insert that sets it, and a removal of every stale path of one source, for one family or all. Selection itself is unchanged |
| Selected routing view | `pkg/plugin/rpc/route_view.go` `RouteViewPath`; `internal/component/sysrib/route_view_path.go` `routeViewCopyEntry`; `internal/component/sysrib/projection_path.go` `projectionPath` | Carries the selected path from the daemon's Loc-RIB to a forked `sysrib` | Extends: one optional `stale` field, written and read at those two sites |
| `sysrib` winners Ze does not program | `internal/component/sysrib/sysrib.go` `recordOSInstalledWinner`; `internal/component/sysrib/fibimport.go` `recordWithheldWinner`, `trackNextHopGroup`, `fibStateChange` | Records a best route without an install, and keeps it out of next-hop tracking, cascades and the permission sweep | Extends: an unprogrammed stale winner is a third such state, declined at the same five sites |
| Selection deferral and its bus events | `internal/component/bgp/plugins/rib/selection_deferral.go` `evaluateReleasesLocked`, `releaseAll`, `reselectDeferredFamily`, `emitSelectionComplete`; `internal/core/bgp/ribevents/ribevents.go` `SelectionComplete` | Holds selection per family, reselects dirty families on release and announces the end of deferral | Extends: every released family, dirty or route-less, is announced in a per-family event after its reselection. An instance that never armed (`arm` refuses a bound of zero) is announced as complete too, by the completion rule of `### Design: the same rules in each network instance`. `emitSelectionDeferred` carries the longest bound of all instances plus 30 seconds |
| Boot effect of a registration | `internal/component/plugin/registry/registry.go` `Registration.BootEffect`; `cmd/ze/hub/main.go` `RunBootEffects` | Runs a plugin's own boot work once per daemon start, after the plugin server is started | Does not apply: it runs after the first tier started. A sibling field, `BeforeStart`, runs before the first tier and follows the same shape |
| Stale retention in `fib-kernel` | `internal/plugins/fib/kernel/fibkernel.go` `startupSweep`, `waitAndSweepStale`, `ownsSlotLocked` | Keeps the previous run's routes and sweeps the unrefreshed ones after `SelectionComplete` | Reuses the retention untouched: with the stale candidate winning in the Loc-RIB, no install arrives for the losing IGP route, and the deferral it reads at its start is the one BGP's start hook noted. Extends `waitAndSweepStale`, whose timing is now `Schedule` of `internal/component/sysrib/stalesweep`, shared with `fib-vpp`: one deadline and one sweep for each instance (D29), its events read in the order sent, no sweep before the answer to its replay request, and none before `sweep-delay` for an instance that waited for nothing |
| Replay of the system RIB | `internal/component/sysrib/route_view_worker.go` `replay`; `internal/component/sysrib/events/events.go` `ReplayRequest`, `ReplayComplete`, `NewReplayToken` | A FIB writer asks for every selected route with a token, and `replay-complete` carries the token back | Extends: the answer follows every change that the Loc-RIB took before the request (AC-29), and every writer takes its token from one counter. `fib-kernel` uses it as the sign that the selected routes were passed on (AC-28) |
| In-process handlers of the event bus | `internal/component/plugin/server/engine_event.go` `dispatch`; `pkg/ze/eventbus.go` `EventBus.Subscribe` | Calls each handler of an event once, in the order of a Go map | Extends the contract: the handlers of one event run in the order they subscribed |
| Whether a VRF outlived the restart | `internal/core/networkinstance/forwarding_preserved.go` `InstanceForwardingPreserved`; `internal/component/iface/instance_startup_state.go` `instanceStartupTracker.recordStartup` | Answers whether the device existed with its table when Ze started. Unknown is no | Uses it as it is, for the Forwarding State input as today and now also before a route of that instance is seeded |
| Hold of each instance | `internal/component/bgp/reactor/instance.go` `instanceBGPConfig.updateDelay`; `internal/component/bgp/config/update_delay.go` `ParseUpdateDelay` | The setting is parsed and shown for each instance, and only the default one is armed | Extends (D28): each instance's hold is armed. No second hold type |
| Election in `bgp-rib` | `internal/component/bgp/plugins/rib/rib_bestchange.go` `electRoute`; `isDeferred` | Every reselection ends in `electRoute`. Two of its callers ask `isDeferred` first | Extends (D30): `electRoute` asks, so a caller cannot forget |
| Routes between instances | `internal/component/bgp/plugins/rib` `projectLeakChange`, `applyDefaultVPNBestSnapshot`, `installImportedRouteInVRF` | Projects the best routes of one instance into another as soon as they change | Reuses unchanged. `bgp-rib` reads the same rules to know which instance feeds which |
| Redirect to another route table | `internal/plugins/fib/kernel/nexthop_linux.go` `buildRouteEncap`, `nextTableEncap`, `routeHasNextTableEncap`; `internal/component/sysrib/sysrib.go` `resolveMemberChecked` | A route with a table and no next hop is programmed as a second lookup in that table. Nothing checks that the table still holds the prefix | Extends the held question alone: a redirect is held only when the table it names forwards the prefix. How it is programmed is unchanged |
| Kernel proof of a restart in a `.ci` | `test/ldp/restart-keeps-bgp-route-at-push-slot.ci`; `internal/test/fixture/ldp_label_ownership_linux.go` | Drives a restart in network namespaces under QEMU and reads the kernel routes | Extends: two new `.ci` tests and one fixture of the same shape, restarting through the real `request restart` |

## Design documents

This spec changed some of these pages. A row marked "page this spec changes" quotes
the page as it stands now. What the page said before, and why this design departed
from it, is in `### Documents departed from`.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Code that only works internal is broken." | agrees | Release reaches the daemon over the EventBus and the stale mark crosses the `route-view` RPC, so internal and forked `bgp-rib` and `sysrib` behave alike |
| `ai/doors/system.md` | Shared machinery you use rather than rebuild | the door every change reads | "Use the live database owner's restart-marker operations." | agrees | The retained routes are written and consumed through those operations, in the same private place |
| `docs/architecture/storage-backends.md` | BGP graceful-restart permission | subsystem `internal/component/config/storage`; page this spec changes | "A backup copies keys inside the database. None of these files travels with it." | agrees | The retained-routes file is a third private file beside `database.lock`, named by the record, and travels with no backup |
| `docs/architecture/storage-backends.md` | Facts | fact the design rests on | "Linux exposes `/proc/sys/kernel/random/boot_id`, a read-only random string the running kernel generates once, so a value that differs from a recorded one shows the kernel has booted again since the record was written." | agrees | The record carries the boot identity, and a start on another boot seeds no stale route |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "A backup never arms another router" | agrees | The retained routes are never under a store key: the marker record names them, so only the router and database tree that recorded the restart can consume them, once. This replaces the earlier plan of a `meta/bgp/retained-routes` key, which a restored backup would have carried to another router |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active saved filter records" | agrees | The record is no restore input and holds no filter record; a configuration restore reads and writes none of it |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "stage the selected configuration with its filter inputs" | agrees | Live restore staging is untouched; the retained routes follow only an accepted full-store restore, with the marker that names them |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | Marker reservation and the refusal of a restart whose marker cannot be persisted are unchanged. The retained routes are written before the marker is published; when that write fails the marker is still published, without them, the failure is reported, and the next start seeds nothing. No acknowledgement follows a failed marker publication |
| `docs/architecture/behavior/peer-lifecycle.md` | The startup convergence hold | page this spec changes | "The reactor decides the bound of every instance once for each start of BGP" | agrees | D13 and D28. Before, an absent `max-delay` armed nothing. See `### Documents departed from` |
| `docs/architecture/behavior/peer-lifecycle.md` | Design decisions | decision of 2026-09-18 | "We will not wait for peers to have sent us EOR for sending ours." | agrees | D13 makes the route selection wait for the neighbors after a restart of Ze, because `RFC4724-4.1-5` asks for it, and Ze's own End-of-RIB leaves after that selection. The row's "It forbids" cell leaves this wait alone. A cold start waits only when the operator wrote a `max-delay` above zero (AC-12, AC-19 (a)), and the same cell leaves that hold alone too: the commit of the decision (`9c93f82bb4`) says of `establish-wait`, the early deadline of the same hold, that it "is untouched: it is a configured, opt-in RFC 4724 Section 4.1 deferral". That the same holds for `max-delay` is the reading of this spec. At a cold start without `max-delay` nothing waits, and no process that only creates routes is waited for |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "Proactive dataplane drift sweep interval is configured by YANG leaf" | agrees | Adds no drift sweep and no YANG node |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "drift checks compare `missing`, `extra`, and `mismatch`" | agrees | Changes no drift check. The start hook asks once whether the kernel still holds the recorded routes, and that is not one |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "Dataplane drift checks use one subsystem name per dataplane owner" | agrees | Registers no drift subsystem |
| `docs/features/bgp-protocol.md` | Startup convergence hold (`update-delay`) | page this spec changes | "When `max-delay` is not written, Ze holds after a restart of BGP for at most 120 seconds, when a peer has graceful restart, and does not hold at its first start." | agrees | D13 and D27. Before, an absent `max-delay` held nothing. See `### Documents departed from` |
| `docs/guide/configuration.md` | Startup Convergence Hold (`update-delay`) | page this spec changes | "0 disables the hold. When it is not written, Ze holds after a restart only (below)" | agrees | D13. Before, 0 was the default. See `### Documents departed from` |
| `docs/guide/graceful-restart.md` | The Two Bits Ze Sets at Connection Time | page this spec changes | "Each peer with graceful restart gets it in every OPEN until its session is Established again." | agrees | D14 and D15. Before, the Restart State bit followed a window. See `### Documents departed from` |
| `docs/guide/graceful-restart.md` | The Two Bits Ze Sets at Connection Time | page this spec changes | "If it read the marker and could not save that it was used, the restart is known: the Restart State bit is set and the Forwarding State bit stays clear." | agrees | D15, AC-14 (i). Before, both bits stayed clear. See `### Documents departed from` |
| `docs/architecture/storage-backends.md` | BGP graceful-restart permission | subsystem `internal/component/config/storage`; page this spec changes | "At startup BGP can use an unexpired permission once, after the owner durably publishes a running record in its place." | agrees | D15. Before, the start and the reservation published a cold record. See `### Documents departed from` |
| `docs/architecture/storage-backends.md` | BGP graceful-restart permission | subsystem `internal/component/config/storage`; page this spec changes | "When the running BGP configuration enables graceful restart, the live database owner reserves two 8 KiB files beside `database.lock`." | agrees | Before, the files had 4 KiB each, and there was no third one. See `### Documents departed from` |
| `docs/architecture/storage-backends.md` | BGP graceful-restart permission | subsystem `internal/component/config/storage`; page this spec changes | "A window is `0..16781310` seconds, and `0` means no restart window." | agrees | The `ZGR3` record. Before, `ZGR2` held at most 4095 seconds for each table. See `### Documents departed from` |
| `docs/architecture/storage-backends.md` | BGP graceful-restart permission | subsystem `internal/component/config/storage`; page this spec changes | "`PrepareRestartMarkerTables` publishes the windows of every table with the retained routes." | agrees | Only the calls for all tables stay. Before, two more calls served table `254` alone. See `### Documents departed from` |
| `docs/architecture/storage-backends.md` | BGP graceful-restart permission | subsystem `internal/component/config/storage`; page this spec changes | "The next reservation replaces it with a running `ZGR3` pair." | agrees | AC-21 (c), (d). Before, the new pair was a cold `ZGR2` one. See `### Documents departed from` |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "a command path names the subject and stops" | agrees | Adds no command path and no selector word |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "It may narrow that answer, extend it, transform it, or deliver it somewhere" | agrees | Adds and replaces no pipe operation |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "renders its scalar key-value block above" | agrees | Changes no text or table layout |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | Adds no BGP peer view |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "no `request interface` command" | agrees | Adds no `request` command |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Adds, changes and removes no interface command, in the shell or in the CLI |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich, logically nested data tree" | agrees | Adds no operational subject, view or subcommand. `show bgp update-delay` gains one fact in its own answer, that the running value is the default. `show rib <prefix>` keeps its form and shows a seeded stale BGP path as the BGP path it was |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "`\| status` and `\| summary` are standard pipe commands across subjects" | agrees | Adds no pipe operation, no `status`, `summary`, `brief` or `detail` subcommand, and no single-key pipe name |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally" | agrees | Changes no renderer |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "Identity-keyed maps no longer exist in" | agrees | Adds no answer keyed by identity and no `\| resolve` or `\| origin` decoration |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "`peer` holds the configured peer name (for example `"edge1"`) and `address` holds the peer's IP address" | agrees | Changes none of the five `show bgp` peer-row commands |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Uniform route payload shape and pipe lookup" | agrees | Changes no route row: the stale candidates live in the daemon's Loc-RIB, never in `bgp-rib`'s store |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "declares one default selector: one of its" | agrees | Adds no command and no `\| limit` key |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "names a view that command registers" | agrees | Registers no view |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "A word left over after a command's declared grammar" | agrees | Changes no command grammar |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "the type of the key's value, and has its default key" | agrees | Adds no `\| limit` key |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "the value is a registered BGP address-family name only" | agrees | Touches no `\| limit family` key |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "A command may not register a view" | agrees | Registers no view and no child command |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-13 | "Ze owes no backward compatibility to its own earlier command spellings" | agrees | Renames no command and keeps no old spelling |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-11 | "A configured object whose name is the word of a child command" | agrees | Adds no child command |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is an IP form and only an IP form" | agrees | Touches no word typed after a RIB command |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is pre-processing: it narrows the command's own data" | agrees | Changes no `\| limit` or `\| where` |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "The BGP peers are their own subject" | agrees | `show bgp update-delay` stays a child subject of `show bgp` and selects no peer |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the peer rows themselves, a list, not the overview record" | agrees | Changes no peer row |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the BGP summary as the summary command of the other NOSes does" | agrees | Changes no summary |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "the state cell of each peer of" | agrees | Changes no state cell |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-15 | "A transition row of" | agrees | Changes no history row |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "every displayed CLI table heading is plain English" | agrees | The fact added to `show bgp update-delay` gets a lowercase, hyphenated, plain English key, shown as it is |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "the default key is `name`" | agrees | Touches no peer selector |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "we also want to be able to filter per the destination ip (ip)" | agrees | Touches no peer selector |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects peers in remote AS 65001" | agrees | Touches no peer selector |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects a configured name only" | agrees | Touches no peer selector |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-21 | "A named commit holds announcements through its own action" | agrees | Touches no named commit. An announcement that a script sends during the hold waits as it does today |
| `docs/architecture/meta/role.md` | Design decisions | decision of 2026-12-07 | "an OTC Attribute a route already carries is never rewritten or stripped" | agrees | Reads, writes and strips no OTC Attribute: the record holds Loc-RIB selection and forwarding fields only, and a stale candidate is never advertised to a peer (A-4) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "The settings a client gives feature X (the BFD timers or the BFD profile a BGP peer uses) are X's configuration" | agrees | Adds no YANG node: the design reads the existing `bgp update-delay max-delay` and, through `registry.ForwardingStatePreserved`, `fib kernel flush-on-stop`, each defined by its own feature's module |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "beside `address-group`, `port-group`, `interface-group`, `mark-group` and `mac-group`" | agrees | Touches no policy group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | Touches no policy group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-20 | "The two 2026-12-18 rows above are superseded where they add" | agrees | Touches no policy group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "When the same YANG structure or type is needed in two places" | agrees | Defines no YANG structure or type a second time |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "for IS-IS and OSPF key references" | agrees | Touches neither name |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Every service that contacts a configured server states the source address of its packets" | agrees | Contacts no server |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "is set on each server, not once for the service" | agrees | Contacts no server |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "It contacts no outside service, a DNS or whois server for example" | agrees | Contacts no outside service and builds in no server |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | Touches no IPsec peer |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Completion lists the well-known public DNS servers" | agrees | Changes no completion |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | decision of 2026-12-16 | "The RIB code the reactor code are based on the same commit compile" | agrees | A forked `bgp-rib` or `sysrib` is built from the daemon's commit, so both ends know the new event and the `stale` field. No compatibility code is written for an older one |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own implied entry in" | agrees | Adds no `mandatory` entry |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Keep existing plugin failure handling." | agrees | The start hook cannot fail a start, and the new event changes no plugin's failure handling |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-18 | "The two reactor commands that write to a peer's session under the reactor lock" | agrees | Changes neither command. The marker write and the bound event also happen outside the reactor lock |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "authorization profiles that `docs/guide/authorization.md` promises" | agrees | Touches no profile |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name an address group" | agrees | Touches no prefix-list |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | Changes no session acceptance |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-08 | "refuses a config name the folder's store holds as a stored config" | agrees | Touches no editor |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-18 | "of a BGP peer, a group and a dynamic group holds `password` alone" | agrees | Touches no TCP-MD5 setting |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-22 | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | Touches no listener |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "An origin NLRI that carries an explicit `path-information`" | agrees | Changes no rail. The reactor's hold covers both rails, as today |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "The dissemination role graph is compiled once per input generation" | agrees | The bound event is one more declared message in that graph and compiles nothing per session |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-14 | "commits its recorded changes (delta against its starting configuration)" | agrees | Touches no API config session |
| `docs/contributing/running-commands.md` | Design decisions | decision of 2026-12-21 | "The Go build cache budget" | agrees | Touches no cache budget |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-12-17 | "is the build's number within its UTC day" | agrees | Names no build |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | Touches no BFD leaf |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Standardize all BFD clients on the BGP form `bfd { profile <name>; }`" | agrees | Touches no BFD client grammar |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-10-14 | "Preserve LLGR_STALE on every further advertisement of a route whose received COMMUNITIES carries it" | agrees | Touches no COMMUNITIES attribute and no further advertisement: the RFC 4724 Section 4.1 stale mark here is the Restarting Speaker's own forwarding state in the Loc-RIB, distinct from the LLGR_STALE community of a received route, and a stale candidate is never advertised (A-4), so no path this design adds can remove or add LLGR_STALE |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-10-14 | "the Section 4.6 NO_EXPORT the GR egress filter adds is not dropped by the Suppress" | agrees | Sends no route to any neighbour and changes no egress filter or `send-community` handling, so it neither adds nor drops a Section 4.6 NO_EXPORT; that fix was D5b of the second child, and it has landed |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries" | agrees | Adds no engine operation; the stale field rides the existing `route-view` read, and the new event is declared in the sender's and the receiver's registration |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "never drops events on queue overflow" | agrees | The per-family and final completion events rely on lossless delivery; the timer covers only a `bgp-rib` that never emits |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "a plugin that only an optional dependency edge loads" | agrees | The pre-tier hook runs only for registrations in the selected startup set and cannot fail the boot, so it changes no plugin's fail-closed or dropped status. If `bgp-rib` is absent, the timer removes the stale candidates |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "mints one internal, non-wire boolean grant" | agrees | Touches no process grant and no origination path |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Stale candidates live in the Loc-RIB and `sysrib`, which serve every FIB writer; no backend gate changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "is refused at daemon start as well as at commit" | agrees | Adds no configuration verdict |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation" | agrees | Touches no firewall or VPP verifier |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | Adds no selector or backend name |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Touches no export chain; a stale candidate is never advertised |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "one underlying `policychain.Sets` next-hop intent exposed in two authoring forms" | agrees | Touches no policy chain |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "are BGP engine steps compiled into `policychain.Chain`" | agrees | Touches no chain step |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "use standard last-write-wins folding" | agrees | Touches no next-hop folding |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Touches no policy next-hop validation |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | Touches no export next-hop action |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "is published through one queryable implied-filter seam" | agrees | Inserts no filter-chain member |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of one service never makes" | agrees | A missing, damaged, expired or foreign record is reported under `doctor-bgp-gr-marker` and the start continues cold; the pre-tier hook has no way to refuse the boot |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "is superseded for the start" | agrees | Adds no data-plane mismatch and no start refusal |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The essential services, which are the interfaces, the firewall, the FIB, the RIB" | agrees | The hook prunes no configuration and leaves no essential service out; whether BGP, the RIB or the FIB hold the boot is unchanged |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "ze keeps only the management plane running" | agrees | When a mandatory plugin fails at boot the stale candidates are not left behind: the hook's stop function and the timer remove them, and nothing is programmed from them |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "reaches the peers without the reactor lock" | agrees | Touches no reactor subscriber and takes no reactor lock |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition" | agrees | Changes no peer failure report |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Changes no peer retry |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | Touches no firewall schema |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | Arbitration stays in the Loc-RIB at the path's administrative distance; a stale BGP path keeps the labels it was selected with and is never decorated with an LDP binding |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "keeps the line intact and places an inline" | agrees | Changes no config rendering |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path" | agrees | `bgp-rib` declares the per-family event among its sends and `bgp` declares both completion events among its receives, so the default registration wires the sweep |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "replaces the destinations its messages have by registration" | agrees | Changes no `send > to` rule; a written list that keeps the events from `bgp` is covered by the timer |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "limits who may address a participant" | agrees | Changes no `receive > from` rule |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names" | agrees | The new event is a declared message like any other and the bus enforces the allow-lists on it |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "compile into one filter per participant" | agrees | Touches no filter compilation |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants" | agrees | Route arbitration stays in the Loc-RIB |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote" | agrees | The new event appears in that display through the two registrations |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | Touches no listener |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | Adds no distribution setting; the record holds only what the Loc-RIB selected, so a route kept out of the RIB by `to disable` is never retained |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "starts each declared external program in query mode" | agrees | The pre-tier hook runs only in a starting daemon, never in a command that parses a config |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "The RIB owes no order between different prefixes it sends together" | agrees | The per-family event follows the family's whole reselection and relies on no order between its prefixes |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time" | agrees | Touches no refusal accounting |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-29 | "When next-hop self resolves to an IPv6 address for an IPv4 nlri add route" | agrees | Encodes no route toward a peer: a stale candidate is never advertised (A-4) |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only" | agrees | Adds no configuration syntax |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block" | agrees | Adds no configuration syntax |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that opens a context" | agrees | Adds no validation hint |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key" | agrees | Adds no list |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "use/store the hash of the yang we pre-compiled" | agrees | `max-delay` loses its `default 0` (D13), so the module changes, its hash changes and the schema is compiled again |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache" | agrees | Puts no generated file into Git |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "follow shell key conventions" | agrees | Touches no interactive key handling |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "resolves next hops against directly connected networks" | agrees | Changes no dependency of the BGP RIB and names no plugin in engine code |
| `docs/architecture/rib/unified-locrib.md` | Owner requirement: internal and external system RIB | subsystem `internal/core/rib/locrib`, `internal/component/sysrib`; page this spec changes | "Both execution modes must preserve distances, next-hop resolution, ECMP, candidate inspection, configuration changes, FIB output, and recovery." | agrees | Selection stays in the daemon's Loc-RIB, and the stale mark crosses the routing view so both modes decline the same winners |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-11-22 | "use symmetric `short-lived` and `long-lived` containers inside `graceful-restart`" | agrees | Adds no leaf: the restart time is read from the accepted capability, as the marker preparation reads it today |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | Builds no UPDATE |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "A condition-flip rebuild of a direct row" | agrees | Touches no sent receipt and no replay; a stale candidate is never sent to a peer |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "answers a route refresh the way ExaBGP does" | agrees | Changes no route refresh answer |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Touches no ExaBGP answer format |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | Adds no endpoint kind; the pre-tier hook is a field of a compiled registration and runs for no script |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated ExaBGP script skip the RIB" | agrees | A route that skips the RIB is never selected in the Loc-RIB, so it is never recorded or seeded |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64`" | agrees | Touches no UPDATE delivery format |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-08 | "The token-position rule for operational commands stays unchanged." | agrees | Adds no command |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "configuration paths are `bgp epe` and `bgp ls-export`" | agrees | Adds no configuration path |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | decision of 2026-12-04 | "fib-kernel itself rewrites each protected kernel route" | agrees | Two things change in `fib-kernel`: its stale sweep, one for each network instance, and the held answer. An unprogrammed stale winner hands it nothing to arm; a route OSPF wins is programmed with its backup as today |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | decision of 2026-12-04 | "Fast-reroute metrics are split by layer" | agrees | Adds no metric |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start Looking Glass unless auth-mode" | agrees | The storage change is the restart record alone; no looking-glass or web surface is touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie" | agrees | Touches no login |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication" | agrees | Touches no web API |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC profile" | agrees | Dispatches no command |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "is sent to the login page and returned to the page it asked for after login" | agrees | Touches no browser flow |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The shared-secret authentication mode, and the leaf that holds its value" | agrees | Names no authentication mode |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | Touches no listener |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | Touches no listener |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "installs it on the running listener at that reload" | agrees | Touches no managed listener; the restart record is host-local and is not managed configuration |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "Allow first provisioning and later edits from the device" | agrees | Touches no fleet provisioning |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision of 2026-11-25 | "After the configured offline grace period from declaration" | agrees | Raises no fleet alarm |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | Touches no listener |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "use the shared `listenerTLSMaterial` precedence" | agrees | Selects no certificate |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A certificate that cannot be presented never stops ze from starting" | agrees | The pre-tier hook cannot stop the start either: a record it cannot use is reported and the start is cold |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "under `/.well-known/looking-glass/` answers on every listener" | agrees | Touches no listener |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "claims every discovered device by default" | agrees | Touches no `ze init` |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "takes only an explicit answer" | agrees | Asks the operator nothing |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-12-06 | "no `request interface` mutation command" | agrees | Adds no command and no RPC |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "checks only the kernel capabilities it actually requires" | agrees | The interop scenarios of D13 to D15 need no kernel capability of the host and declare none. The kernel `.ci` tests declare `needs-linux` with `net-admin` and nothing wider |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D27, D15) | "FRR 10.7.1 defers route selection for 120 seconds by default (`bgp graceful-restart select-defer-time`), once it is in restart mode (`bgp graceful-restart`, or `graceful-restart` on a neighbor). The default helper mode defers nothing. It is one timer per family. A cold start in restart mode waits too. It ends early when every awaited peer sent End-of-RIB; a peer that never comes up is awaited to the end, and a peer that came up and went down again is not. Nor is a peer whose session is up and whose OPEN had the Restart State bit, or no Graceful Restart capability." | agrees | D27 takes the same number. FRR also waits on a cold start in restart mode; Ze waits on a restarting start only, because RFC 4724 Section 4.1 binds the Restarting Speaker |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D15) | "Neither FRR 10.7.1 nor BIRD 3.4.1 detects that its BGP restarted. FRR sets the Restart State bit for the first 120 seconds after any start, a first start and a crash included, and after a start with `-K` until the restart is complete. BIRD sets it only while it recovers from a start with `-R`." | agrees | There is no behavior to copy, so D15 follows the RFC text alone |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D27, R-13) | "As a helper, FRR 10.7.1 waits for the neighbor for the announced Restart Time. When the session is back in time, it keeps the stale routes until End-of-RIB or until 360 seconds after the loss of the session (`stalepath-time`). BIRD 3.4.1 also waits for the announced Restart Time. For plain graceful restart, no timer was found in BIRD that ends the stale routes once the session is back. Its long-lived stale timer does go on after the return (the row of 2026-12-30 on that timer)." | agrees | A default bound of 120 seconds ends before either gives up on Ze's old routes |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D27) | "BIRD 3.4.1 waits up to 240 seconds by default after a restart (`graceful restart wait`), with one timer for the whole daemon, and only when it was started with `-R`. It holds its exports and not its selection. A configured peer that never comes up holds the whole wait." | agrees | D27 set this number aside. The bound of both runs in full when a peer stays down, as Ze's does |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison" | agrees | Touches no ExaBGP comparison |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4" | agrees | Touches no VPN helper |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support" | agrees | Suppresses no route on flap history: a stale candidate is held by the restart, for one bounded window |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | "runs the first flip immediately, then coalesces bursts behind a per-peer cooldown" | agrees | Changes no re-advertisement |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "is the candidate family toward the peer whose answer changed" | agrees | Changes no re-advertisement unit |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "A peer's link scope is published by the watch fan-out" | agrees | Publishes no link scope |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-12-09 | "A Ze release is named YY.WW.DR" | agrees | Names no release |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "is resolved by the VPP lifecycle rules" | agrees | Touches no PPPoE and changes no VPP lifecycle. The sweep of AC-35 starts with the writer of `fib-vpp` |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "When Ze adopts the VPP, retained owners are read back by exact identity" | agrees | The row is about the owners of PPPoE sessions, and this spec reads back none. For routes, a writer of `fib-vpp` that adopts VPP takes the marks of the writer before it and dumps nothing (AC-35 (d)) |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "Adoption happens only inside the single VPP loss timer: a reconnect" | agrees | Touches no VPP loss timer |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "resolves on the VPP lifecycle's two recovery forms" | agrees | Decides nothing about which form applies. After form (1) the sweep waits for the first replay answer |
| `docs/architecture/appliance/self-update.md` | Design decisions | decision of 2026-11-28 | "The automatic update is for Linux only." | agrees | Updates nothing |
| `docs/contributing/running-commands.md` | Design decisions | decision of 2026-12-07 | "keeps its temp dirs in one directory on the drive that holds the per-user cache" | agrees | The fixture sets no Go temp directory |
| `docs/contributing/running-commands.md` | Design decisions | decision of 2026-12-07 | "is 90 minutes. It replaces owner decision D-3's three hours" | agrees | Touches no cache trim |
| `standards/rfc/short/rfc4724.md` | Compliance Checklist | governing standard of `internal/component/bgp/reactor` and `internal/component/bgp/plugins/rib` | "[RFC4724-4.1-5] [MUST] However, it MUST defer route selection for an address family until it either (a) receives the End-of-RIB marker from all its peers" | agrees | D13 arms the wait on every restarting start, with a bound |
| `standards/rfc/short/rfc4724.md` | Compliance Checklist | governing standard of `internal/component/bgp/reactor` | "[RFC4724-4.1-4] [MUST] To re-establish the session with its peer, the Restarting Speaker MUST set the "Restart State" bit in the Graceful Restart Capability of the OPEN message." | agrees | D14 and D15: the bit follows the restart, a crash included |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start interfaces first, then configured SSH independently of BGP" | agrees | The start hook changes no start order and waits for nothing |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start eligible routing protocols in ascending order of configured `rib distance`." | agrees | Changes no start order. Because BGP can start before an IGP, the retained BGP routes are seeded before any protocol starts |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start configured SSH without waiting for VPP firewall programming." | agrees | Touches no SSH start |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Stagger eligible routing protocol starts by one second" | agrees | Changes no start timing |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "The three ordering decisions of 2026-12-13 govern configuration apply order" | agrees | Changes no apply order. A reload arms no wait |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "Order BGP in the routing configuration apply sequence by" | agrees | Changes no apply order |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "A peer filtered by IRR does not start until its list is downloaded." | agrees | Such a peer can come up late. The wait has a bound, so it never lasts until a list arrives |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "Lists refresh at the configured interval." | agrees | Touches no IRR list |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-19 | "is a dependent gate of `ze_bgp`" | agrees | Adds no build tag |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-21 | "Every shipped optional feature is default-on and compile-out-able" | agrees | The hook belongs to BGP's own registration, so a build without BGP has no hook |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-11 | "Replace `firewall domain-group` with an address group" | agrees | Touches no address group |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-14 | "Move the bounded change log for sourced address groups" | agrees | Touches no address group |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | decision of 2026-12-18 | "runs inside the daemon only, for now" | agrees | Touches no IPsec engine |
| `docs/architecture/cli/command-completion.md` | Design decisions | decision of 2026-12-10 | "declares a value check completes its value from that declaration" | agrees | Adds no `\| limit` key |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision of 2026-12-22 | "A RADIUS or TACACS+ server that stops answering" | agrees | Touches no login |
| `docs/architecture/mcp/overview.md` | Design decisions | decision of 2026-12-22 | "MCP gives no access to a caller that did not log in." | agrees | Touches no listener |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-14 | "Ze itself never reads or uses `resolv.conf` at runtime on any platform" | agrees | Resolves no name |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Ze CLI commands obtain their DNS servers from the local Ze configuration" | agrees | Resolves no name |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Local CLI DNS configuration lives in the standard `ze.conf`" | agrees | Adds no DNS setting |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-12 | "Static policy groups hold values without per-entry expiry." | agrees | Touches no firewall table |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | Touches no firewall table |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | Touches no firewall table |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-13 cross-table row above is narrowed" | agrees | Touches no firewall table |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "Preserve learned `dynamic` group entries and remaining timeouts" | agrees | Touches no firewall table |
| `docs/contributing/rfc-conformance-gates.md` | Design decisions | decision of 2026-12-21 | "A requirement the kernel or a library meets for Ze counts as proven" | agrees | Ze itself meets every requirement this spec proves |
| `docs/contributing/rfc-conformance-gates.md` | Design decisions | decision of 2026-12-21 | "A commit whose shipped Go code starts to follow an RFC that no profile lists" | agrees | RFC 4724 is enrolled already |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | decision of 2026-11-23 | "When Ze does not believe the host has enough resources for VPP to remain stable" | agrees | Touches no VPP start |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | Touches no editing session |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "The adoption offer is by identity (account and origin)." | agrees | Touches no editing session |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Adopting requires the `config set` permission" | agrees | Touches no permission |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | Touches no editing session |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-09 | "The config editor's session verbs are verb first" | agrees | Adds no editor command |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "The allow and deny source lists of a service are checked by the service itself" | agrees | Touches no source list |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | Touches no WireGuard setting |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is Ze's one named list of addresses and prefixes" | agrees | Adds no leaf that takes an address |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "that names an empty address group is refused at commit, and the refusal carries the fix" | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | Touches no address list |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "whose own address list is the literal `[ none ]` is accepted and blocks nobody" | agrees | Touches no address list |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is superseded where it refuses a blocking rule naming a group that holds `none`" | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Every named definition a config references by `@name` lives under `policy`" | agrees | Adds no named definition |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group names each source of its members by the form of its entries" | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A list may name a defined empty group alongside other members." | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | Touches no policy group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "is refused even beside usable literals or groups" | agrees | Touches no firewall match |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "The longest matching prefix wins across service" | agrees | Touches no source list |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Equal-length matches on both service lists deny access." | agrees | Touches no source list |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A management access change that would lock out the committing session" | agrees | Touches no management access |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | Prunes nothing |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Investigate chained set lookups and XFRM marks" | agrees | Touches no IPsec policy |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group has at most one membership source among" | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "accepts HTTP and HTTPS without a scheme warning" | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Use the group-level `invert yes` modifier for the complement of membership." | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Refuse inversion on an empty placeholder or explicit `none`." | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit" | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "On a service that binds its own listeners" | agrees | Adds no source address |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "root protection row above stands with the earlier-configuration start path" | agrees | Touches no `policy` configuration |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "The shared draft of the session editor keeps the full text of every saved change" | agrees | Changes no editor draft |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "Pending changes carry no numbers" | agrees | Changes no pending change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "When Ze cannot tell what the operator meant" | agrees | Changes no commit or discard |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "An entry renamed, saved, and renamed again shows as two pending changes." | agrees | Changes no rename |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "When you delete an entry in which a colleague had saved an edit" | agrees | Changes no delete |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "clears a shared draft that Ze cannot read" | agrees | Changes no discard command |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "confirms a discard that Ze stopped" | agrees | Changes no discard command |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "Resuming a session that clashes with the current one" | agrees | Changes no editing session |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-25 | "runs as one VRF-aware process serving all network instances" | agrees | Changes no process model. The holds, the sweep deadlines and the seeded routes are state for each instance inside that one process. The record names the instance and the route table of each prefix, so a VRF keeps its own routes (AC-16 (d), AC-17) |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "Ze never starts with a policy route" | agrees | Touches no policy route |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "When startup refuses the configuration text itself" | agrees | Refuses no configuration that Ze accepts today. A damaged or unusable record is reported, and `ze` starts (AC-5) |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-27 | "By default a long-lived stale route is to be withheld from every BGP neighbor that did not advertise LLGR, internal neighbors included." | agrees | Changes no choice of the neighbors that get a long-lived stale route. The stale candidates here are other routes: they hold a place in the Loc-RIB while selection is deferred |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-23 | "an address belongs to the peer or to the group, never to both" | agrees | Touches no address of a peer or a group |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-25 | "A duplicate watchdog route, or a watchdog route of an address family Ze does not know" | agrees | Touches no watchdog route |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "A commit that removes an address BGP uses is refused." | agrees | Removes no address |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "The loss of its local address does not stop an established session." | agrees | Stops no session on an address change and restarts none |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision of 2026-12-27 | "rule must declare an explicit disposition" | agrees | Touches no policy route rule |
| `docs/architecture/container/image-store.md` | Design decisions | decision of 2026-12-24 | "warns when a container's writable layer or volume reaches 90% of its storage cap" | agrees | Touches no container |
| `docs/architecture/container/image-store.md` | Design decisions | decision of 2026-12-24 | "proposes a larger cap first" | agrees | Touches no container |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Whenever a setting has an environment variable, precedence is strictly" | agrees | Registers no environment setting |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Configuration settings remain in their own configuration blocks" | agrees | Moves no setting. `max-delay` stays under `bgp update-delay` |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "When two overlapping environment keys are set for the same setting" | agrees | Registers no environment key |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "An environment-only bootstrap variable" | agrees | Changes no choice of the configuration file |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Syslog accepts hostnames as well as addresses" | agrees | Touches no syslog destination |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Logging configuration lives under" | agrees | Adds no logging setting |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "supports multiple syslog hosts" | agrees | Touches no syslog destination |
| `docs/research/l2tpv2-ze-integration.md` | Design decisions | decision of 2026-12-24 | "The rate of a subscriber has one setting for every backend" | agrees | Touches no subscriber setting |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze refuses to run VPP unmanaged" | agrees | Starts, stops and restarts no VPP. This spec changes one thing in VPP: when `fib-vpp` removes the routes that a previous run left (AC-35). "Touches no VPP" in a row below means that it changes nothing of what that row decides |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze knows how to manage and restart an external VPP" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a failure, when the VPP process is alive, forwarding continued" | agrees | After a reconnect the routes in VPP stay and go on forwarding until the system RIB answered the first replay (AC-35 (d)) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "When VPP could have crashed or stopped forwarding, Ze reflects it in its own model" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "One timer: the alive test and the loss declaration use the same time" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "As soon as a loss is declared, Ze makes sure the process is terminal" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Inside the single timer Ze reconnects to the same pidfd-proven process and a full readback" | agrees | AC-35 (d) begins after that reconnect and reads no route back. The row "Form (1) adopts on the presence of data" no longer asks for a full readback |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Blackholing during the restart is accepted." | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze cannot be sure that an OS update will not change the unit's settings" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Two limits. The alive test and the loss declaration use the same time" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Form (1) adopts on the presence of data" | agrees | The row names "the fib-vpp replay and sweep" as the background reconciliation. AC-35 (d) keeps it, and lets the sweep wait for the replay |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a withdrawal Ze keeps retrying recovery with a growing backoff" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "The VPP loss itself triggers no withdrawal" | agrees | Touches no VPP and no BGP hold timer |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "is reported under `doctor-vpp-outside-unit` and used while it works" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Ze's own VPP build is always shipped with Ze" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Ze starts only its own VPP, the one installed with Ze" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Every Ze patch is ported to VPP version 26" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Every appliance image carries Ze's VPP, test images included" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "nFPM stays the tool that assembles the package" | agrees | Touches no package |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "VPP is post-release. The first release ships the Linux kernel data plane and carries no VPP: no package, tarball or appliance image of the first release holds Ze's VPP, and no first-release page presents VPP as a supported data plane. The rows of this section about Ze's own VPP build, the port of its patches to v26.06 and the appliance image carrying it apply from the first release that ships VPP. In Thomas's words (voice-transcribed): "VPP is for post-release", "yes we do not have the time to complete VPP before the release"" | departs | Thomas's decision of 2026-12-30 in `docs/architecture/cli/plugin-modes.md` supersedes it: "VPP is supported in the first release alongside the Linux kernel dataplane". AC-35 is release work for `fib-vpp` |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Ze starts VPP only in a way that it controls" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Who starts VPP and which VPP runs are two questions" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "On a Linux server the `ze` program carries Ze's VPP and the hashes of its files" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Without Ze's own VPP, Ze refuses to run the VPP backend" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "A DEB, an RPM and every other package carry the same single `ze` program" | agrees | Touches no package |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Ze does not work with a VPP that is not its own" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "The time between two tries to start VPP doubles" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "After a withdrawal for repeated crashes" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-28 | "Ze detects how to start VPP, and no configuration setting chooses it" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-28 | "When a new Ze finds the VPP that an older Ze release started" | agrees | Touches no VPP |
| `docs/architecture/plugin/component-boundaries.md` | Design decisions | decision of 2026-10-21 | "the code should only import subsystem/plugin which are used" | agrees | BGP imports no FIB writer: it asks which routes are held, and which writers run, through the plugin registry. `fib-kernel` imports the event package of the system RIB for the replay it uses |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Design decisions | decision of 2026-12-29 | "A configuration that no parser reads is shown with what follows a secret keyword hidden" | agrees | Shows no configuration text. The restart record and the retained routes hold no secret |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-12-29 | "The daemon's own web editor passes on the audit text of a discard" | agrees | Touches no editor |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-12-29 | "writes an audit row, forced or not" | agrees | Touches no audit row |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision of 2026-12-27 | "then remove order from policy route once insert is done" | agrees | Touches no policy route rule |
| `docs/research/l2tpv2-ze-integration.md` | Design decisions | decision of 2026-12-30 | "Subscriber shaping is configured as named policies under" | agrees | Touches no subscriber setting |
| `docs/architecture/l2tp/bng-1-radius-attributes.md` | Design decisions | decision of 2026-12-30 | "RADIUS Access-Accept and CoA select a named subscriber rate policy" | agrees | Touches no RADIUS attribute. The page is owed because the test fixture directory is shared |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-12-30 | "unknown-outcome PPPoE session creation during a Form 1 reconnect" | agrees | Touches no PPPoE session |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-12-30 | "configured subscriber rate for PPPoE on VPP and kernel" | agrees | Touches no subscriber rate |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- **Planned stop:** `request restart`, `request reboot` or an accepted full-store restore reaches `acceptStop` (`internal/component/plugin/server/daemon_restart.go`), which runs the restart preparation before it accepts the stop.
- **Start:** the plugin server's startup, before the first plugin phase is started.
- **During deferral:** IGP and static routes entering the Loc-RIB, and `sysrib` following its selection locally or over the routing view.
- **Release:** `bgp-rib` releasing a family, on End-of-RIB or on `Selection_Deferral_Timer` expiry.

### Transformation Path
1. **Record at a planned stop.** BGP's preparation is called as today with the accepted capabilities, the store and the recovery identity. It reads the running configuration from the reactor BGP built. When at least one peer declares graceful restart, it records that this stop is a planned restart whatever the times are (D14). When none does, it writes nothing and the restart is accepted. Three conditions decide whether it also records routes. The retention window, the longest sum of the Restart Time and the Long-Lived Stale Time for one family of one peer, is above zero. A FIB writer that runs keeps its routes under that configuration (`ForwardingStatePreserved`). And BGP does not still select its routes after the restart before, in any instance (`SelectsAfterRestart`, the parent's AC-11 (q)). When all three hold, it walks the daemon's Loc-RIB, collects every prefix whose selected path is a BGP path that is not itself stale, asks `ForwardingStateHeld` which of them the kernel holds, and encodes those: network instance, route table, family, prefix, the table that a redirect names, the distance inputs (eBGP or iBGP, distance override), metric, and the forwarding fields of the path and of its equal-cost members. The encoding opens with a format version and the kernel boot identity. It is written whether or not any prefix qualifies: a Loc-RIB with no BGP best, or a kernel that holds none of them, gives a record of the header alone, so the next start can still learn that this stop preserved forwarding on this kernel boot. When the boot identity cannot be read, when nobody can say which FIB writers run, or when the kernel cannot be listed, no record is written and the failure is reported under `doctor-bgp-gr-marker`, as a write failure is. BGP passes the encoding to the storage owner with the marker expiry. When the stop then begins, `StopForRestart` makes the daemon's Loc-RIB refuse every later change of source `bgp` before it closes the first session, so the kernel keeps what the record names.
2. **Publication by the storage owner.** The owner writes the bytes to a private staging file beside `database.lock`, syncs it, renames it to the retained-routes name and syncs the directory. Only then does it publish the marker record, as today, with the file's digest and length added. A record whose digest and length are zero names no file. When the write of the file fails, the owner publishes the marker with both zero and returns the failure beside success of the marker; BGP reports it under `doctor-bgp-gr-marker` and the restart proceeds. When the marker publication fails, the stop is refused as today and the owner removes the file at once. If that fails too, the file, which no record names, is inert and goes at the next reservation, preparation or consumption. The in-memory store keeps the bytes in memory with its marker.
3. **Restore.** `replaceRestartTree` rebinds the record of an accepted restore to the new tree. The record keeps its digest and length, so the retained routes follow the marker; every path that discards the marker pair also removes the retained-routes file.
4. **Consumption before the first tier.** The plugin server calls `Registration.BeforeStart` of each registration in the selected startup set, in plugin-name order, before it starts the first plugin phase, with the lowered configuration of this start, the live store and the event bus, and registers the stop function each returns. BGP's hook consumes the marker. The storage owner first publishes a running record in place of the one it read, a cold one included; a pending restore and a record of another tree stay as they are, and a missing pair is left to the reservation. Then it answers whether BGP ran before and, when the expiry is unexpired, the expiry; when the record also names a file whose length and digest match, it returns its bytes. It removes the file in every case but the pending restore's. When the publication fails, it still answers the first question, returns no expiry and no bytes, removes the file if it can, and reports the failure. When only the removal of the file fails, the expiries stay valid, the bytes are withheld and the failure is reported. BGP's hook then decides the record-valid fact: true only when bytes came back, decode whole and carry a boot identity equal to the running kernel's, and false for every other case (no grant, an expired grant, a record that named no file, a length or digest mismatch, a truncated or altered encoding, another boot, a boot identity that cannot be read). For a valid record it then asks `ForwardingStateHeld` about every recorded prefix, and keeps the ones the kernel no longer holds as the missing prefixes, each with its network instance, route table and family. Step 5c says which prefixes wait for that answer. Both answers are found whenever bytes come back, before and independent of the seeding conditions of step 5, so `bgp update-delay max-delay` never changes them. BGP keeps the storage owner's answer, the fact and the missing prefixes for the first reactor it builds, which takes them in place of consuming the marker itself. The reactor keeps the fact and the missing prefixes beside the grant, and the parent's AC-11 decides the Forwarding State bit of each OPEN from them.
5. **Seeding.** BGP seeds when all of these hold: the record-valid fact is true, `ForwardingStatePreserved` holds for this start's configuration, `max-delay` is not `0`, and the record holds at least one route the kernel still holds. It inserts each of those paths into the Loc-RIB as a stale candidate of source `bgp`, and never a missing prefix. The Loc-RIB resolves its distance and applies import policy as for any insert. A reason not to seed is logged; a damaged record is also reported under `doctor-bgp-gr-marker`. Before the first path is seeded, at every start that can defer (`max-delay` above zero, or unset on a restarting start) and whether or not it seeds one, the hook notes the deferral for `fib-kernel` in each instance (`ribevents.NoteSelectionDeferredInInstance`) with the longest `max-delay` of all instances, or the default where it is unset, plus 30 seconds, subscribes to the two completion events and arms a timer of the same length. A start that cannot defer notes nothing, subscribes to nothing and arms no timer. The hook's stop function cancels the timer, unsubscribes, clears the note, and removes the remaining stale candidates.
5b. **The running record and the bound.** When the plugins' capabilities are accepted, the marker reservation creates the pair, running, if a peer declares graceful restart and no usable pair exists. Then the reactor starts its peers: it decides the bound of each instance, arms its holds with them, starts the hook's timer again and publishes the deferral-bound event first, and `bgp-rib` arms its deferral on that event. When every bound is zero, the hook removes the stale candidates and clears the note at once. Otherwise `bgp-rib` ends the wait of each instance by the completion rule of `### Design: the same rules in each network instance`, which covers an instance whose bound is zero too.
5c. **Named instances.** Step 1 walks the Loc-RIB of every route table (`locrib.DefaultTables`) and writes one file when the window of any instance is above zero; each route names its instance, its table and its own instance number in the Loc-RIB. Step 4 consumes one record for the router and keeps one expiry for each table. Step 5 seeds the default table only: the routes of a named instance are kept in process and seeded when BGP is configured, where `applyStartupGRMarkers` runs, under the conditions of `### Design: the same rules in each network instance`. A route of the default table that redirects into a named instance waits for the same moment. Until then the record-valid fact is final. The missing prefixes of a named instance are not, and neither are those of the default instance when it has such a route. The reactor has both before it builds an OPEN. In step 5b the reactor arms one hold for each instance whose bound is above zero, and publishes one event with a row for each instance, those with no `bgp` block included. In step 7 each completion event names its instance, the daemon's subscriber removes the stale candidates of that instance's table alone, and `bgp-rib` sends the event by the completion rule.
6. **Selection while deferred.** `selectBest` is unchanged and does not read the stale mark. For a prefix whose stale candidate wins, an arriving worse route is stored as a losing candidate and the Loc-RIB dispatches no change. `sysrib` carries the mark from the Loc-RIB path, or from `RouteViewPath.stale` when forked, into its `protocolRoute`. A stale winner for a prefix Ze has not programmed is recorded as best with no install, no next-hop tracking, no cascade and no permission-sweep install, as an `osInstalled` winner is. A stale winner for a prefix Ze has programmed in this run (a better route won it and then left) is programmed from the stale path's fields like any other route, so the prefix is not left without a route: with an Update while Ze's install stands, and with an Add when Ze has removed it. A change from a stale winner to a fresh one is never a no-op: `sysrib` emits the Add that refreshes the kernel route even when every forwarding field is equal.
7. **Release.** `evaluateReleasesLocked` and `releaseAll` return every family they release, dirty or not. For each, `bgp-rib` runs `reselectDeferredFamily` when the family is dirty, which publishes its best changes before it returns, and then emits the per-family completion event. A fresh BGP insert replaces the stale path of the same `(source, instance)` key; `Equal` compares the mark, so the Loc-RIB dispatches the change. The daemon's subscriber removes the family's remaining stale candidates on the per-family event. On the `SelectionComplete` of an instance it clears the note of that instance and then removes all that are left there. It subscribed before `fib-kernel` did, so it has done that when `fib-kernel` hears the same event. When every instance completed, it cancels the timer and unsubscribes. A prefix with a waiting candidate is promoted and programmed; a prefix with none is removed from the Loc-RIB, `sysrib` sends no Withdraw for an entry it never programmed, and `fib-kernel` sweeps the kernel route when the system RIB answers the replay request that `fib-kernel` sent after `SelectionComplete`, or 5 minutes after that event without an answer. In an instance that waited for nothing it does so no earlier than `sweep-delay`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| BGP ↔ storage owner | `RestartMarkerStorage` prepare and consume, carrying opaque bytes | No |
| Plugin server ↔ `ze_bgp`-gated BGP | `Registration.BeforeStart`; the existing `GRMarkerHooks` seam, unchanged | No |
| BGP ↔ forwarding plugin | `ForwardingStateHeld` through the registry, a set of prefixes in and the held ones out, at the stop and at the start | No |
| Interface plugin ↔ BGP | `networkinstance.InstanceForwardingPreserved`, a value of the daemon process, read when BGP is configured and again for each OPEN, never at the stop | No |
| `fib-kernel` and `fib-vpp` ↔ `sysrib` (internal or forked) | `(system-rib, replay-request)` with a token of `NewReplayToken`, answered by `(system-rib, replay-complete)` with the same token | No |
| BGP reactor ↔ daemon Loc-RIB | The refusal of source `bgp` that `StopForRestart` sets | No |
| BGP start hook ↔ reactor | The storage owner's answer, the record-valid fact and the missing prefixes, kept in process by the hook and taken by the reactor when BGP builds it in the second tier; no plugin boundary is crossed | No |
| `bgp-rib` (internal or forked) ↔ daemon | EventBus per-family and final completion events; the existing `route-install` RPC for fresh paths | No |
| Daemon Loc-RIB ↔ `sysrib` (internal or forked) | `locrib.Path` directly, or `RouteViewPath.stale` over the `route-view` read | No |
| BGP reactor ↔ `bgp-rib` (internal or forked) | The deferral-bound event on the bus, ahead of every peer event of the run | No |

### Changed-Wire Census

**Search evidence:** searched `pkg/plugin/rpc`, `internal/component/sysrib`, `internal/core/bgp/ribevents`, `internal/component/bgp/plugins/rib`, `internal/plugins/fib/kernel` and `internal/component/config/storage` for `RouteViewPath`, `routeViewCopyEntry`, `projectionPath`, `EventSelectionComplete`, `SelectionComplete.Subscribe`, `restartMarkerRecord` and `ConsumeRestartMarker`, and the whole tree for `.OnChange(` and for `RestartMarkerFor`. Positive controls: `RouteViewPath.SRv6SID` is written in `routeViewCopyEntry` and read in `projectionPath`; `SelectionComplete` is emitted in `emitSelectionComplete` and subscribed in `stalesweep.New`, which `waitAndSweepStale` calls; the marker record is written by `publishRestartFile` and read by `readRestartRecord`. No shell, Python or embedded script reads any of the three. Four wires change: these three and the deferral-bound event, which is new.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| EventBus BGP deferral bound | writer | The reactor, where it arms `updateDelayHold` (`internal/component/bgp/reactor/update_delay.go`); declared in `bgpBusSends` | No event carries the bound today: each side reads `max-delay` for itself | Change: new event with one row for each network instance, those with no `bgp` block included: the name, the seconds and whether they are the default. Sent once per start of BGP, zero included |
| EventBus BGP deferral bound | reader | `bgp-rib`, through `dispatchReplayRequest` (`internal/component/bgp/plugins/rib/rib_event_sdk.go`); declared in `ribBusReceives` | `installConfig` arms from `max-delay` today | Change: the event replaces that read. No other reader |
| Restart marker record, running mode | writer | The storage owner (`internal/component/config/storage/restart_marker.go`): at the consumption, at the reservation of a missing or damaged pair, and in place of the cold record that compensates a failed publication today | The mode is one field of the record | Change: one more mode value. A binary from before this change never reads it: `openRestartRecord` there checks the size before the version, so it reports the 8192-byte `ZGR3` record as damaged, with the wrong size, under `doctor-bgp-gr-marker`, and starts cold |
| Restart marker record, running mode | reader | `ConsumeRestartMarkerTables`; `replaceRestartTree`, which keeps a pending or restored record and discards any other | The only readers of the mode | Change: consumption answers whether BGP ran before, beside the grant. A running record of the tree a restore replaced is discarded, as a local one is today |
| `route-view` read, `RouteViewPath.stale` | writer | `internal/component/sysrib/route_view_path.go` `routeViewCopyEntry` | Builds every wire path from the Loc-RIB best | Change: optional boolean, omitted when false, so every other entry is byte-identical |
| `route-view` read, `RouteViewPath.stale` | reader | `internal/component/sysrib/projection_path.go` `projectionPath` | The only decoder of a wire path into a `locrib.Path` | Change: reads the field; a third-party reader that ignores an unknown field sees an ordinary BGP path |
| EventBus `bgp-rib` per-family completion | writer | `internal/component/bgp/plugins/rib/selection_deferral.go`, beside `emitSelectionComplete`; declared in `ribBusSends` | Both release paths end in `settle` | Change: new event carrying the family; the form of `selection-deferred` and `selection-complete` is unchanged. The value `selection-deferred` carries is the longest bound of all instances of the start plus 30 seconds, the same in every instance, not the bare `max-delay`; `fib-kernel` and `fib-vpp` read it |
| EventBus `bgp-rib` per-family completion | reader | BGP's `BeforeStart` hook, declared in `bgpBusReceives` | No reader exists today; `fib-kernel` reads only the final completion and `selection-deferred` | Change: one new reader in the daemon. It reads `network-instance` |
| EventBus final completion and `selection-deferred`, by instance | writer | `internal/component/bgp/plugins/rib/selection_deferral.go` `emitSelectionDeferred`, `emitSelectionComplete` | Both events carry `network-instance` today, left out for the default instance | Preserve the form. The completion follows the completion rule: after the feeders released (AC-22), and for an instance with the bound zero too (AC-24). `selection-deferred` is sent only for an instance that waits, for itself or for a feeder |
| EventBus final completion and `selection-deferred`, by instance | reader | `internal/component/sysrib/stalesweep/schedule.go` `Schedule`, run by `waitAndSweepStale` in `fib-kernel` and by `newSweepSchedule` in `fib-vpp` | Ignores the instance of both events | Change (D29): reads it, and sweeps that instance's tables only. It reads the two events of one instance in the order sent. A completion with no `selection-deferred` before it sweeps no earlier than `sweep-delay`, and no completion sweeps before the answer to the replay request that follows it, 5 minutes at most. BGP's start hook reads the completion too, and so does the reactor (`internal/component/bgp/reactor/deferral_bound.go` `subscribeSelectionComplete`, child 2). `selection-deferred` has this reader alone, in both writers |
| EventBus system RIB replay | writer and reader | The request: `internal/plugins/fib/kernel/fibkernel.go` `requestSweepReplay` and `internal/plugins/fib/vpp/fibvpp.go` `askReplay`. The answer: `internal/component/sysrib/route_view_worker.go` `replay` | Both events exist, and `fib-vpp` uses them | Preserve the form. The answer now follows every change that the Loc-RIB took before the request (AC-29) |
| Restart marker record and retained-routes file | writer | `internal/component/config/storage/restart_record.go` `publishRestartFile`, `restartMarkerRecord.encode`; callers `prepareGRMarker` and the fixtures `internal/test/fixture/plugin_shell_extra_3.go`, `internal/test/fixture/ldp_label_ownership_linux.go` | `ZGR2`: 4096 bytes, with windows of 2 bytes | Change: `ZGR3`, 8192 bytes, with windows of 4 bytes, the digest and the length. A `ZGR2` record is reported as another version and the start is cold; no reader for it is kept. A caller that arms a marker with no routes names no file |
| Restart marker record and retained-routes file | reader | `internal/component/config/storage/restart_record.go` `readRestartRecord`; `internal/component/config/storage/restart_marker.go` `ConsumeRestartMarkerTables`; `internal/component/config/storage/restart_recovery.go` `replaceRestartTree`, `discardRestartFiles` | The only readers and removers of the pair | Change: consume returns the bytes; rebind keeps the fields; discard removes the file |

Loc-RIB change subscribers other than `sysrib` (the AIGP, forward-observer and forward-tracker subscribers of `bgp-rib`, the reactor's AIGP re-advertisement, OSPF's default-route watch, and the two L3VPN watches of `bgp-rib` in `rib_l3vpn_pe.go` and `rib_l3vpn_nonbgp.go`) read no new field. They are preserved: a stale best is a BGP best to them, as the route was before the restart (A-4).

### Integration Points
- `RestartMarkerStorage`: the prepare and consume calls for all tables gain the retained-routes bytes. The two calls for the default table alone go, and every caller is updated, the two test fixtures included.
- BGP's configuration step, where `applyStartupGRMarkers` runs: it judges and seeds the named instances, and the default-table routes that redirect into one. It asks `networkinstance.InstanceForwardingPreserved`, which is never asked at the stop.
- `ze.EventBus.Subscribe`: the in-process handlers of one event run one after the other in the order they subscribed. BGP's start hook subscribes to `selection-complete` before `fib-kernel` and relies on it.
- The replay of the system RIB: each FIB writer, `fib-kernel` and `fib-vpp`, emits `sysribevents.ReplayRequest` with a token of `NewReplayToken` as it starts and after a completion, and sweeps at the `ReplayComplete` that carries the token.
- One deferral-bound event with one row for each network instance, those with no `bgp` block included, and one hold in the reactor for each instance whose bound is above zero.
- `Registration.BeforeStart`, called by the plugin server before the first phase.
- The first reactor of a daemon run takes the storage owner's answer, the record-valid fact and the missing prefixes from BGP's start hook in place of `readGRMarker`; the parent's AC-11 reads the last two (its Integration Points, D11). A later reactor asks the storage owner itself.
- `registry.ForwardingStateHeld`, answered by `fib-kernel` and asked by BGP at the stop and at the start.
- `locrib.Path` stale mark, the stale insert, the two sweeps, and the refusal of one source's changes that `StopForRestart` sets.
- `ribevents` per-family completion event, sent by `bgp-rib`, received by `bgp`.
- `RouteViewPath.stale`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes (design) | Selection stays in the Loc-RIB, forwarding evaluation in `sysrib`, kernel programming in `fib-kernel`; the record goes through the storage owner |
| No unintended coupling (components stay isolated) | Yes (design) | The Loc-RIB learns a mark and a source id; storage learns opaque bytes; `plugin/registry` and `plugin/server` name no BGP type; the hub and `config/infra` are unchanged |
| No duplicated functionality (extends existing, does not recreate) | Yes (design) | One restart record, one consumption, the existing seam, the existing selection, the existing declined-winner sites |
| Zero-copy preserved where applicable (refs, not copies) | Yes (design) | One boolean on `Path`; the insert hot path allocates nothing more |
| Registration over hardcoding, outbound | Yes (design) | The hook is a `Registration` field; the event registers through `events.Register` and the two bus declarations |
| Registration over hardcoding, inbound | Yes (design) | The plugin server calls every selected registration's hook; it names none. A registration without the hook is skipped |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | `reselectDeferredFamily` has published the family's fresh paths into the daemon's Loc-RIB when it returns, internal and forked | `selection_deferral.go`: it calls `publishBestChanges` before returning. It holds for the Loc-RIB alone and says nothing of the kernel: the system RIB passes the paths on later, from its own worker, so `fib-kernel` cannot sweep at `selection-complete` (AC-28, AC-29) | The per-family sweep could remove a path BGP re-learned | `TestSelectionDeferralEmitsFamilyCompleteBeforeAllComplete`, and the forked `.ci` | confirmed |
| A-2 | The Loc-RIB still holds BGP's selected paths when the preparation runs | `acceptStop` runs the preparation before the stop action; the hub's restart action stops the reactor afterwards | An empty record, so no retention | `TestPrepareWritesRetainedRoutes`, and the `.ci` | confirmed |
| A-3 | The plugin server has this start's lowered configuration, the live store and the event bus before it starts the first phase | The server reads `s.reactor.GetConfigTree()` in its autoload step and is itself the event bus | The hook needs them passed in by the hub, which then joins the changed subsystems | `TestBeforeStartRunsBeforeFirstPhase` | confirmed |
| A-4 | No Loc-RIB change subscriber advertises a route to a BGP peer from a stale best, once D30 landed | Read on 2026-12-29. A stale candidate never enters the store of `bgp-rib`, so no leak and no VPN export reads it (`captureLeakSnapshot`, `captureL3VPNSnapshotLocked`, `isNonExportableLocRIBPath`). It can start an election of other routes, though: `reevaluateDefaultTableBGPVRFImports` and `reselectAIGPRoutes` run at a change of the default table and elect in a deferred family. The reactor's hold keeps such a route from a peer (`Peer.shouldQueue`) while the hold runs, and nothing keeps it out of the Loc-RIB and the kernel. D30 is the guard | A route chosen before selection reaches the kernel, or a peer, against RFC 4724 Section 4.1 | `TestNoElectionWhileFamilyIsDeferred`; the `.ci` asserts no UPDATE for a retained prefix before End-of-RIB | confirmed |
| A-5 | An in-daemon subscription made from the hook receives `bgp-rib` events from an internal and a forked `bgp-rib` under the default bus registration | `fib-kernel` subscribes to `SelectionComplete` the same way | The sweep waits for the timer | The forked `.ci` asserts the IGP route is installed before the timer could fire | confirmed |
| A-6 | A record of 8192 bytes keeps the marker's guarantees: both files are allocated in advance and published by one exchange of names | `reserveRestartFiles` and `openRestartRecord` (`restart_record.go`) check the size and the allocated blocks against one constant | A restart on a full disk could lose its marker | `TestRestartRecordCarriesLongWindows` | confirmed |
| A-7 | The reactor's running map holds the `fib` root, and a reload that changes `flush-on-stop` replaces it | `internal/component/plugin/types.go`: `GetConfigTree` is the whole configuration tree and `SetConfigTree` replaces it after a reload | A record written for a stop that flushes the kernel, or none for one that keeps it | `TestPrepareWritesRetainedRoutes`, reload case | confirmed |
| A-8 | The deferral-bound event reaches `bgp-rib` before any event of a peer of the same run, internal and forked | `internal/component/plugin/server/dispatch.go` and `internal/component/bgp/server/events.go` both end in the one delivery queue of the receiving process, and the reactor publishes the bound before it starts a peer | `bgp-rib` selects from the first routes before it learns that it must wait | `TestReactorPublishesDeferralBoundBeforePeersStart`, and `gr-restart-defers-by-default-forked.ci` | confirmed |
| A-9 | The running record is on disk before the first OPEN that carries graceful restart | The reservation runs when capabilities are published, and peers start after every plugin phase | A crash in the first seconds of a run is taken for a cold start | `TestCutOffRunMakesARestartingStart` | confirmed |
| A-10 | Once the Loc-RIB refuses BGP's changes, nothing else in the stopping daemon removes a retained BGP route from the kernel: not `sysrib` when a next hop goes away with a stopping IGP, not `fib-kernel` with `flush-on-stop` false | Not read to the end: the path from the Loc-RIB through `sysrib` to `fib-kernel` during the stop | The kernel loses the route while Ze is down. The held question at the start then seeds nothing for it, so the start is safe and the route is not retained | `gr-restart-keeps-bgp-route-over-igp.ci` reads the kernel table while the daemon is down | confirmed |
| A-11 | `fib-kernel`'s listing can be made before its own start, from the daemon process, with the start's configuration | Its registration already answers `PreservesForwardingState` there, and the listing reads netlink alone | The hook cannot ask, so it seeds nothing | `TestForwardingStateHeldListsZeRoutes` | confirmed |
| A-12 | No route producer publishes into the table of a named instance before BGP is configured | `signalStartupComplete` calls `activateBootRoutingPlugins` (`internal/component/plugin/server/routing_activate.go`) after every plugin phase, and static, OSPF, IS-IS, RSVP-TE and BGP declare `OnRoutingActivate` | An IGP route of the VRF is installed over the retained one before the seed | `gr-restart-vrf-keeps-bgp-route.ci`, with an OSPF route in the VRF | confirmed |
| A-13 | The interface plugin recorded every configured VRF before BGP is configured | BGP's registration has `StartAfter: interface`, and interfaces run in the first boot stage (`runPluginStartup`) | The VRF answers "unknown", so F is clear and nothing is seeded: safe, and the routes are not retained | `gr-restart-vrf-keeps-bgp-route.ci` | confirmed |
| A-14 | `bgp-rib` knows, before the first release, which instance feeds which | It holds the import rules and route targets of every instance in one process (`ribPlugin`) | A fed instance ends too early and its imported routes leave the kernel until the feeder ends | `TestFedInstanceCompletesAfterItsFeeders` | confirmed |
| A-15 | The kernel keeps a redirect in one table when the table it names loses the prefix, or when the VRF device of that table goes | Read in the code: the redirect is a lookup encapsulation on `lo` (`buildRouteEncap`), so no device of the other instance carries it. Not run | The kernel removes the redirect itself. The listing then finds it gone, and the extra check only repeats that answer | `gr-restart-vrf-keeps-bgp-route.ci`, second pass, which reads the table of `green` while Ze is down, after the device of `yellow` is deleted | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-22 | A VRF is deleted while Ze is down, and Ze claims forwarding that the kernel lost | `TestNamedInstanceSeedNeedsItsDeviceAndTable` | `InstanceForwardingPreserved` decides both F and the seed when Ze makes the device again, and an unknown instance answers no. When another program made it again before Ze started, that question answers yes. The held question then finds every recorded prefix missing, so nothing is seeded, and F is clear for those families (the parent's AC-11) |
| R-26 | A redirect outlives the route it points at, and Ze claims forwarding for a prefix that goes nowhere | `TestForwardingStateHeldListsZeRoutes`, redirect cases | A redirect is held only when the table it names forwards the prefix, and a named instance there must have outlived the restart (AC-23) |
| R-23 | An external producer that installs at once, without `OnRoutingActivate`, writes into a VRF table before its seed | A retained route of the VRF is replaced during the start | The fresh BGP route repairs it at the release. Stated under Known Limitations |
| R-24 | A fed instance waits for the longest of its feeders, so an IGP route of a VRF can wait for the default instance's bound | `show bgp update-delay` lists the hold of each instance | Only a prefix with a stale candidate waits. `max-delay` on the feeder shortens it |
| R-27 | An instance with the bound zero beside a deferring one: nothing ends its wait, so its stale candidates hold back an IGP route until the hook's timer; or its completion sweeps its leftover routes before OSPF or a BGP peer has brought them back | `TestZeroBoundInstanceCompletesItself`, `TestInstanceThatWaitedForNothingIsSweptAtSweepDelay` | `bgp-rib` completes it by the completion rule, and `fib-kernel` sweeps it no earlier than `sweep-delay` (AC-24) |
| R-28 | `bgp-rib` never completes one instance. Its leftover kernel routes stay for the longest bound of all instances plus 30 seconds and `sweep-delay`, and not for its own shorter bound | The orphan warning of the sweep comes late | Only the failure case pays: a normal sweep follows the completion. A shorter deadline would sweep a fed instance that still waits (AC-22) |
| R-25 | A VRF table number is given to another VRF between stop and start | `TestNamedInstanceSeedNeedsItsDeviceAndTable` | The name and the number must both match |
| R-15 | The operator writes a `bus` block that keeps the deferral-bound event from `bgp-rib`, which then selects at once | `show bgp update-delay` reports a hold while `bgp-rib` publishes routes to the Loc-RIB | The reactor's own hold still withholds every advertisement. The registered default is shown beside what the operator wrote, and the guide names the event |
| R-16 | `bgp-rib` alone restarts while the hold runs. No start of BGP follows, so no event reaches it and it selects at once | Its start is logged | The same: the reactor's hold still withholds every advertisement. Stated under Known Limitations |
| R-17 | A full table makes the kernel listing slow, at the stop and at the start | Time of the preparation and of the hook in the `.ci` | One listing answers for every prefix, and a second one when a route is a redirect. At the stop nothing bounds its time, as for the record (R-7). At the start, `startupSweep` makes the same listing today |
| R-18 | The held question answers no for a route the kernel has, for example one held only in an MPLS push-context table, which the listing leaves out | A retained prefix is missing from `show rib` during deferral | The error is on the safe side: the prefix is not seeded, and it behaves as it does today |
| R-19 | A planned restart that fails after the Loc-RIB refused BGP's changes leaves a running daemon whose BGP routes no longer move | None: the stop has no way back once it was accepted | `StopForRestart` sets the refusal, and only an accepted stop calls it. A refused preparation never reaches it (AC-15) |
| R-1 | An IGP or `sysrib` starts before the stale candidates are seeded and replaces a retained route | `TestBeforeStartRunsBeforeFirstPhase` | Seeding runs before the first plugin phase is started |
| R-2 | `bgp-rib` fails, is absent or completes before the subscription exists, and stale candidates block IGP routes | `TestRetainedStaleSweepOnEventsAndTimer` | The subscription exists before any plugin starts; the timer and the hook's stop function remove what is left |
| R-3 | The kernel booted again between stop and start and holds none of the recorded routes, so a stale winner would keep a prefix unprogrammed | `TestRetainedRoutesCodecAndBootIdentity` | The record carries the boot identity; another boot seeds nothing |
| R-4 | A backup, a copied database or a separately restored backup carries the routes to another router or another tree | `TestRestartRoutesFollowMarker` | The file is outside the database and is returned only with a grant of this tree |
| R-5 | A better route wins a stale prefix during deferral and leaves before release, or a fresh BGP path equals the stale one field for field | `TestSysRIBDeferralRetainsBGPWinnerOverIGP_LocalAndForked` | A stale winner over a programmed prefix is programmed; stale to fresh is never a no-op |
| R-6 | The record cannot be written (disk full) at a planned restart | `TestPrepareWritesRetainedRoutes`, write-failure case | The marker is still published, the failure is reported, and the next start seeds nothing and sends F clear |
| R-7 | A full table makes the record large and slow to write inside the preparation | None: nothing measures the time of the preparation | The encoding is binary. It is built whole in memory and then written. Decided: the cost is stated and not bounded. 1,000,000 IPv4 and 250,000 IPv6 routes take about 72 MB on disk (53 and 77 octets each, with no label and no second next hop). An estimate by reading, not measured: 3 to 12 seconds and 1 to 1.5 GB of temporary heap. Other stop requests and reloads wait meanwhile (`lifecycleMu`). Peers and forwarding do not |
| R-8 | On release, `fib-kernel`'s own sweep comes before the promoted IGP install for a prefix BGP did not re-learn | The `.ci` reads the final kernel route | The sweep waits for the answer to a replay request. The hook removed the stale candidates before that request was sent, so the promoted route is programmed before the answer. Only the limit of 5 minutes sweeps without it |
| R-9 | The record-valid fact is decided only when seeding would run, so a start with `max-delay 0` or `flush-on-stop` true hands the reactor false for a valid record | `TestStartHookHandsRecordValidFact`, `max-delay 0` case | The fact is decided in step 4, before and apart from the seeding conditions of step 5 |
| R-12 | One configured peer that stays down after a restart keeps Ze from selecting and advertising for the whole default bound (D13): `evaluateReleasesLocked` releases nothing until every expected static peer was seen. A router with only dynamic groups expects no static peer, so it releases nothing before the bound and always waits the whole of it. With static peers too, a member that is up holds the wait until its End-of-RIB, and a member that sends none holds it to the bound | AC-11 cases (b) and (c), AC-30 | The RFC requires the wait, and the bound ends it. FRR 10.7.1 and BIRD 3.4.1 wait the whole bound for a peer that stays down too. `show bgp update-delay` says how many peers Ze waits for, and `max-delay` shortens it or turns it off. A neighbor that `shutdown` keeps down is not awaited (AC-27), and removing the neighbor or shutting it down during the wait ends the wait for it (AC-26, AC-27) |
| R-13 | A helper drops the stale routes it kept for Ze before Ze has advertised again, because its own stale limit is shorter than the deferral, or than the restart and the deferral together where it counts from the loss | An outage in a restart whose peer set is incomplete | Ze's own helper keeps them for `end-of-rib-wait`, 360 seconds by default from the return of the session (the parent's D18), so the length of the restart plays no part there. FRR 10.7.1 keeps them until 360 seconds after the loss and no limit was found in BIRD 3.4.1 for plain graceful restart, so 120 seconds fits all three. A peer with a shorter limit needs a lower `max-delay`, which the guide says |
| R-14 | The record stays running however long ago BGP ended: also when BGP or graceful restart was removed from the configuration and comes back months later | AC-14, `TestUnfinishedRunFactLifecycle` | BGP did run on this database before and has restarted, so R is true, and the cost is one deferral window |
| R-20 | After `SIGTERM` or `request shutdown` and a start, the peers hold no route of Ze, and get none until the default deferral ends: the whole bound when a configured peer stays down (D15) | AC-14 (d), (e); `show bgp update-delay` reports the hold | The RFC requires the deferral of every Restarting Speaker (`RFC4724-4.1-5`). It ends at the last End-of-RIB, the bound ends it otherwise, and `max-delay` shortens it or turns it off. The guide says so |
| R-21 | The hook notes a deferral and the bound of every instance then turns out to be zero, because the new configuration has no graceful restart left. `fib-kernel` keeps its longer first timer, so leftover routes stay in the kernel up to the default bound, 30 seconds and `sweep-delay` after its start | The orphan warning of the sweep comes late | It happens at a start without graceful restart that follows a run with it. The stale candidates themselves are removed at the zero bound, so a waiting IGP route replaces a leftover route at once; only a prefix with no other route keeps the old one that long |
| R-10 | A stop whose Loc-RIB holds no BGP best (no peer up yet, every route withdrawn) writes no record, so the next start can never hand the reactor a valid record after it | `TestPrepareWritesRecordWithNoRoutes` | The record is written whether or not a prefix qualifies; a record of the header alone is valid |
| R-11 | Between stop and start, on the same kernel boot, a third party removes Ze's protocol-250 routes, and the record still reads valid | `TestStartHookSeedsOnlyHeldPrefixes` | The start asks the kernel (`ForwardingStateHeld`). A missing prefix is not seeded, so a waiting IGP route is installed at once, and the reactor is told which are missing, which the parent's AC-11 reads for the Forwarding State bit |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Retained BGP routes displaced during deferral (today's defect), or stale candidates outliving deferral and holding back an IGP route until the timer |
| How is it reverted? | One revert per phase; a record left on disk is consumed and removed by the first start that reads it |
| Who else touches this path? | The parent `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects.md` (control plane); the storage restore specs through `restart_recovery.go` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `request restart` of a real `ze` with `fib kernel`, `bgp update-delay max-delay`, a GR peer and a competing OSPF and static route, on the Linux kernel | → | preparation → storage record → `BeforeStart` → stale candidates → `sysrib` → release → sweep | `test/plugin/gr-restart-keeps-bgp-route-over-igp.ci` |
| The same with `bgp-rib` and `sysrib` forked | → | bus events and `RouteViewPath.stale` across the process boundary | `test/plugin/gr-restart-keeps-bgp-route-over-igp-forked.ci` |
| `request restart` of a real `ze` whose VRF `blue` has its own `bgp` block, on the Linux kernel | → | one record for all tables → the VRF seeded when BGP is configured → the sweep of one instance at a time | `test/plugin/gr-restart-vrf-keeps-bgp-route.ci` |
| `bgp update-delay max-delay` in the `bgp` block of a VRF | → | the reactor's hold for each instance and its row in the bound event | `test/plugin/gr-update-delay-per-instance.ci` |
| A start of Ze beside a VPP that kept running, or another writer of `fib-vpp` | → | `fibVPP.run` → `stalesweep.Schedule` → the sweep of one instance | `TestVPPStaleRouteOutlivesTheSelectionDeferral`, which runs the writer over a fake VPP channel |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | The previous run selected an eBGP route for prefix P and left it in the kernel; `ze` came back from `request restart` with `flush-on-stop` false and `max-delay` unset or above zero; an OSPF route for P, ranked behind eBGP, enters the Loc-RIB before P's family is released | The Loc-RIB's best for P is the stale eBGP candidate and the OSPF route is a losing candidate; the routing view entry for P carries `stale`; `sysrib`, internal and forked, emits no FIB change for P; the kernel holds the previous run's route for P, same next hop and priority, for the whole window | The OSPF candidate stays stored, ready for promotion. Prefixes with no stale candidate are untouched |
| AC-2 | The same restart; P's family is released: (a) BGP re-learns P, with the same or another next hop; (b) BGP does not re-learn P, including a family for which the peer sent only End-of-RIB while another family is still deferred | (a) the fresh path replaces the stale one, `sysrib` emits an Add or Update, and `fib-kernel` refreshes P so the final sweep keeps it. (b) the per-family event removes the stale candidate at once, the OSPF route is promoted and installed, and the BGP route is gone from the kernel | A prefix with neither a re-learned BGP path nor another candidate leaves the Loc-RIB, and `fib-kernel` removes its kernel route after `SelectionComplete` (AC-28) |
| AC-3 | The same restart; prefix Q has no retained BGP route; prefix R has one, and a static route for R ranked ahead of eBGP arrives | Q and R are selected and installed in the kernel at once, during deferral | R's stale candidate stays a losing candidate until release removes it |
| AC-4 | After seeding: (a) `bgp-rib` never emits `SelectionComplete`; (b) the bound of every instance is zero when the reactor arms its holds, because the new configuration has no graceful restart left; (c) the start is so slow that BGP arms its hold after the first timer of the hook would have fired; (d) `fib kernel sweep-delay 0`, with `bgp-rib` internal and forked, and `max-delay` unset or above zero | (a) the timer removes the stale candidates the longest bound of all instances plus 30 seconds after the reactor armed its holds, or after the hook when BGP never starts, and the waiting routes are installed. (b) they are removed at once. (c) the candidates that the first timer removed are gone, no IGP route waited longer than that timer, and the start goes on. (d) from its own start on, `fib-kernel` sweeps no retained route before `SelectionComplete`, or before the timer of (a) when that never comes. The `selection-deferred` event of every instance that waits carries the longest bound of all instances of this start plus 30 seconds. In every case the deferral noted for `fib-kernel` is cleared when the stale candidates are released | Routes inserted by live protocols are untouched. In (b) `fib-kernel` sweeps a leftover route with no other candidate later than `sweep-delay` (R-21) |
| AC-5 | A stop that owes no retained-routes record: `flush-on-stop` true in the running configuration, including after a reload changed it; no FIB writer runs that keeps its routes (one that Ze loads itself, for `static`, OSPF, IS-IS, LDP, RSVP-TE or `bgp-epe`, counts as a written one, so a stop with it owes a record); every Restart Time and every Long-Lived Stale Time zero; a planned restart while BGP still selects its routes after the restart before (the parent's AC-11 (q)); `SIGTERM` or `request shutdown`. A start that must not seed: `max-delay 0`, `flush-on-stop` true, an expired grant, a truncated or altered record | No retained-routes record is written by such a stop, and one left by an earlier stop is not reused. Such a start seeds nothing, removes the record, and installs IGP routes at once; BGP's own deferral runs as D13 says. A damaged record is reported under `doctor-bgp-gr-marker` with its fix, and `ze` starts. A start that seeds nothing still hands the reactor its record-valid fact (AC-9) | Non-BGP routes are unchanged. The Restart State bit of the next start is decided by AC-13 to AC-15, not by this record |
| AC-6 | AC-1 to AC-3 with `bgp-rib` and `sysrib` each internal and forked | The Loc-RIB selection, the absence of FIB writes during deferral and the state after release are the same in every placement; `TestRFC4724RestartingSpeakerForwardingState` is green. Commit `d55662dc60` edited it with the approval of an independent test judge, and every assertion stays | The routing view's snapshot, delta and reset guarantees are unchanged |
| AC-7 | The retained routes of router A: its database is backed up, copied, inspected, or restored on router B or into another database directory; A is started twice; A's kernel boots again between stop and start | Only A's first start after the planned restart, on the same kernel boot and database tree, seeds stale candidates. B seeds none. A's second start seeds none. After a kernel boot A seeds none, while the marker still sets the Restart State bit | The marker's own grant is unchanged in each case |
| AC-8 | (a) A full-store restore is accepted with its restart, on a router that preserves forwarding state. (b) A restore is rejected. (c) The retained-routes file cannot be written at `request restart` | (a) the routes follow the marker to the restored tree and are seeded at the next start. (b) no retained-routes file remains. (c) the restart is accepted with its marker, the failure is reported under `doctor-bgp-gr-marker`, and the next start seeds nothing | In (c) the retained BGP routes can be displaced during deferral, as today: RFC 4724 asks for retention "if possible", and refusing the restart would undo the marker's reservation for a full disk |
| AC-9 | The start after a planned restart, on a store fake with an injected kernel boot identity: (a) a valid record of the same boot, with `bgp update-delay max-delay` unset or above zero; (b) the same with `max-delay 0`; (c) the same with `flush-on-stop` true in this start's configuration; (d) a record of another boot; (e) a truncated, altered or length-mismatched record; (f) a marker with no record (the stop flushed, or the write failed); (g) an expired grant; (h) no marker | The reactor BGP builds holds the consumed grant and the record-valid fact the hook decided: true in (a), (b) and (c), false in (d) to (g); in (h) it holds no grant and the fact is false. In (a) and (b), when the kernel no longer holds one recorded prefix, the reactor also holds that prefix as missing, with its network instance, route table and family. A missing prefix says nothing about another instance, or about another forwarding table. It counts for each family that uses its own table: unicast and labeled unicast of one address family. In (c) no plugin preserves under this start's configuration, so the reactor holds every recorded prefix as missing. Only (a) seeds stale candidates. The reactor reads its Forwarding State input only with an unexpired grant | The Restart State bit follows AC-13 to AC-15. The Forwarding State bit of each family follows the parent's AC-11, which reads the fact and the missing prefixes |
| AC-10 | `request restart` with GR, `flush-on-stop` false and the Loc-RIB holding no BGP best (no GR peer has come up, or every BGP route was withdrawn), on a daemon whose BGP does not still select its routes after the restart before (the parent's AC-11 (q)) | The storage owner holds a retained-routes file the marker record names, holding the format version and the boot identity and no route; the next start on the same boot hands the reactor a true record-valid fact, seeds no stale candidate, and installs IGP and static routes at once. The deferral it notes for `fib-kernel` ends as in AC-4 | The ordinary BGP start and every non-BGP route are unchanged: with nothing seeded, no IGP route waits for BGP. BGP's own deferral runs as D13 says |
| AC-11 | `request restart` with graceful restart on every peer, `max-delay` unset, peers A and B configured, `bgp-rib` internal and forked. (a) A sends its End-of-RIB 5 seconds after Ze is back and B 10 seconds after. (b) B never comes up. (c) The router has only dynamic groups | (a) Ze sends no UPDATE and no End-of-RIB to A or B before B's End-of-RIB, then advertises routes chosen from what both sent. (b) The same silence toward A until the default bound expires, then Ze advertises. (c) As (b), however early the peers send their End-of-RIB: Ze cannot know how many will come. During the wait `show bgp update-delay` reports the hold as running, its value, that the value is the default, and how many peers it waits for | A family for which every peer already sent its End-of-RIB is selected without waiting for another family, as today |
| AC-12 | `max-delay` unset, `0` and `45`, each on a cold start and on a restarting start; `establish-wait 10` with no `max-delay`; and a reload that adds `max-delay 60` in the middle of a run | The reload holds nothing: `bgp-rib` goes on selecting, and 60 applies at the next start. Unset: nothing held on the cold start, the default bound on the restarting start. `0`: nothing held on either. `45`: a hold of at most 45 seconds on both. `establish-wait 10` alone is refused at commit with its fix, as today | A configuration with no graceful restart anywhere never has a deferral bound by default, so `max-delay` unset holds nothing there |
| AC-13 | `request restart` with a peer that declares (a) `long-lived` alone, (b) an empty `graceful-restart { }`, (c) `short-lived` with a Restart Time of 30 seconds, where Ze comes back after 60 seconds; (d) `request restart` where no peer declares graceful restart | In (d) nothing is written, the restart is accepted, and the next start sends no code 64 and, with `max-delay` unset, defers nothing. In (a) to (c) the next OPEN to that peer carries R set, and the start defers as D13 says. In (a) the window is the Long-Lived Stale Time (the parent's D16), so with one above zero and a FIB writer that keeps its routes the record is written, and the next start seeds the routes the kernel holds. In (b) every time is zero, so no retained-routes record is written and nothing is seeded. Once the session was Established, a later OPEN to the same peer in the same run carries R clear (`RFC4724-4.2-6`) | In (a) and (b) code 64 lists no family (the decision of 2026-11-22 in `docs/guide/graceful-restart.md`), so it holds no Forwarding State bit. The bits of code 71 of (a) follow the parent's AC-12 (d). In (c) the grant expired, so F is clear and nothing is seeded, as today |
| AC-14 | Ze runs BGP with graceful restart and ends by (a) `kill -9`, (b) a crash, (c) a stop cut off before it told every peer, (d) `SIGTERM`, (e) `request shutdown`; (f) the first start ever; (g) the database of (a) copied to, or restored on, another router; (h) as (a), but the pair could not be created during that run; (i) a planned restart whose start cannot publish the consumption (the store turned read-only) | (a) to (e): the first OPEN to each peer carries R set and F clear for every family of code 64, and the start defers as D13 says. (f) and (g): R clear, and with `max-delay` unset nothing is held. (h): Ze started and ran as usual, `doctor-bgp-gr-marker` reported the failure with its fix, and the next start is cold. (i): R set, F clear, no route seeded, the failure reported, and the retained-routes file removed when the store allows it | The retained routes of an earlier planned restart are never used after (a) to (e): that record was consumed at the start of the run that ended. After (i) a later start can still use the planned record, before its expiry, on the same kernel boot and for prefixes the kernel holds. The F bits of code 71 are clear too (the parent's D16) |
| AC-15 | Who may write the record. (a) Capabilities are published between the acceptance of `request restart` and the stop. (b) They are published by a start that found a pending restore. (c) `bgp-gr` is released for a replacement, and the daemon is killed before the new one declares. (d) A reload removes graceful restart, and the daemon is killed. (e) A reload removes BGP and a later one adds it again, in one daemon run, with graceful restart before and after. (f) `request restart` is refused because its marker cannot be persisted | (a) the planned record is unchanged, and the next start has its grant and its routes. (b) the pending record is unchanged. (c) the next start is a restarting start. (d) the next start sends no code 64 and defers nothing. (e) the second BGP is a restarting start with F clear, no grant and nothing seeded, whether or not the first one could tell every peer that it stopped. (f) the record stays as it was and BGP's routes go on changing in the Loc-RIB | A record of another database tree is reported at each start and left alone until a planned restart replaces it, so the start after any other stop before that is cold |
| AC-16 | Only what the kernel holds. (a) A BGP winner that `sysrib` left unprogrammed at the stop. (b) A recorded prefix whose kernel route another program removed while Ze was down, with an OSPF route for it. (c) A planned restart where peer A negotiated graceful restart and peer B did not, both with routes in the kernel, `bgp-rib` internal and forked. (d) The same prefix in the main table and in a VRF, and the kernel lost one of them. (e) The kernel listing fails | (a) it is not recorded. (b) it is not seeded, and the OSPF route is installed at once. (c) the kernel holds the routes of A and of B while the daemon is down, and both are seeded. (d) only the one still held is seeded. (e) nothing is recorded at the stop, or nothing is seeded at the start, and the failure is reported | `Stop` (after `SIGTERM` or `request shutdown`) still withdraws as today. A route the kernel holds at the start and loses during deferral is not looked at again |
| AC-17 | `request restart` on a router with VRF `blue` (table 1001) that has its own `bgp` block with graceful restart, and an OSPF route in `blue` for a prefix its BGP peer announced: (a) the VRF is untouched while Ze is down; (b) its device is deleted while Ze is down, so Ze makes it again at its start; (c) the configuration of the start gives `blue` another table, or gives table 1001 to another name; (d) VRF `green` has no `bgp` block and imports a BGP route of the default instance; (e) the window of `blue` ended and that of the default instance did not; (f) `max-delay 0` in `blue` only | (a) as AC-1 and AC-2, in table 1001. (b) the OPEN to the peers of `blue` has R set and F clear, no route of `blue` is seeded, and the reactor holds its recorded prefixes as missing. (c) as (b), for F too: a changed table or name means that Ze makes a new device, so `InstanceForwardingPreserved` answers no. (d) the imported route is recorded and seeded in `green`. It stays stale there until the new import replaces it, or until `bgp-rib` announces its family, or `green` as a whole, complete in `green`. Both announcements come after the default instance released the family and its imports were projected (AC-22). (e) F is clear for `blue` and set for the default instance as today. (f) nothing is seeded in `blue`, the default instance is seeded | In (b), (c) and (f) the OSPF route of the VRF is installed at once, and the default instance keeps its routes and its F. In (e) the routes of `blue` are still seeded: the record is valid and the kernel holds them |
| AC-18 | D29. `fib-kernel` holds retained routes in the default table and in table 1001 at its start: (a) both instances announced `selection-deferred`, and the default instance completes while `blue` is deferred; (b) a deferral is noted for `blue` only, with `sweep-delay 0`, which tests `fib-kernel` alone, because BGP's own hook notes every instance when one can defer; (c) both complete at the same moment; (d) a retained route is in a table of no configured instance | (a) the stale routes of the default table are removed, and those of 1001 stay until `blue` completes. (b) those of 1001 stay, and the default table is swept as soon as the system RIB answered the first replay request of `fib-kernel` (AC-35 (e)). (c) both tables are swept. (d) it is removed with the default table's. In (a) and (c) a sweep comes at the answer to the replay request that follows the completion (AC-28) | On a router with no named instance there is one deadline, and its sweep waits for that answer too |
| AC-19 | D28, on a cold start: (a) `max-delay 30` in `blue`, none in the default instance; (b) `max-delay 60` in the default instance, none in `blue`. On a restarting start: (c) unset in both, with graceful restart in `blue` only | (a) the peers of `blue` get no UPDATE before their End-of-RIB or 30 seconds, and the default instance's peers get theirs at once. (b) the reverse. (c) `blue` holds up to 120 seconds, and the default instance holds nothing: neither its peers, nor an IGP route behind a stale candidate (AC-24 (a)). `show bgp update-delay` reports the hold of each instance | An End-of-RIB or a loss of a peer counts in its own instance only |
| AC-20 | D30. A family is deferred in `blue`, and (a) a route of another instance that `blue` imports changes, (b) a VPN route with a matching route target changes, (c) a route of the default table changes, a seeded stale one included, (d) an AIGP cost changes | `bgp-rib` elects and publishes nothing for that family, internal and forked. At the release the leaked and imported prefixes are elected with the others | A family that is not deferred is elected at once, as today |
| AC-21 | (a) a window of 16,781,310 seconds, for the default table and for table 1999; (b) 16,781,311; (c) an intact `ZGR2` file; (d) a record of a later version | (a) written and read back unchanged. (b) refused when it is written, and damaged when it is read. (c) and (d) reported as another version under `doctor-store-integrity`, a cold start, and the next reservation replaces the pair, created running | Windows up to 4095 seconds behave as before |
| AC-22 | `blue` imports routes of the default instance, and every peer of `blue` sent its End-of-RIB while the default instance is still deferred; also two instances that import from each other. The same with `max-delay 30` in `blue`, `max-delay` unset in the default instance (a bound of 120 seconds), `sweep-delay` at `0` and at its default of 30 seconds, and a peer of the default instance that stays down | The completion of `blue` is announced only after the default instance released the family and its routes were projected. The stale imported routes stay in the Loc-RIB and in the kernel until then. The two instances that feed each other both complete. With `max-delay 30`, table 1001 is not swept at 60 seconds (`sweep-delay 0`) or at 90 (the default): the kernel keeps the imported routes until `blue` completes, after the default instance released at 120 seconds | An instance that nothing feeds completes on its own peers, and at once when its bound is zero (AC-24) |
| AC-24 | A restarting start on which one bound is above zero and another is zero. (a) The case of AC-19 (c): graceful restart in `blue` only, nothing feeds the default instance, the record holds routes of both, and an OSPF route waits behind a stale candidate of the default instance. (b) The same, and the default instance imports routes of `blue`. (c) VRF `red` has no `bgp` block, its recorded routes were seeded, and nothing feeds it any more. (d) `max-delay 0` in the default instance, with graceful restart in both. (e) The bound of every instance is zero | (a) `bgp-rib` announces the completion of the default instance as soon as it has the bound event, and sends no `selection-deferred` for it. Its stale candidates go, and the OSPF route is installed at once, not at the hook's timer. `fib-kernel` sweeps the default table `sweep-delay` after its own start, and no earlier, or at the answer to its replay request when that comes later (AC-33). `blue` keeps its routes until its own release. (b) the default instance completes each family when `blue` has released it, and its `selection-deferred` carries the value of `blue`. (c) as (a), in the table of `red`. (d) nothing is seeded in the default instance, and its sweep is as in (a). (e) `bgp-rib` announces nothing, and AC-4 (b) applies | A leftover route that OSPF or a BGP peer brings back before `sweep-delay` is refreshed and stays |
| AC-23 | Redirects. `green` imports on the same router a prefix of `blue`, so the route in `green` redirects into the table of `blue`. In (b) the prefix is a connected one of `yellow`, a VRF without a `bgp` block, because Ze exports connected routes by route target from such a VRF only. After `request restart`, while Ze is down: (a) the route of the prefix is deleted from the table of `blue`; (b) the device of `yellow` is deleted, so Ze makes it again at its start, and the connected prefix is then in its table again; (c) the device of `blue` is deleted, for a route with no next hop that the default instance leaks from `blue`; (d) nothing is touched; (e) the route in the table of `blue` is there and its every next hop is dead, or it is a discard route | (a), (b) and (e): the prefix is not seeded in `green`, and the reactor holds it as missing for `green`, although the redirect is still in the table of `green`. In (b) this holds although the table of `yellow` forwards the prefix again. (c) the same for the default instance, decided when BGP is configured and before the first OPEN. (d) the route is seeded in `green` and is not missing. In each case the kernel route in the table that the redirect names counts whoever owns it | A route of `green` that has a next hop is judged as in AC-16. The missing prefix clears F in `green` for each family that uses its forwarding table (the parent's AC-11). It says nothing about F of `blue`, which AC-17 decides |
| AC-25 | `blue` has a hold of 120 seconds. During it a reload (a) removes `blue` and a later one adds it again with the neighbors of the start, (b) gives `blue` another table, (c) adds `blue` again with other neighbors only, (d) adds `green`, which the start did not know; (e) `blue` comes back after its hold ended | (a) and (b): the reactor advertises nothing in `blue` and `bgp-rib` selects nothing there until each neighbor of the start that is configured again sent a new End-of-RIB, or until 120 seconds after the start. `show network instance blue bgp update-delay` reports the hold with its first `max-delay`. (c), (d) and (e): routes are selected and advertised at once | A changed `max-delay` in the same commit applies at the next start |
| AC-26 | During a hold with neighbors A and B, A is done and B never comes up. (a) A reload removes B. (b) A reload changes B, so Ze removes and adds it. (c) A reload that removes B is refused. (d) A reload adds C | (a) the hold ends as converged when the reload is accepted, in the reactor and in `bgp-rib`. (b) and (c) the hold waits for B until its End-of-RIB or the bound. (d) C is held. It is awaited once it is up with graceful restart and the Restart State bit clear, as a member of a dynamic group is (AC-30), because RFC 4724 Section 4.1 says "all its peers" | `delete bgp peer` is no reload: the next accepted reload or the bound ends that wait |
| AC-27 | A restarting start with graceful restart. (a) `max-delay 60` and `establish-wait 10`, A up and B down. (b) B has `shutdown`, on itself or on its group. (c) The only neighbor has `shutdown`, with no dynamic group. (d) A reload adds `shutdown` to B during the hold, and a later one removes it | (a) nothing is advertised at 10 seconds. The hold ends at the last End-of-RIB or at 60 seconds, and `show bgp update-delay` answers 0 for `establish-wait-seconds`. (b) B is not awaited. (c) nothing is armed, and the bound event says zero. (d) as the removal in AC-26 (a), then B is awaited again if the hold still runs when the later reload is accepted | On a cold start, and in an instance with no graceful restart, `establish-wait` ends the hold as before |
| AC-28 | `fib-kernel` holds stale routes of an instance whose deferral it was told of, and `selection-complete` arrives before the system RIB passed the selected routes on. (a) One route is refreshed after the completion and before the answer to the replay, and one is never refreshed. (b) `blue` completes while the replay for the default instance runs. (c) The system RIB never answers, or refuses the request because its queue is full. (d) BGP defers the instance again before the answer | (a) the refreshed route is never deleted from the kernel, and the other one is deleted at the answer. (b) the answer sweeps the default table only. `blue` is swept at the answer to a second request, which was sent after its completion. (c) the request is sent again every 30 seconds, and the stale routes are swept 5 minutes after the completion with a warning. (d) nothing is swept before the new deferral ends | The labels and the nexthop objects are swept once, after the last instance. An instance whose completion had no `selection-deferred` before it waits for the replay too, and is swept no earlier than `sweep-delay` (AC-24, AC-33) |
| AC-29 | The system RIB, internal and forked, gets a replay request while a change that the daemon's Loc-RIB took before it is not read yet. The same, on a router whose routes change without a pause | The change is passed on before `replay-complete` carries the token of the request. On the second router the replay still ends | Changes that the Loc-RIB took after the request can come after the answer |
| AC-30 | A restarting start with one static neighbor S and a dynamic group, both with graceful restart. S sent its End-of-RIB. A member M of the group (a) is up with the Restart State bit clear and owes its End-of-RIB; (b) as (a), and never sends it; (c) set the Restart State bit, or advertised no graceful restart; (d) never came up; (e) as (a), and its session ends; (f) as (a), and a reload is accepted, one that removes S included | (a) `bgp-rib` selects nothing in the family, and the reactor advertises nothing, before the End-of-RIB of M. (b) the bound ends the wait. (c) and (d) the End-of-RIB of S ends the wait. (e) the end of the session ends the wait for M. (f) as (a) | With dynamic groups alone the wait lasts the whole bound (AC-11 (c)). `show bgp update-delay` counts the configured neighbors only |
| AC-31 | A family of FlowSpec rules is deferred, and `ipv4/unicast` is released first, a session ends, or a validation changes | `bgp-rib` publishes no FlowSpec rule of that family: no firewall rule, no best change and no advertisement. The release of the family selects its rules from every neighbor | The rules of a FlowSpec family that is not deferred follow each change at once, as today |
| AC-32 | A restarting start with a static neighbor S that sent its End-of-RIB and a member M of a dynamic group that owes the last one. M holds the better path to one prefix and the only path to another. The session of M ends, reported to `bgp-rib` in the structured and in the text event form | The family is released and selected after the routes of M left. The path of S is published once for the first prefix. No path of M is published, and nothing is withdrawn | A path of M that graceful restart retains takes part in the selection as a stale path |
| AC-33 | `fib-kernel` starts after `selection-deferred` and before `selection-complete` of an instance (`request plugin restart`, a respawn), so it knows the wait from its note alone. `selection-complete` arrives before the system RIB passed the selected routes on. (a) The answer to the replay comes after `sweep-delay`. (b) It never comes | (a) nothing is deleted from the kernel before the answer. A route refreshed by then stays, and one never refreshed is deleted at the answer. (b) the stale routes are swept 5 minutes after the completion with a warning | An answer that comes before `sweep-delay` sweeps nothing until `sweep-delay` (AC-24 (a)) |
| AC-34 | During a hold with neighbors A and B, A is up and owes its End-of-RIB. One accepted reload removes B or shuts it down, and a later one brings it back. Before `bgp-rib` hears that the later one is accepted, B (a) negotiates and sends its End-of-RIB; (b) negotiates; (c) negotiates with the Restart State bit set; (d) does as in (a) and goes down | (a) and (c) the End-of-RIB of A ends the hold. (b) the hold also waits for the End-of-RIB of B. (d) it waits for the next session of B and its End-of-RIB | The bound ends the hold in each case |
| AC-35 | A VPP that kept running holds stale routes when Ze starts. (a) BGP defers for longer than 30 s, then completes; one route is refreshed before the replay answer, one never. (b) No completion, or no answer. (c) Only `blue` waits. (d) `vpp/adopted`. (e) A writer that starts after BGP completed, so BGP says nothing to it, and the system RIB answers late or never: `fib-vpp` after a restart of the plugin or when VPP connects late, and `fib-kernel` after `request plugin restart` or a respawn | (a) Nothing is removed before the answer; then the refreshed route stays and the other goes. (b) Removed at the bound that `selection-deferred` carries + 30 s, or 5 min after completion. (c) The default instance is swept at 30 s, or at the answer to its replay request when that is later: a request sent after its `selection-complete`, or the writer's first one when BGP says nothing of it; `blue` and the labels wait. (d) No dump, and no sweep before the writer's first replay is answered, 5 min at most. (e) As (d), but the writer reads the routes of VPP, or of the kernel, as it starts | The stale routes of an instance that still waits, and the labels until the last instance is swept, because a label can carry traffic into an instance that waits |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 6 | Restarts a router whose customers are in VRFs | one record for all tables → the VRF seeded once its device is confirmed → deferral, hold and sweep of that instance | `test/plugin/gr-restart-vrf-keeps-bgp-route.ci` |
| 4 | Turns on graceful restart, sets no `update-delay`, and runs `request restart` | restarting start → default bound → deferral in `bgp-rib` and hold in the reactor → End-of-RIB from every peer → first advertisement | `test/plugin/gr-restart-defers-by-default.ci` |
| 5 | Loses the daemon to a crash, or stops the service, and starts it again | running record → restarting start → R set, F clear → deferral | `test/plugin/gr-restart-state-bit-after-kill.ci` |
| 1 | Runs `request restart` on a router where OSPF converges before BGP | preparation → record → pre-tier seed → OSPF loses to stale eBGP → kernel keeps the BGP route → release refreshes it or promotes OSPF | `test/plugin/gr-restart-keeps-bgp-route-over-igp.ci` |
| 2 | Ranks static ahead of eBGP in `rib { distance }` and restarts | the stale eBGP candidate loses → the static route is installed during deferral | `test/plugin/gr-restart-keeps-bgp-route-over-igp.ci` (prefix R) |
| 3 | Restores a backup of router A on router B and starts B | no record beside B's database → cold start | `TestRestartRoutesFollowMarker` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestLocRIBStaleCandidateCompetesAndIsSwept` (`internal/core/rib/locrib`) | AC-1, AC-3: a stale candidate beats a worse distance, loses to a better one, and keeps its mark through `Reselect` | new |
| `TestLocRIBFreshInsertReplacesStale` (`internal/core/rib/locrib`) | AC-2: an equal fresh insert clears the mark and dispatches a change; a stale insert never replaces a fresh path | new |
| `TestLocRIBSweepStaleByFamilyAndSource` (`internal/core/rib/locrib`) | AC-2: the family sweep removes only that family's stale paths of the source and promotes a waiting candidate; the full sweep removes the rest | new |
| `TestRestartRoutesFollowMarker` (`internal/component/config/storage`) | AC-7, AC-8: prepare then consume returns the bytes once; another tree, a second consume, a cold record, a length or digest mismatch return none and remove the file; an accepted restore keeps them and a discard removes them; a failed write still publishes the marker | new |
| `TestRetainedRoutesCodecAndBootIdentity` (`internal/component/bgp/retainedroutes`) | AC-5, AC-7: round trip of every recorded field; a truncated or altered encoding and another boot identity seed nothing | new |
| `TestPrepareWritesRetainedRoutes` (`internal/component/bgp/config`) | AC-5, AC-8: records the selected BGP paths when the running configuration preserves forwarding; writes none for `flush-on-stop` true, also after a reload set it, or when every Restart Time and every Long-Lived Stale Time is zero; leaves out a winner the kernel does not hold (AC-16 (a), (d), (e)); a storage write failure leaves the marker prepared and raises the report | new |
| `TestSecondRestartDuringSelectionWritesNoRecord` (`internal/component/bgp/config`) | AC-5: a second planned restart during the route selection of the first writes no record. The window and the restart are still recorded. It is the parent's test of its AC-11 (q) | new |
| `TestStartHookSeedsOnlyHeldPrefixes` (`internal/component/bgp/retainedroutes`) | AC-9, AC-16: a recorded prefix the forwarding plane no longer holds is not seeded and is handed to the reactor as missing; a held one is seeded, marked stale; an answer that fails seeds nothing (tagged `RFC4724-4.1-1`, positive and negative) | new |
| `TestForwardingStateHeldNeedsEveryPreservingPlane` (`internal/component/plugin/registry`) | AC-9 (c), AC-16: a prefix is held only when every preserving plugin holds it; a preserving plugin with no answer holds nothing; one that flushes is not asked; with no preserving plugin no prefix is held | new |
| `TestForwardingStateHeldListsZeRoutes` (`internal/plugins/fib/kernel`) | AC-16, AC-23: the answer comes from the listing of Ze's own routes, by table and prefix, before the plugin runs; a route of another protocol number does not count as the recorded route; a failed listing holds nothing. For a redirect: held when the table it names has the prefix by a route of any owner; not held when that route is gone, has only dead next hops, discards, or is a redirect; a route with several next hops needs each redirect among them held. The second listing is not made when no recorded route is a redirect | new |
| `TestLocRIBRefusesClosedSource` (`internal/core/rib/locrib`) | AC-16 (c): once a source is refused, its inserts and removals change nothing and dispatch nothing, in every table; other sources go on | new |
| `TestStopForRestartRefusesBGPBeforeFirstClose` (`internal/component/bgp/reactor`) | AC-16 (c), AC-15 (f): the refusal is set before the first session closes, `Stop` never sets it, and a refused restart leaves it unset | new |
| `TestReservationNeverReplacesIntactRecord` (`internal/component/config/storage`) | AC-15 (a), (b), (c): reservation over a planned, pending, restored, running and cold pair changes no byte; over a missing or damaged pair it creates a running one | new |
| `TestSecondBGPStartAsksTheStorageOwner` (`internal/component/bgp/config`) | AC-15 (d), (e): only the first reactor takes the hook's answer; a later one is a restarting start with no grant and no seed; a start with no graceful restart left sends no code 64 and gets a bound of zero | new |
| `TestDeferralBoundFollowsRestartAndMaxDelay` (`internal/component/bgp/config`) | AC-12: the bound for `max-delay` unset, `0` and `45` on a cold and on a restarting start; a configuration with no graceful restart gives none; the default is declared once and both halves read it | new |
| `TestSelectionDeferralArmsOnDefaultBound` (`internal/component/bgp/plugins/rib`) | AC-11: with `max-delay` unset, deferral arms on a restarting start and not on a cold one; it releases on the last peer's End-of-RIB, and at the default bound on a fake clock when a peer never comes up (tagged `RFC4724-4.1-5` and `RFC4724-4.1-8`) | new |
| `TestEndOfRIBDoesNotElectInItsHandler` (`internal/component/bgp/plugins/rib`) | D13: with the election blocked, the handler of an End-of-RIB, of a negotiated event and of a down returns, and the hold is over. The families are announced in the order of their release, and the completion comes last | new (`816a3c21ba`), green in lane 100, 50 times with the race detector; both breaks red there |
| `TestHeldSessionThatEndsHearsItsUpBeforeItsDown`, `TestSessionEndWaitsForTheUpBeingDelivered` (`internal/component/bgp/reactor/peer_up_before_down_test.go`) | D13, the end of a held session: the plugins hear its UPDATEs, one up and one down, and the release tells them nothing more. The down waits for an up that the release is delivering | new (`816a3c21ba`), green in lane 99, breaks red there |
| `TestDownOfAnUpdateDelayedSessionIsNotNegotiatedOnly` (`internal/component/bgp/reactor/session_generation_stamp_test.go`) | D13: the process hears no state while the held session is Established. At its end it hears one up and one down, neither of them negotiated-only | changed (`816a3c21ba`), green in lane 99, break red there |
| `TestKeptUpOfARemovedPeerIsNeverDelivered`, `TestKeptUpIsDeliveredWhenTheReactorStops`, `TestReleaseAfterARemovalDeliversNoUp`, `TestRemovalWaitsForTheUpBeingDelivered` (`internal/component/bgp/reactor/peer_up_before_down_test.go`) | D13, the end of a held session: the plugins hear no up of a removed neighbor, from the end of its session or from the release. They hear it when the reactor stops. The down of a removal waits for an up that is being delivered | new (`816a3c21ba`), green in lane 99, breaks red there |
| `TestReactorPublishesDeferralBoundBeforePeersStart` (`internal/component/bgp/reactor`) | AC-11, AC-12: the reactor publishes the bound once per start of its peers, before the first peer starts, with the default mark; a bound of zero is published too, and an instance with no `bgp` block has a row with zero (AC-24 (c)) | new |
| `TestReloadArmsNoSelectionDeferral` (`internal/component/bgp/plugins/rib`) | AC-12: an accepted configuration that adds or raises `max-delay` in the middle of a run arms no deferral, and selection goes on. Red before the fix | new |
| `TestConsumeLeavesRecordRunning` (`internal/component/config/storage`) | AC-14: reading a planned, restored, running or cold record publishes a running one, and a pending restore stays as it is; the answer says "ran before" for each but the cold one; a second read answers "ran before" with no expiry and no routes; a planned record whose expiry has passed still answers a restarting start (AC-13); a publication that fails answers "ran before" with no grant and removes the routes file (AC-14 (i)) | new |
| `TestUpdateDelayHoldArmsOnDefaultBound` (`internal/component/bgp/reactor`) | AC-11: the same for the first-advertisement hold, and what `show bgp update-delay` reports for a hold that runs on the default | new |
| `TestRestartStateBitOwedWithoutRestartTime` (`internal/component/bgp/config`) | AC-13: preparation with `long-lived` alone, an empty `graceful-restart { }`, and a mix of peers, then the capability bytes of the next start: R set in each, and a window with a routes file for `long-lived` alone and for the mix, none for the empty block. With no peer that declares graceful restart, preparation writes nothing and answers no error, on a store with no reserved pair (AC-13 (d)) (tagged `RFC4724-4.1-4`) | new |
| `TestRestartStateBitEndsAtFirstEstablished` (`internal/component/bgp/reactor`) | AC-13: R stays set across failed attempts and after the window ran out, clears for a peer once its session was Established, and stays set for a peer whose session was not (tagged `RFC4724-4.1-4` and `RFC4724-4.2-6`) | new |
| `TestUnfinishedRunFactLifecycle` (`internal/component/config/storage`) | AC-14: durable before it is relied on, still running after the store was closed and opened again, refused for another database tree, absent from a backup, and a failed write is returned to the caller | new |
| `TestCutOffRunMakesARestartingStart` (`internal/component/bgp/config`) | AC-14: cases (a) to (i) on a store fake: R, F and the bound of the next start (tagged `RFC4724-4.1-4`) | new |
| `TestStartHookHandsRecordValidFact` (`internal/component/bgp/config`) | AC-9: cases (a) to (h) drive the hook with a store fake and an injected boot identity, then build the reactor and read the grant, the fact and the missing prefixes it holds; in (c) every recorded prefix is missing; only (a) seeds; the Forwarding State input equals `ForwardingStatePreserved` of the start's configuration in every case | new |
| `TestPrepareWritesRecordWithNoRoutes` (`internal/component/bgp/config`) | AC-10: preparation over a Loc-RIB with no BGP best writes a header-only record the marker names; consuming it on the same boot gives a true fact and no stale candidate | new |
| `TestBeforeStartRunsBeforeFirstPhase` (`internal/component/plugin/server`) | AC-4: the hook of a selected registration runs before any plugin process is started, an unselected one's does not, and its stop function runs at server stop | new |
| `TestStartHookNotesDeferralForKernelSweep` (`internal/component/bgp/retainedroutes`) | AC-4, AC-10: when the hook returns, `ribevents.ActiveSelectionDeferral` answers the longest `max-delay` of all instances, or the default where it is unset, plus 30 seconds, on a restarting start with `max-delay` unset and on any start with one above zero, seeded or not, and the default instance and every named one answer the same value; it answers zero on a cold start with `max-delay` unset and on any start with `0` in every instance; `SelectionComplete` clears it for its own instance; a bound of zero in every instance, the timer and the stop function each clear all | new |
| `TestSelectionDeferredCarriesReleaseMargin` (`internal/component/bgp/plugins/rib`) | AC-4 (d): with a bound of 30 seconds in `blue` and of 120 in the default instance, the `selection-deferred` of each one carries 150 seconds. Red before the fix | new |
| `TestShortBoundFedInstanceOutlastsItsFeeder` (`internal/plugins/fib/kernel`) | AC-22, `max-delay 30` in `blue`: on a fake clock, which `waitAndSweepStale` has to accept (it calls `time.NewTimer` today), `selection-deferred` of `blue` carries 150 seconds; the stale route of table 1001 is still there after 60, 90 and 120 seconds, with `sweep-delay` at `0` and at 30, and goes at the answer to the replay request that follows the `SelectionComplete` of `blue` (tagged `RFC4724-4.1-6`) | new |
| `TestZeroBoundInstanceCompletesItself` (`internal/component/bgp/plugins/rib`) | AC-24: cases (a) to (d) announce the completion of the instance with the bound zero, at once when nothing that defers feeds it and after its feeder's release otherwise, and `selection-deferred` only for an instance that waits; case (e) announces nothing. Red before the fix | new |
| `TestInstanceThatWaitedForNothingIsSweptAtSweepDelay` (`internal/plugins/fib/kernel`) | AC-24 (a): a completion with no `selection-deferred` before it sweeps the default table `sweep-delay` after the start of `fib-kernel`, not before, and at the answer to the replay request when that time has passed; a `selection-deferred` followed at once by its completion sweeps at that answer, whatever `sweep-delay` is; table 1001 stays (tagged `RFC4724-4.1-6`). The system RIB of this test answers each request at once | new |
| `TestRetainedStaleSweepOnEventsAndTimer` (`internal/component/bgp/retainedroutes`) | AC-4, AC-24 (a): the per-family event sweeps one family of its instance, the final event sweeps that instance alone, the timer is cancelled when every instance completed, a bound of zero in every instance sweeps all, and the timer sweeps what is left when no event arrives | new |
| `TestSelectionDeferralEmitsFamilyCompleteBeforeAllComplete` (`internal/component/bgp/plugins/rib`) | AC-2: a dirty family's event follows its reselection; a route-less family's event is emitted on its End-of-RIB while another family is deferred; the timer path emits one per family | new |
| `TestRetainedDiscardOutlivesTheStartOfTheRIB` (`internal/component/bgp/plugins/rib`) | AC-1, for the discard route of an aggregate: a stale one is still selected after `bgp-rib` started, and the end of route selection still finds and removes it | new |
| `TestSysRIBDeferralRetainsBGPWinnerOverIGP_LocalAndForked` (`internal/component/sysrib`) | AC-1, AC-2, AC-3, AC-6: in both modes an unprogrammed stale winner emits nothing and is not tracked, cascaded or installed by the permission sweep; Q and R are installed; stale to fresh emits an Add with equal fields; a stale winner over a programmed prefix emits an Update | new |
| `TestNamedInstanceSeedNeedsItsDeviceAndTable` (`internal/component/bgp/plugin`) | AC-17 (a) to (c), (e), (f), AC-9, AC-23 (b), (c): what is seeded, what is missing and the F input of each instance, with `InstanceForwardingPreserved` yes, no and unknown; a missing prefix carries its own instance and no other; a route of `green`, and one of the default table, that redirects into an instance that answers no is missing where it was, and the default-table one is not judged before BGP is configured | new |
| `TestRetainedRoutesNameTheirInstance` (`internal/component/bgp/config`) | AC-17 (a), (d), AC-23: the record holds the routes of every table with the name, the table, the path's own instance number and the table a redirect names; a fresh import replaces its stale path | new |
| `TestStartConsumesTheRecordOnce` (`internal/component/bgp/config`) | AC-14 (f), AC-17: a first start with a `bgp` block in a VRF is cold; no second site consumes the record | new |
| `TestSweepLeavesTheInstanceStillDeferred` (`internal/plugins/fib/kernel`) | AC-18 (a), (c), (d): `SelectionComplete` of the default instance leaves the stale route of table 1001, and that of `blue` removes it (tagged `RFC4724-4.1-6`). Red before the fix | new |
| `TestSweepWaitsForANamedInstanceAlone` (`internal/plugins/fib/kernel`) | AC-18 (b): a deferral noted for `blue` only, with `sweep-delay 0`. Red before the fix | new |
| `TestInstanceHoldUsesItsOwnMaxDelay` (`internal/component/bgp/reactor`) | AC-19: each peer obeys the hold of its instance, and the published event has one row for each (tagged `RFC4724-4.1-8`). Red before the fix | new |
| `TestInstanceAddedAgainKeepsTheRestOfItsHold`, `TestNewInstanceDefersNothing` (`internal/component/bgp/reactor`) | AC-25 (a), (c), (d): the first bound counts, and the neighbors of the start end the hold | new |
| `TestInstanceAddedAgainDefersForWhatIsLeft`, `TestResumedHoldElectsNothingBeforeItIsArmed`, `TestInstanceAddedAfterItsHoldEndedDefersNothing`, `TestNewInstanceDefersNothing`, `TestStartOfBGPForgetsInterruptedHolds` (`internal/component/bgp/plugins/rib`) | AC-25: the same for route selection, with the table change of (b) and (e) | new |
| `TestRemovedPeerLeavesTheHold`, `TestReplacedPeerIsStillAwaited`, `TestRefusedReloadKeepsTheHold` (`internal/component/bgp/reactor`) | AC-26 (a) to (d), in the default instance and in `blue` | new |
| `TestReloadDropsRemovedPeerFromDeferral` (`internal/component/bgp/plugins/rib`) | AC-26 (a), (b) for route selection | new |
| `TestRestartingStartHasNoEstablishWait`, `TestNeighborKeptDownIsNotAwaited`, `TestNeighborShutDownByAReloadLeavesTheHold` (`internal/component/bgp/reactor`) | AC-27 (a) to (d) | new |
| `TestNeighborKeptDownIsNotAwaited` (`internal/component/bgp/plugins/rib`) | AC-27 (b) for route selection | new |
| `TestUpdateDelayStatusKeepsWhatArmedTheHold` (`internal/component/bgp/reactor`) | AC-11, AC-12: `show bgp update-delay` names what armed a running hold, whatever a reload writes | new |
| `TestReactorEndsTheWaitOfTheStartHook` (`internal/component/bgp/reactor`) | AC-4 (b): the reactor tells the start hook that every bound is zero | new |
| `TestNoElectionWhileFamilyIsDeferred` (`internal/component/bgp/plugins/rib`) | AC-20: cases (a) to (d), then the release elects the leaked and imported prefixes (tagged `RFC4724-4.1-5`). Red before the fix | new |
| `TestRestartRecordCarriesLongWindows` (`internal/component/config/storage`) | AC-21 (a), (b) | new |
| `TestOtherRecordVersionStartsColdAndIsReplaced` (`internal/component/config/storage`) | AC-21 (c), (d): the version is judged before the size | new |
| `TestFedInstanceCompletesAfterItsFeeders` (`internal/component/bgp/plugins/rib`) | AC-22, AC-17 (d) | new |
| `TestFlowSpecRuleIsNotPublishedWhileItsFamilyIsDeferred`, `TestFlowSpecRuleStaysDeferredWhateverElseChanges` (`internal/component/bgp/plugins/rib`) | AC-31: the release of `ipv4/unicast` (tagged `RFC4724-4.1-5`); a session that ends and a validation that changes | new |
| `TestRoutesOfTheNeighborThatWentDownAreNotSelected` (`internal/component/bgp/plugins/rib`) | AC-32, through each state handler. Red before the fix | new |
| `TestSweepAfterALateStartWaitsForTheReplay` (`internal/plugins/fib/kernel`) | AC-33 (a), (b). Red before the fix | new |
| `TestPeerBackBeforeItsReloadIsAccepted` (`internal/component/bgp/plugins/rib`) | AC-34 (a) to (d). (a), (b) and (c) red before the fix | new |
| `TestVPPStaleRouteOutlivesTheSelectionDeferral` (`internal/plugins/fib/vpp/rfc4724_stale_sweep_test.go`) | AC-35 (a) (tagged `RFC4724-4.1-1`, `4.1-3` and `4.1-6`) | new |
| `TestVPPStaleSweepIsBounded` (the same file) | AC-35 (b) (tagged `RFC4724-4.1-6`) | new |
| `TestVPPSweepsEachInstanceAlone` (the same file) | AC-35 (c) (tagged `RFC4724-4.1-6`) | new |
| `TestVPPAdoptedSweepWaitsForItsReplay` (the same file) | AC-35 (d): the answer comes early, late, never, and while BGP defers | new |
| `TestVPPFirstReplayIsAskedUntilAnswered` (the same file) | AC-35 (e): the first request is sent again until it is answered, also after the last sweep, and not while a replay arrives | new |
| `TestSweepWaitsForTheFirstReplay` (`internal/plugins/fib/kernel`) | AC-35 (e) for `fib-kernel`: answered after `sweep-delay`, and never | new |
| `TestStepSettlesBeforeItSweeps`, `TestFailedSettleSweepsNothing`, `TestOpeningRequestOutlivesTheSweeps` (`internal/component/sysrib/stalesweep`) | AC-35, the schedule alone | new |
| `TestNamedInstanceWithoutBGPIsSweptAtSweepDelay` (`internal/plugins/fib/kernel`) | AC-24 (c) | new |
| `TestRedirectIsJudgedByTheTablesItNames` (`internal/component/bgp/retainedroutes`) | AC-23 (a), (d), (e) | new |
| `TestInstanceWithoutBGPKeepsItsImportUntilItsOwnRelease` (the same package) | AC-17 (d) | new |
| `TestEndedWindowOfOneInstanceClearsItsBitsAlone` (`internal/component/bgp/reactor`) | AC-17 (e) | new |
| `TestReactorPassesOnTheLongestBoundOfAllInstances` (`internal/component/bgp/reactor`) | AC-4 (a) | new |
| `TestInterruptedRouteListingIsReadAgain` (`internal/plugins/fib/kernel`) | AC-16: an interrupted listing is read again, and one that is always interrupted is an error | new |
| `TestRouteRefreshedAfterTheCompletionIsNotSwept`, `TestReplayAnswersOnlyTheInstancesCompletedBeforeIt`, `TestUnansweredReplayIsAskedAgainAndBounded`, `TestDeferralAfterTheCompletionKeepsTheRoutes` (`internal/plugins/fib/kernel`) | AC-28 (a), (b), (c) and (d), in this order | new |
| `TestLabelsAreSweptWithTheLastInstance` (`internal/plugins/fib/kernel`) | AC-28: the labels and the nexthop objects go once, after the last instance | new |
| `TestReplayAnswerFollowsEveryEarlierChange`, `TestReplayDrainEndsWhileRoutesKeepChanging` (`internal/component/sysrib`) | AC-29 | new |
| `TestDynamicMemberUpDuringTheWaitIsWaitedFor`, `TestReloadKeepsTheWaitForADynamicMember` (`internal/component/bgp/plugins/rib`) | AC-30 (a) to (e), and (f), for route selection | new |
| `TestSelectionCompleteAloneDoesNotEndTheHold`, `TestRestartHoldEndsAfterSelectionComplete` (`internal/component/bgp/reactor`) | AC-30 for the reactor: its hold ends after the selection that `bgp-rib` reports, and never at that report alone. They are child 2's tests | new |
| `TestDynamicGroupsAloneWaitForTheBound` (`internal/component/bgp/plugins/rib`) | AC-11 (c) | new |
| `TestEngineHandlersRunInSubscriptionOrder` (`internal/component/plugin/server`) | The order of the bus, on which AC-28 rests: a later subscriber hears an event after the earlier ones acted on it | new |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Retained-routes length in the marker record | 0 (no file) or the exact file length | the file's length | a file shorter than the record says: none returned, file removed | a file longer than the record says: none returned, file removed |
| `bgp update-delay max-delay` | `0..3600` seconds, existing parser; unset is its own case (D13) | `3600`; `0` defers and seeds nothing | refused by the existing parser | refused by the existing parser |
| Retention window (longest sum of the Restart Time and the Long-Lived Stale Time, the parent's D16) | `0..16781310` seconds | `16781310` | `0`: R is set when a peer declares graceful restart, and no retained-routes record is written | refused by the existing parser of the leaf |
| Window of one route table in the `ZGR3` record | `0..16781310` seconds | `16781310` | N-A: unsigned | `16781311`: refused when written, damaged when read |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `gr-restart-vrf-keeps-bgp-route` | `test/plugin/gr-restart-vrf-keeps-bgp-route.ci` | AC-17 (a), (b), AC-18 (a), AC-23 (b), AC-24 (a): Linux, in QEMU. The default instance and VRF `blue` each have a graceful restart peer, and OSPF in `blue` offers a prefix that the BGP peer of `blue` announced. After `request restart` the default instance's peer sends End-of-RIB first: the kernel keeps the BGP route in table 1001 until the peer of `blue` sends its own. A second pass deletes the device of `blue` while Ze is down, and Ze makes it again at its start: F is clear toward the peer of `blue`, and the OSPF route is installed at once. That pass has two more VRFs, both without a `bgp` block. `green` imports the connected prefix of `yellow` by route target, and has a static route for it, ranked behind the imported one. `green` imports the export target of `blue` too, so it waits as long as `blue`. The device of `yellow` is deleted while Ze is down, as that of `blue` is, and the test reads the redirect in the table of `green` after each deletion (A-15). In the configuration of the start `yellow` exports nothing, so no new redirect can come. After the start the table of `yellow` has its connected prefix again, and the static route of `green` takes the prefix at once, while the default instance and `blue` still wait. With `standsOn` (`internal/component/bgp/retainedroutes/start.go`) answering yes for a device made again, the old redirect stays and this check is red. A third pass covers AC-24 (a): graceful restart in `blue` only, and OSPF in the default table offers a prefix that the default instance's BGP peer announced before the restart. The OSPF route replaces the retained one before the peer of `blue` sends its End-of-RIB, and table 1001 keeps its routes until then. Red before the fix | new |
| `gr-update-delay-per-instance` | `test/plugin/gr-update-delay-per-instance.ci` | AC-19 (a), (b): `max-delay` in `blue` only holds the peer of `blue` and not the default instance's, then the reverse. Red before the fix | new |
| `gr-restart-defers-by-default` | `test/plugin/gr-restart-defers-by-default.ci` | AC-11 (a): graceful restart on two peers, no `update-delay`, `request restart`. Peer A sends routes and End-of-RIB first, peer B later with a better path for one of them. A sees no UPDATE before B's End-of-RIB and never sees the losing path. Control: a cold start of the same configuration advertises without waiting. Red before the fix | new |
| `gr-restart-defers-by-default-forked` | `test/plugin/gr-restart-defers-by-default-forked.ci` | The same with `bgp-rib` forked | new |
| `gr-restart-state-bit-without-restart-time` | `test/plugin/gr-restart-state-bit-without-restart-time.ci` | AC-13 (a) and (b): after `request restart` the OPEN each peer receives has R set. Red before the fix | new |
| `gr-restart-state-bit-after-kill` | `test/plugin/gr-restart-state-bit-after-kill.ci` | AC-14 (a), (d) and (f): the first start ever sends R clear; the daemon is killed and started again, and the peer's next OPEN has R set and F clear; then it is stopped by `SIGTERM` and started again, and the next OPEN has R set and F clear again. Red before the fix | new |
| `gr-restart-keeps-bgp-route-over-igp` | `test/plugin/gr-restart-keeps-bgp-route-over-igp.ci` | Linux, in QEMU, with network namespaces: `ze` with `fib kernel`, GR and `max-delay` learns P, R and S from a GR peer, is restarted with `request restart`, and meets an OSPF route for P and Q and a static route for R ranked ahead of eBGP before the peer's End-of-RIB. Reads the kernel table: P keeps its BGP route, Q and R are installed at once, no UPDATE for P, R or S leaves before End-of-RIB; then the peer re-announces R only: P moves to OSPF, and S is removed by the sweep, which comes after the answer to `fib-kernel`'s replay request (AC-28). Red before the fix on P | new |
| `gr-restart-keeps-bgp-route-over-igp-forked` | `test/plugin/gr-restart-keeps-bgp-route-over-igp-forked.ci` | The same scenario with `bgp-rib` and `sysrib` forked, and `fib kernel sweep-delay 0` (AC-4 (d)): the kernel still holds P's BGP route until the peer's End-of-RIB, and S until the sweep after it | new |
| `held-session-leaves-no-route` | `test/plugin/held-session-leaves-no-route.ci` | D13 through `request restart`: a neighbor announces a route, ends its session during the startup delay and comes back without the route. The route is gone from `bgp-rib` and is never advertised | new (`816a3c21ba`), green in lane 99, 80 runs under load |
| `gr-stop-for-good-keeps-no-record` | `test/plugin/gr-stop-for-good-keeps-no-record.ci` | AC-5: after `request shutdown` and after `SIGTERM` no record is left, and the BGP routes leave the kernel (Linux, in QEMU) | new (`cf13df97c4`), green in lane 94, red with either stop preparing a restart |
| `gr-restart-keeps-bgp-route-over-igp-bgp-rib-forked` and `-rib-forked` | `test/plugin/gr-restart-keeps-bgp-route-over-igp-bgp-rib-forked.ci`, `test/plugin/gr-restart-keeps-bgp-route-over-igp-rib-forked.ci` | AC-6: the same scenario with `bgp-rib` alone, then the system RIB alone, in a process of its own | new (`cf13df97c4`), green in lane 94, red with the forked one silent |
| `restart-deletes-no-refreshed-route` | `test/ldp/restart-deletes-no-refreshed-route.ci` | AC-28 (a) and AC-29: Linux, in QEMU, with a forked `sysrib`. After a planned restart the peer sends 1000 of its routes again and leaves one out. The kernel reports the deletion of that one route and of no other | new |

The two `over-igp` tests and the VRF one follow `test/ldp/restart-keeps-bgp-route-at-push-slot.ci`: one `.ci` line driving a registered fixture, `option=needs-linux:caps=net-admin`, `option=storage:value=disk`. Unlike that fixture they restart through the real `request restart`, so the record is written by the path under test.

In the two `over-igp` tests, a second BGP peer has no graceful restart, and the fixture reads the
kernel table while the daemon is down: the routes of both peers are there
(AC-16 (c), A-10). It then deletes one recorded route before it starts the
daemon again, and that prefix takes its OSPF route at once (AC-16 (b)).

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| Restart State bit after a planned restart | `bgp-gr-restart-state-planned-frr`, `bgp-gr-restart-state-planned-bird` | FRR and BIRD, which restart at the same time | D14: the peer reads R set in the OPEN of a restarted Ze whose Restart Time is zero, and sends its routes without waiting for Ze's End-of-RIB | new |
| Restart State bit after a crash | `bgp-gr-restart-state-crash-frr`, `bgp-gr-restart-state-crash-bird` | FRR and BIRD | D15: Ze is killed and started again. The peer reads R set and F clear, drops the routes it kept for Ze, and sends its own at once. Both sides converge. Then the same after `SIGTERM` and a start: R set, F clear, both sides converge | new |
| Default deferral | `bgp-gr-default-deferral` | FRR and BIRD, one of each on one Ze | D13: neither peer receives a route from Ze before both sent their End-of-RIB, and both end with Ze's final choice | new |

D7 itself changes no byte on a BGP session: it is the Restarting Speaker's local
forwarding plane, proven against the Linux kernel in QEMU as
`ai/rules/platform-linux.md` requires.

## Subsystems changed

- `internal/component/config/storage` - the restart record names a private retained-routes file by digest and length; prepare takes the bytes, consume returns them once with the grant, rebind keeps them, discard removes them
- `internal/component/bgp/retainedroutes` - a new package: the record of the selected BGP paths and its encoding; the pre-tier hook, which consumes the marker, seeds the Loc-RIB, subscribes and arms the timer; the wait and its end
- `internal/component/bgp/config` - the preparation, which decides whether a record is owed and hands it to the storage owner; the reactor takes the consumed grant
- `pkg/ze` - the contract of `EventBus.Subscribe`: the in-process handlers of one event run in the order they subscribed
- `internal/component/bgp/plugin` - the BGP registration declares the pre-tier hook and receives the two completion events
- `internal/component/plugin/registry` - `Registration.BeforeStart`
- `internal/component/plugin/server` - calls the hook of each selected registration before the first plugin phase and runs its stop function at stop; the event bus calls in-process handlers in subscription order
- `internal/core/rib/locrib` - the stale mark on `Path`, the stale insert, the sweeps by source and family
- `internal/core/bgp/ribevents` - the per-family completion event
- `internal/component/bgp/plugins/rib` - releases report every family; the per-family event is emitted and declared; a retained aggregate discard stays when the plugin starts
- `pkg/plugin/rpc` - `RouteViewPath.stale`
- `internal/component/sysrib` - carries the mark; declines an unprogrammed stale winner; stale to fresh is a change; a replay answer follows every change taken before the request, and `NewReplayToken` gives each writer its token
- `internal/test/fixture` - the fixtures behind the `.ci` tests, and the two marker callers updated to the new prepare

D13, D14 and D15 add these, and widen the work in the storage, `bgp/config`,
`bgp/plugin` and `bgp/plugins/rib` subsystems above:

- `internal/component/bgp/yang` - the `max-delay` leaf loses its default and its text says what an unset value means
- `internal/component/bgp/reactor` - decides the bound when it arms the hold and publishes it; how long the Restart State bit is owed; makes the Loc-RIB refuse BGP's changes before a planned restart closes a session
- `internal/core/bgp/events` - the deferral-bound event

The rule that only held prefixes are recorded and seeded adds:

- `internal/component/plugin/registry` - `ForwardingStateHeld`, beside `ForwardingStatePreserved`
- `internal/plugins/fib/kernel` - the answer, from its listing of Ze's own routes, and for a redirect from the table it names
- `internal/core/rib/locrib` - the refusal of one source's changes

The rules for each network instance (D28 to D30, the `ZGR3` record) add no
package. They widen the work in these:

- `internal/component/config/storage` - the record of 8192 bytes with windows of 4 bytes; the two calls for the default table alone go
- `internal/component/bgp/plugin` - the marker is consumed in the start hook alone; the named instances, and the default-table routes that redirect into one, are judged and seeded when BGP is configured
- `internal/component/bgp/reactor` - one hold for each instance, one bound event with one row each, the missing prefixes by instance
- `internal/component/bgp/plugins/rib` - `electRoute` elects nothing in a deferred family; the release elects the leaked and imported prefixes too; every instance completes by the completion rule, one with the bound zero too; `selection-deferred` carries the longest bound plus 30 seconds
- `internal/component/sysrib/stalesweep` - the schedule that `fib-kernel` and `fib-vpp` share, moved out of `fib-kernel`: one sweep deadline for each instance, its two events read in the order sent, and no sweep before `sweep-delay` for an instance that waited for nothing
- `internal/plugins/fib/kernel` - one sweep for each instance, when the schedule says so; no sweep of an instance of which BGP says nothing before the first replay request is answered, 5 minutes at most (AC-35 (e))
- `internal/plugins/fib/vpp` - the same (AC-35); starts after `bgp-rib` and `network-instance`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | No new leaf. `bgp update-delay max-delay` loses its `default 0`, because absent and `0` mean different things (D13), and its text says so. `fib kernel flush-on-stop` is used as it is |
| YANG validation constraints | Yes | The range of `max-delay` stays; `establish-wait` with no `max-delay` stays refused |
| YANG custom validators | N-A | No new leaf |
| CLI commands/flags | No | None added |
| CLI grammar (keyword before value) | N-A | None added |
| Editor autocomplete | N-A | None added |
| Functional test for new RPC/API | Yes | `test/plugin/gr-restart-keeps-bgp-route-over-igp.ci` and its forked twin |
| Pipe completeness | N-A | No output command added |
| Env var registration | No | None added |
| Doctor check for runtime dependencies | No | No new runtime dependency: the boot identity file is read at stop and at start, and its absence means no retention |
| Doctor code per problem class | Yes | The existing `doctor-bgp-gr-marker` reports a retained-routes write failure and a damaged record, each with its fix |
| Prometheus counters/metrics | No | None added |
| BGP family surface (new SAFI / capability / attribute) | No | No family, capability or attribute added |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Fixes an RFC 4724 Section 4.1 defect of the existing Restarting Speaker |
| 2 | Config syntax changed? | Yes | The meaning of an unset `max-delay` changes (D13), and rows 6 and 17 follow it: `docs/guide/configuration.md`, `docs/features/bgp-protocol.md` and `docs/architecture/behavior/peer-lifecycle.md` (see `### Documents departed from`). The same three pages say that each network instance has a hold of its own (D28) |
| 3 | CLI command added/changed? | Yes | `show bgp update-delay` reports a hold that runs on the default |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/process-protocol.md`: `RouteViewPath.stale`, the per-family completion event, and the order in which the bus calls the in-process handlers of one event. The comment of `EventBus.Subscribe` in `pkg/ze` carries that order too, and `pkg/ze/README.md` does not |
| 5 | Plugin added/changed? | No | No new plugin |
| 6 | Has a user guide page? | Yes | `docs/guide/graceful-restart.md`, outside its Design decisions section: forwarding retention during deferral, in VRFs too, and when it does not apply; the default deferral after a restart, how to shorten it and how to turn it off (D13); when the Restart State bit is set (D14, D15) |
| 7 | Wire format changed? | No | No byte layout changes. The value of the Restart State bit and the moment of the first UPDATE do (D13 to D15), which row 6 documents and the interop scenarios prove |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md`, as row 4 |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc4724.md`: the new tests tagged on `RFC4724-4.1-1`, `4.1-2`, `4.1-4`, `4.1-5`, `4.1-6`, `4.1-8` and `4.2-6`, with their discrimination records |
| 10 | Test infrastructure changed? | No | Uses the existing fixture and QEMU `.ci` runner |
| 11 | Affects daemon comparison? | No | None |
| 12 | Internal architecture changed? | Yes | `docs/architecture/storage-backends.md` ("BGP graceful-restart permission": the `ZGR3` record, its size, its windows and the third file), `docs/architecture/plugin/rib-storage-design.md` (no election while a family is deferred, and the completion rule), `docs/architecture/fib/README.md` and `internal/plugins/fib/README.md` (one stale sweep for each instance, and the held answer), `docs/architecture/fib/fib-vpp-route-ownership.md` (the sweep of `fib-vpp`), `docs/architecture/rib/unified-locrib.md`, `docs/architecture/hub-architecture.md` (the pre-tier hook beside the boot effect), `docs/architecture/plugin/plugin-relationships.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | The per-family completion event in `ribevents`, the `bgp-rib` sends and the `bgp` receives; the deferral-bound event in `bgp/events`, the `bgp` sends and the `bgp-rib` receives; `Registration.BeforeStart`; the call order of `EventBus.Subscribe`. Both events and that order are described in `docs/architecture/api/process-protocol.md` |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Each phase updates the anchors of the pages in rows 4 and 12 that name a file it changes |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | The `update-delay` examples of the pages in row 2, which say what an unset `max-delay` does |

## Design presentation

### What changes

After `request restart` on a router that keeps its kernel routes, the BGP routes
of the previous run stay candidates in the routing table until BGP has selected
again. An IGP route that BGP would beat no longer replaces a retained BGP route
while selection is deferred. An IGP route that beats BGP, or a prefix BGP did
not hold, is installed at once as before. When BGP releases a family, the routes
it re-learned are refreshed and the others give way to the waiting IGP route.

The routes are remembered in a private file the storage owner keeps beside the
restart marker, next to `database.lock`. It is written with the marker, read
once with it, and never part of a backup. A start on another router, on another
database directory, a second time, or after the kernel booted again uses none
of it.

### Before and after

1. **`request restart`, `flush-on-stop` false, `bgp update-delay max-delay 60`; the kernel holds 198.51.100.0/24 from eBGP; OSPF offers the same prefix 5 seconds after the start, End-of-RIB arrives after 40 seconds.**
   - Before: the kernel route for 198.51.100.0/24 moves to the OSPF next hop at second 5 and back to the BGP next hop at second 40.
   - After: the kernel route keeps the BGP next hop throughout. `show rib 198.51.100.0/24` lists the BGP path `selected` and the OSPF path standing by.
2. **The same restart, and the peer no longer announces 198.51.100.0/24.**
   - Before: OSPF at second 5.
   - After: BGP until the family's End-of-RIB, then OSPF.
3. **The same restart; 203.0.113.0/24 was not a BGP route, or a static route ranked ahead of eBGP covers it.**
   - Before and after: installed at once.
4. **A backup of router A restored on router B, then B started.**
   - Before and after: B starts cold. With the earlier plan of a store key, B would have held A's BGP routes as candidates and kept its own IGP routes for those prefixes out of the kernel for up to `max-delay`.
5. **`request restart` while the configuration filesystem is full.**
   - After: the restart is accepted as today, with one more line under `doctor-bgp-gr-marker` saying the retained routes could not be saved, why, and that this restart can move traffic to IGP routes until BGP has selected.
6. **`request restart` before any GR peer came up, so BGP has selected nothing.**
   - Before: nothing to retain, and the next start is a Restarting Speaker's with the Forwarding State bit read from configuration.
   - After: a record holding no route is written beside the marker. The next start seeds nothing and installs IGP routes at once, and hands the reactor a valid record, which the parent's AC-11 reads for the Forwarding State bit.
7. **`request restart` with graceful restart on two peers and no `update-delay` (D13).**
   - Before: Ze selects and advertises from the first peer that sends routes, then corrects itself when the second one arrives.
   - After: Ze advertises nothing until both peers sent their End-of-RIB, or until the default bound ran out, then sends its final choice once. The first start of the same configuration waits for nothing.
8. **`request restart` with a peer that has only `long-lived` (D14).**
   - Before: the next OPEN says Ze did not restart (R clear).
   - After: R set.
9. **The daemon is killed and started again (D15).**
   - Before: R clear, and Ze advertises at once.
   - After: R set, F clear, so each peer drops the old routes it kept for Ze and sends its own without waiting for Ze. Ze defers as in item 7. After `systemctl stop` (`SIGTERM`) and a start it is the same, but the peers already dropped Ze's routes when it stopped. They get none until the wait of item 7 is over, where today they get them at once. `max-delay 0` turns the wait off.
10. **`request restart` with two peers, where only peer A has graceful restart.**
   - Before: closing the session of peer B can remove B's routes from the kernel before the daemon exits.
   - After: the kernel keeps the routes of both until BGP has selected again.
11. **An operator deletes the kernel route of 198.51.100.0/24 while Ze is down.**
   - After: the prefix is not seeded, so the OSPF route is installed at once. Without the check, OSPF would wait for BGP over an empty kernel slot.
12. **`request restart` on a router with customers in VRF `blue`, which has its own `bgp` block with graceful restart. The configuration is `network { instance blue { table 1001; interface [ eth1 ]; bgp { update-delay { max-delay 60; } ... } } }`. The peers of the default instance are back after 5 seconds, and the peer of `blue` after 30.**
   - Before: `max-delay 60` in `blue` does nothing. At second 5 the default instance is done, and Ze removes the retained routes of every table, those of `blue` included. The customers of `blue` lose the BGP routes until second 30.
   - After: the routes of `blue` stay in table 1001 until the peer of `blue` has sent its routes, or for 60 seconds at most. The default instance does not wait for `blue`.
13. **The same restart, and VRF `green` imports 203.0.113.0/24, a connected prefix of `yellow`, a VRF without a `bgp` block. The device of `yellow` is deleted while Ze is down.**
   - After: the old route of `green` still points at the table of `yellow`, which Ze made again. Ze does not count it as retained, also when the prefix is in that table again. When the start no longer exports the prefix from `yellow`, a waiting route of `green` is installed at once. When `yellow` still exports it, `green` imports it again as a new route as soon as the prefix is back, and that route wins as before the restart.
14. **`request restart` with graceful restart on the peers of `blue` only. The default instance has a BGP peer without it, whose route for 198.51.100.0/24 the kernel kept, and OSPF offers the same prefix.**
   - After: the default instance waits for nothing. Its retained routes stop competing as soon as BGP starts its peers, so the OSPF route is installed then, and not 150 seconds later. A leftover route that nothing brings back goes at `sweep-delay`, or at the answer to the replay request when that is later. `blue` waits for its own peers.
15. **`request restart` where `blue` has `max-delay 30` and imports routes of the default instance, which waits up to 120 seconds for a peer that stays down.**
   - After: the imported routes stay in table 1001 until the default instance has selected, 120 seconds at most. With a deadline made from the 30 seconds of `blue`, they would leave the kernel at second 90 (30, the margin of 30, and the default `sweep-delay` of 30) and come back at second 120.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Copying FRR or BIRD for D15 | Neither knows whether its BGP restarted. FRR sets R for 120 seconds after every start, a first start included, and BIRD only when it was started with `-R`. RFC 4724 gives R to a speaker that restarted |
| Writing running or cold at each change of capabilities (D15) | The reservation also runs between an accepted restart and the stop, and when `bgp-gr` is replaced. It would destroy a permission still to be used, and cold would forget that BGP ran |
| Treating the start after `SIGTERM` or `request shutdown` as cold, by writing cold once every peer was told (D15) | RFC 4724 Section 4.1 says a restarted speaker MUST set R, with no exception for a stop that sent a NOTIFICATION |
| Leaving `fib-kernel` to learn of the deferral from `selection-deferred` alone | The event comes after every plugin phase. With a short `sweep-delay`, or a slow start, the retained routes are swept before it arrives |
| Programming every stale winner in the kernel at the start, in place of asking what the kernel holds | RFC 4724 Section 4.1 leaves the forwarding state alone before route selection, and `fib-kernel` would count the route as refreshed before BGP chose it |
| Keeping only the routes of peers that negotiated graceful restart | RFC 4724 Section 4.1 asks to retain "the BGP routes in the Loc-RIB", with no condition on the peer |
| A store key holding the retained routes | The restorable key space is copied by a backup, so a restore would seed another router: what the marker decision of 2026-12-01 forbids for the marker |
| A record of retained routes written on every clean stop, `SIGTERM` included | The peers were told the session ended and dropped the routes, and Ze sends F clear after such a stop. It also needs a second writer, a drain handler and a once-per-stop latch beside the marker's lifecycle |
| Refusing the restart when the retained routes cannot be written | The marker is reserved in advance so a restart works on a full disk; RFC 4724 asks for retention "if possible" |
| Telling a host reboot from a restart by the command that stopped the daemon | It misses a kernel that boots again after `request restart`; the boot identity covers both |
| Passing the running configuration through the hub's preparation seam | BGP's own reactor already holds the running map a reload replaces, so the hub and `config/infra` stay unchanged |
| Reading ownership of the kernel's leftover routes from `rtm_protocol` or the priority | Ze writes every route as protocol 250, and the priority is the administrative distance, or the metric when that is 0. A distance names no protocol, because `rib { distance }` can give two protocols the same one, and the kernel keeps neither BGP's metric nor the instance number of the path |
| `fib-kernel` waits a fixed time after `selection-complete` | A time proves nothing about what the system RIB passed on. A large table outlasts any fixed time, and a small one waits for nothing |
| The start hook sends a second event once it has removed the stale candidates | One more public event, for an order that the bus can give |
| Holding every IGP install during deferral | Breaks AC-3 and moves cross-protocol selection out of the Loc-RIB |
| Seeding inside BGP's own start, or in a boot effect | BGP starts beside the IGPs and after `bgp-rib`; a boot effect runs after the plugin server started |
| Ordering `ospf`, `isis`, `rib` and `bgp-rib` after `bgp` | Every present and future route producer would need the edge |
| Refusing graceful restart when `max-delay` is unset (D13) | Every configuration with graceful restart would need a second setting to work; the RFC asks for a timer, and a timer can have a default |
| Deferring by default on every start (D13) | A cold start is not a Restarting Speaker's, and it would hold a new router silent for no RFC reason |
| A record of its own for "BGP was running" (D15) | A second file with its own owner, place, tree binding and restore rule, and two records that can disagree about one fact |
| The last-stop key as that fact (D15) | Nothing writes it on a kill, so it would say "restart" or "shutdown" from an older stop, and a backup copies it |
| Inferring a crash from `database.lock` or a left-over process id file (D15) | Both say that a Ze process ran, not that its BGP ran with graceful restart, and not whether the peers were told |
| Writing cold when the record is read, and running once BGP is up (D15) | A crash between the two is taken for a cold start, and each start pays one more write |
| A new field in the configuration the daemon hands each plugin (D13) | Every plugin would carry a field one plugin reads, and the plugin server would have to know a BGP fact |
| Rewriting `max-delay` in the configuration given to `bgp-rib` (D13) | `bgp-rib` would hold a configuration the operator did not write |
| A state-store key for the bound (D13) | It would outlive the start it describes and travel in a backup |
| `bgp-rib` asks BGP for the bound when it starts (D13) | `bgp-rib` starts one tier before BGP, so nobody answers yet |
| Each side computes the default itself (D13) | A forked `bgp-rib` cannot know the kind of start, and two declarations of one number drift apart |
| Treating a crash as a cold start (D15) | The RFC's definition covers every restart, and its latitude for unplanned ones is about the Forwarding State bit alone |
| "BGP ran" kept for each instance (D15) | The RFC speaks of a router whose BGP restarted, and one process runs every instance. 1001 facts could disagree about one restart |
| Seeding the VRFs in the start hook, and removing the routes when the device proves new | For that time a waiting route of the VRF loses to a candidate the kernel does not hold |
| One bound event for each instance (D28) | `bgp-rib` needs every bound to know which feeders still defer, so it would have to guess when the last event came |
| `fib-kernel`, or the start hook, works out which instance feeds which | Import rules and route targets belong to `bgp-rib`. A second reader of them would drift |
| `selection-deferred` carries the instance's own bound plus 30 seconds | A fed instance can wait longer than its own bound, so `fib-kernel` would sweep its table while it still waits (AC-22) |
| `selection-deferred` carries the longest bound of the instance and its feeders | It needs the feeder graph in one more place, and gains only in the failure case, where the completion never comes |
| The start hook or `fib-kernel` ends the wait of an instance with the bound zero | Neither knows which instance feeds it. `bgp-rib` does, and already announces every other completion |
| `fib-kernel` sweeps an instance that waited for nothing at its completion | That is the moment BGP starts its peers. The sweep takes every leftover route of the table, so OSPF and static routes not yet back would leave the kernel |
| A second record version beside `ZGR2`, or a reader kept for it | Nothing is released, so no router has a record to keep. A cold start after the update costs nothing else |
| Windows of 3 bytes in the record | 24 bits hold 16,777,215 seconds, and the parent's D16 asks for up to 16,781,310 |
| One missing prefix clears F in every instance | RFC 4724 Section 3 defines the bit for the routes advertised with an AFI and SAFI, and a session advertises the routes of its own instance. A peer of `green` would drop routes that the kernel still forwards |
| Counting a redirect as held because the kernel holds it | It outlives the route it points at, so Ze would claim forwarding for a prefix that goes nowhere |
| Never recording a redirect | A waiting route would replace a redirect that still forwards, against RFC 4724 Section 4.1 |

### Documents departed from

One is a decision row, the last one, which a later decision supersedes. "Before" quotes each page as it stood before this
spec. The pages say the "After" now, and `## Design documents` quotes that text.

| Document | Section | Before | After | Rationale and doc update |
|----------|---------|--------|-------|--------------------------|
| `docs/architecture/behavior/peer-lifecycle.md` | The startup convergence hold | "An absent `max-delay`, or `max-delay 0`, arms nothing" | Absent arms the default bound on a restarting start and nothing on a cold one; `0` arms nothing | D13, `RFC4724-4.1-5`. Updated in this spec |
| `docs/features/bgp-protocol.md` | Startup convergence hold (`update-delay`) | "An absent `max-delay`, or `max-delay 0`, is the default and holds nothing." | The same change | D13. Updated in this spec |
| `docs/guide/configuration.md` | Startup Convergence Hold (`update-delay`) | "0, the default, disables the hold" | `0` disables the hold and is not the default. The page's advice stays: keep `max-delay` below the time a neighbor keeps stale routes. The parent's D18 changed its sentence on a neighbor that runs Ze: that neighbor keeps the stale routes for its `end-of-rib-wait`, 360 seconds by default, counted from the return of the session | D13. Updated in this spec, with the same text in the schema |
| `docs/guide/graceful-restart.md` | The Two Bits Ze Sets at Connection Time | The Restart State bit follows the marker's window | The bit follows the restart, planned or not, until the session is back | D14 and D15. Updated in this spec |
| `docs/guide/graceful-restart.md` | The Two Bits Ze Sets at Connection Time | "If startup cannot read or durably consume the local marker, the Restart State and Forwarding State bits stay clear." | Both stay clear when the marker cannot be read. When it was read and only its consumption could not be saved, the Restart State bit is set and the Forwarding State bit stays clear | D15, AC-14 (i). Updated in this spec |
| `docs/architecture/storage-backends.md` | BGP graceful-restart permission | "At startup BGP can use an unexpired permission once, after the owner durably publishes a cold record. If the reservation is damaged, provisioning a fresh cold pair gives the next planned restart a clean starting point." | The start and the reservation publish a running record, which says that BGP ran with graceful restart on this database. The permission is still used once, after that publication | D15. Updated in this spec |
| `docs/architecture/storage-backends.md` | BGP graceful-restart permission | "When the running BGP configuration enables graceful restart, the live database owner reserves two 4 KiB files beside `database.lock`." | The owner reserves two files of 8 KiB. A planned restart that keeps forwarding state also writes a third private file, the retained routes, which the record names. That file is not reserved, so a full disk can lose it and not the marker | The windows need 4 bytes each, and the retained routes have no fixed size (D7). Updated in this spec |
| `docs/architecture/storage-backends.md` | BGP graceful-restart permission | "The 4096-byte `ZGR2` record carries a magic header (`"ZGR2"`), mode, sequence, database directory identity, router restart Unix timestamp, optional private recovery digest, a 2-byte (`uint16`) RFC 4724 restart window (`0..4095` seconds, `0` meaning no restart window) for the default routing table (`254`) and every VRF routing table (`1000..1999`), zero padding, and a trailing SHA-256 checksum over the preceding 4064 bytes." | The 8192-byte `ZGR3` record carries the same fields with a 4-byte window for each table (`0..16781310` seconds), one more mode, running, and the digest and length of the retained-routes file. The checksum covers the preceding 8160 bytes | The parent's D16 needs windows of up to 16,781,310 seconds, D15 needs the mode, and the retained routes need the digest and the length. Updated in this spec |
| `docs/architecture/storage-backends.md` | BGP graceful-restart permission | "`PrepareRestartMarkerTables` and `ConsumeRestartMarkerTables` publish and consume per-table deadlines, while `PrepareRestartMarker` and `ConsumeRestartMarker` operate on table `254`." | The two calls for all tables stay, and also carry the retained routes. The two calls for table `254` alone go | One record is consumed once, at one place, for every table. Updated in this spec |
| `docs/architecture/storage-backends.md` | BGP graceful-restart permission | "An intact record carrying an unknown format version (such as an older `ZGR1` or a future version) logs at WARN and cold-starts without granting any restart window, and reservation replaces the pair with a cold `ZGR2` pair." | An intact record of another version, `ZGR2` included, still logs at WARN and starts cold with no window. The reservation replaces the pair with a running `ZGR3` pair | D15 and the new format. AC-21 (c), (d). Updated in this spec |
| `docs/research/vpp-deployment-reference.md` | Design decisions, the row of 2026-11-28 | "VPP is post-release." | VPP is supported in the first release. The row stays as the record of that day, and the page says above its table that it no longer holds | Thomas's decision of 2026-12-30 in `docs/architecture/cli/plugin-modes.md`. The note above the table of the page is on `main` (`879772cece`) |

### Choices for Thomas

None is open, and no phase waits for an answer. The main session took the
decisions below on 2026-12-29 under the criterion in `ai/META-DECISIONS.md`,
"Because nothing is released, documentation can change". Thomas did not rule
them.

- **The wait after a crash.** D15 stands: a crash, a kill and `SIGTERM` are
  restarts, so Ze waits after them by default.
- **The marker storage** is reserved as soon as any peer declares graceful
  restart, whatever its times are (D14).
- **One fallback value for every instance.** `selection-deferred` carries the
  longest bound of all instances of the start plus 30 seconds, because an
  instance can wait for one that feeds it (AC-22).
- **An instance that has nothing to wait for is ended by `bgp-rib`**, at once, or
  when the instances that feed it have released (AC-24).
- **D27: a restarted Ze waits 120 seconds by default.** The rest of this section
  is that decision.

After a restart, Ze
must wait until every peer has sent all its routes before it chooses and
advertises. The RFC asks for an upper limit on that wait and names no number,
except that it has to be "large enough, so as to provide all the peers of the
Restarting Speaker with enough time to send all the routes" (RFC 4724 Section
4.1).

Example: Ze restarts, peer A is back at once, and peer B stays down. A receives
nothing new from Ze until the limit. After a planned restart that kept the
kernel routes, A keeps using Ze's old routes meanwhile. After any other stop, a
crash or `systemctl stop`, A has no route of Ze until the limit.

| Option | Who uses it | What it costs |
|--------|-------------|---------------|
| **120 seconds (chosen)** | FRR 10.7.1 | With a peer that stays down, the others wait 2 minutes |
| 240 seconds (set aside) | BIRD 3.4.1 | The same wait is 4 minutes. A very large table has more time to arrive |
| Shorter, for example 60 seconds (set aside) | Neither | Ze can choose before a large peer has sent its table, then change its mind |

Why 120. It is FRR's number. The other routers keep Ze's old routes long enough:
FRR until 360 seconds after the session was lost, and BIRD with no limit found.
It also equals Ze's own default Restart Time, so the operator meets one number.

What follows from any number:

- When every peer is back, the wait ends early. It lasts to the end only when a
  configured peer stays down. FRR and BIRD do the same.
- A router that has only dynamic groups always waits to the end, because it
  cannot know how many peers will come.
- The first start does not wait. FRR in its restart mode waits there too. A
  start after `systemctl stop` does wait, because the RFC counts it as a restart
  (D15).
- When the other router also runs Ze, it keeps the old routes for its
  `end-of-rib-wait`, 360 seconds by default from the return of the session (the
  parent's D18). A wait of 120 seconds ends well before that.

The operator changes the number with `bgp { update-delay { max-delay 60; } }`,
which also holds a first start, and turns it off with `max-delay 0`.

## Implementation Steps

1. **Phase: wiring.** `Registration.BeforeStart` and its call before the first plugin phase; the stale mark on `Path` and `RouteViewPath`; the per-family event and its two bus declarations. Tests first: `TestBeforeStartRunsBeforeFirstPhase`, and the functional test written and red on P.
2. **Phase: Loc-RIB.** The stale insert and the sweeps. Tests: the three `TestLocRIB...`. Page: `docs/architecture/rib/unified-locrib.md`.
3. **Phase: storage.** The record names the file; prepare, consume, rebind, discard. The `ZGR3` format, and the version judged before the size. The two calls for the default table alone go. Tests: `TestRestartRoutesFollowMarker`, `TestRestartRecordCarriesLongWindows`, `TestOtherRecordVersionStartsColdAndIsReplaced`. Page: `docs/architecture/storage-backends.md`.
4. **Phase: BGP stop and start.** The encoding with the boot identity; preparation; the pre-tier hook consuming, seeding, subscribing and arming the timer; the reactor taking the consumed grant and the record-valid fact. The routes of every table in one file, one consumption for the router, and the named instances seeded when BGP is configured: `TestRetainedRoutesNameTheirInstance`, `TestStartConsumesTheRecordOnce`, `TestNamedInstanceSeedNeedsItsDeviceAndTable`. Tests: `TestRetainedRoutesCodecAndBootIdentity`, `TestPrepareWritesRetainedRoutes`, `TestPrepareWritesRecordWithNoRoutes`, `TestStartHookHandsRecordValidFact`, `TestRetainedStaleSweepOnEventsAndTimer`. Pages: `docs/architecture/hub-architecture.md`, `docs/architecture/plugin/plugin-relationships.md`.
5. **Phase: release.** `bgp-rib` reports every released family and emits the event. `electRoute` elects nothing in a deferred family (D30), and every instance completes by the completion rule: a fed one after its feeders, one with the bound zero too. Tests: `TestSelectionDeferralEmitsFamilyCompleteBeforeAllComplete`, `TestNoElectionWhileFamilyIsDeferred`, `TestFedInstanceCompletesAfterItsFeeders`, and `TestZeroBoundInstanceCompletesItself`, which reads the bound event and so turns green with phase 9. Pages: `docs/architecture/api/process-protocol.md`, `docs/architecture/plugin/rib-storage-design.md`.
6. **Phase: `sysrib`.** The mark in `protocolRoute`; the declined stale winner at the five sites; stale to fresh as a change. Test: `TestSysRIBDeferralRetainsBGPWinnerOverIGP_LocalAndForked`.
7. **Phase: held routes.** It lands with phase 4, because seeding without it can block an IGP route: `ForwardingStateHeld` and its answer, the check at the stop and at the start, and the Loc-RIB's refusal of BGP's changes during a planned restart. Tests: `TestForwardingStateHeldNeedsEveryPreservingPlane`, `TestForwardingStateHeldListsZeRoutes`, `TestStartHookSeedsOnlyHeldPrefixes`, `TestLocRIBRefusesClosedSource`, `TestStopForRestartRefusesBGPBeforeFirstClose`. The hook's note of the deferral for `fib-kernel` lands here too, because seeded routes need it: `TestStartHookNotesDeferralForKernelSweep`. It notes every instance, and `fib-kernel` sweeps one instance at a time (D29): `TestSweepLeavesTheInstanceStillDeferred`, `TestSweepWaitsForANamedInstanceAlone`, `TestShortBoundFedInstanceOutlastsItsFeeder`, `TestInstanceThatWaitedForNothingIsSweptAtSweepDelay`. The redirect rule (AC-23) is part of the held answer. The same schedule for `fib-vpp`, and the wait of both writers for their first replay (AC-35): the five `TestVPP...` tests, `TestSweepWaitsForTheFirstReplay`. Pages: `docs/architecture/fib/README.md`, `docs/architecture/fib/fib-vpp-route-ownership.md`, `internal/plugins/fib/README.md`.
8. **Phase: restarting starts (D14, D15).** The running mode of the marker record, published at the consumption and created at the reservation of a missing or damaged pair; the preparation that writes a planned record whatever the Restart Times, and nothing when no peer declares graceful restart; whether BGP ran before in the answer of the consumption; a later BGP start of the same run; R until first Established. Tests: `TestUnfinishedRunFactLifecycle`, `TestConsumeLeavesRecordRunning`, `TestReservationNeverReplacesIntactRecord`, `TestSecondBGPStartAsksTheStorageOwner`, `TestCutOffRunMakesARestartingStart`, `TestRestartStateBitOwedWithoutRestartTime`, `TestRestartStateBitEndsAtFirstEstablished`, and their two `.ci` tests.
9. **Phase: default deferral (D13).** The default is 120 seconds (D27). One bound for each instance, decided by the reactor when it arms its holds and published to `bgp-rib` as the deferral-bound event, and each peer under the hold of its own instance (D28): `TestInstanceHoldUsesItsOwnMaxDelay`, `gr-update-delay-per-instance.ci`. Tests: `TestDeferralBoundFollowsRestartAndMaxDelay`, `TestReactorPublishesDeferralBoundBeforePeersStart`, `TestReloadArmsNoSelectionDeferral`, `TestSelectionDeferralArmsOnDefaultBound`, `TestSelectionDeferredCarriesReleaseMargin`, `TestUpdateDelayHoldArmsOnDefaultBound`, `gr-restart-defers-by-default.ci` and its forked twin. Pages: those of `### Documents departed from`.
10. **Phase: proof.** The three interop scenarios, the three kernel `.ci` tests green in QEMU (`gr-restart-vrf-keeps-bgp-route.ci` is the third), the `RFC4724-4.1-1`, `4.1-2`, `4.1-4`, `4.1-5`, `4.1-6`, `4.1-8` and `4.2-6` tags and their discrimination records, `docs/guide/graceful-restart.md`, and the owned journal rows marked fixed in the closing commit.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | AC-1 to AC-35 each proven; AC-1 to AC-3, AC-16 (b) and (c), AC-17 (a) and (b), AC-18 (a), AC-23 (b), AC-24 (a) and AC-28 (a) read from the kernel |
| Network instances | Every rule names the instance it reads; a missing prefix, a hold, a sweep and a completion event never act on another instance; `InstanceForwardingPreserved` is never asked at the stop |
| Marker writers | The three moments of the design are the only writers, no path writes cold, and none makes an intact planned or pending record running before a start used it |
| Feature completeness | Internal and forked `bgp-rib` and `sysrib` |
| Correctness | No store key holds the routes; the file is returned once, only with a grant of this tree; another boot seeds nothing; the hook runs before the first phase, and notes the deferral before it returns; `Reselect` keeps the mark; a route-less family emits its event; the timer and the stop function remove what is left and clear the note |
| Data flow | The Loc-RIB sweep never reads `ribevents.ActiveSelectionDeferral`: the hook sets and clears it, and `stalesweep.Schedule` alone reads it, for both writers; the Loc-RIB, storage, `plugin/registry` and `plugin/server` import nothing from BGP |
| Rule: performance | The insert hot path allocates nothing more; `stale` is omitted from every ordinary routing view entry |
| Rule: rfc-compliance | The enforcing code quotes RFC 4724 Section 4.1; the one edit of `TestRFC4724RestartingSpeakerForwardingState`, in `d55662dc60`, has the approval of an independent test judge |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Unit tests of each changed package pass | The scoped package tests, with `-tags ze_bgp` for the BGP packages |
| Kernel proof passes in QEMU | `./le test qemu ci test test/plugin/gr-restart-keeps-bgp-route-over-igp.ci`, the forked twin, and `test/plugin/gr-restart-vrf-keeps-bgp-route.ci` |
| The existing `RFC4724-4.1-1` test keeps every assertion. It was edited once, in `d55662dc60`: a system RIB that answers each replay request was added, and the `RFC4724-4.1-6` claim and the comments follow it | The message of `d55662dc60` carries the `RFC-approved:` line of an independent test judge for it, and `git diff d55662dc60` of `internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go` is empty |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | A truncated, altered, over-long or wrong-version record is rejected whole, reported, and never panics or blocks the start; nothing is seeded before the digest matched |
| Ownership | The file has the marker pair's owner, mode and link checks; a file no record names is never read |
| Resource exhaustion | The length the record states bounds the read; the timer bounds the life of every stale candidate |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test's setup or assertion |
| Test fails on behavior mismatch | Re-read the source named in Current Behavior; if it was misread, back to research |
| The `.ci` fails in QEMU | Read the kernel route table output and the `sysrib` publication trace |
| 3 fix attempts failed | Stop and report the three approaches |

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `reconciler-claims-state-another-owner-installed` | 2026-11-24 | `reselectDeferredFamily` (`rib/selection_deferral.go`), sysrib, fib-kernel `replaceOwnedRoute` (D7, RFC4724-4.1-1) |
| `mandatory-algorithm-absent.md` | 2026-12-22 | default restart defers no route selection: `updateDelayHold.arm`, `installConfig` (D13, RFC4724-4.1-5) |
| `zero-value-as-valid-answer.md` | 2026-12-22 | `prepareGRMarker` reads a zero Restart Time as "no restart to announce" (D14, RFC4724-4.1-4) |
| `mandatory-algorithm-absent.md` | 2026-12-22 | no Restart State bit after a crash: `acceptStop`, `consumeGRMarker` (D15, RFC4724-4.1-4) |

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The retained routes are a private file the marker record names, written and consumed with the marker | A store key; a second record with its own lifecycle | The marker decision of 2026-12-01 (`docs/architecture/storage-backends.md`): a backup never arms another router. One record gives one owner, one tree binding and one consumption |
| A record of retained routes only for a planned stop with a retention window | Every clean stop | After a clean shutdown the peers have dropped the routes. After a crash (D15) nothing proves what the kernel kept, so the next start announces a restart and claims no retained forwarding state |
| A failed write of the routes does not refuse the restart | Refuse, as for the marker | The marker is reserved so a restart works on a full disk; the RFC says "if possible"; the failure is reported |
| The record is bound to the kernel boot | A flag from the reboot command | The kernel's table is what the record describes; any boot empties it |
| Seeding before the first plugin tier through a generic registration hook | BGP's own start; a boot effect; tier edges | It is the only point before every route producer and before `bgp-rib` can complete; a registration field keeps the plugin server free of BGP |
| An unprogrammed stale winner is recorded and not programmed | Emit an Add for it | The RFC forbids updating forwarding state before selection, and an Add would mark the kernel route refreshed in `fib-kernel` before BGP chose it |
| Per-family and final completion on the bus, with a timer | The process-local deferral value alone | A forked `bgp-rib` cannot set it; the timer bounds a `bgp-rib` that never completes |
| BGP's start hook notes the deferral for `fib-kernel` before the first plugin phase, with the existing process-local value | `selection-deferred` alone; a longer default `sweep-delay`; an edge that starts `fib-kernel` after `bgp` | `fib-kernel` reads that value once at its own start, and the bound event comes later. The hook runs in the daemon, so it serves a forked `bgp-rib` too |
| "BGP ran with graceful restart" is one more mode, running, of the restart marker record (D14, D15) | A record of its own; the last-stop key; a lock or process id file; cold at the read and running later; any intact pair, a cold one included | The record already has the owner, the place, the tree binding, the atomic publication and the backup rule this fact needs, and one record cannot disagree with itself. A cold record names no database tree |
| BGP publishes the deferral bound as a bus event before it starts a peer (D13) | A field in the delivered configuration; a rewritten configuration; a state-store key; a question from `bgp-rib`; two computations of the default | The daemon alone knows whether the start is a restarting one. The bus already serves an internal and a forked `bgp-rib` alike, through the queue that carries its peer events |
| Running is published by the start that consumes the record, and no stop writes a record (D15) | Running or cold at each change of capabilities; cold after a stop that told every peer | Only the start uses up a permission. The RFC's MUST on R has no exception for an orderly stop |
| BGP records and seeds only prefixes the kernel holds, and a planned restart stops BGP's changes at the Loc-RIB | Trusting the boot identity alone; keeping only the routes of graceful restart peers; stopping the changes in `bgp-rib` | An unprogrammed stale winner over an empty kernel slot drops traffic. The Loc-RIB is the one point an internal and a forked `bgp-rib` share |
| A restarting start waits 120 seconds by default (D27) | 240 seconds; a shorter bound | FRR's number and Ze's own default Restart Time. The helpers keep the old routes longer. Decided by the main session |
| One `update-delay` hold for each network instance (D28) | One hold for the router | Each instance has its own setting and its own peers, and the hold of one said nothing to the peers of another |
| A hold belongs to the start, and a reload only changes who is left to wait for. Each half keeps the end time and the neighbors of the start by instance name (AC-25, AC-26) | The reactor publishes the bound again; `bgp-rib` keeps the old RIB; such a commit is refused during the hold | No new event and no new wire field. A new publication could reach `bgp-rib` after it elected in the new RIB. A refusal would keep the operator from repairing a VRF for up to an hour. Decided by the main session on 2026-12-29 |
| After a restart `establish-wait` ends no hold where graceful restart is on, and a neighbor kept down by `shutdown` is not awaited (AC-27) | Tell `bgp-rib` of `establish-wait` too; wait for every configured neighbor | RFC 4724 Section 4.1 ends the wait at the markers or the timer alone. A neighbor that opens no session sends no marker, so it would make each restart silent for the whole bound. Decided by the main session on 2026-12-29 |
| `fib-kernel` sweeps one instance at a time (D29) | One sweep after the last instance completed | The RFC orders the removal after route selection, and each instance selects on its own. A slow VRF would keep the stale routes of all the others |
| `electRoute` refuses to elect in a deferred family (D30) | A check in each caller | Four callers had no check. One door cannot be forgotten by the next caller |
| One completion rule: an instance completes when it and its feeders have released, and one with the bound zero counts as released from the start | Each instance completes alone; the hook or `fib-kernel` ends the instances with the bound zero | A fed instance's stale imported routes would be removed, and come back when the feeder ends. Without a completion, an instance with the bound zero would hold back IGP routes until the hook's timer. The second half was decided by the main session on 2026-12-29 |
| `selection-deferred` carries the longest bound of all instances plus 30 seconds | The instance's own bound; the longest of the instance and its feeders | It is the fallback for a completion that never comes, and must outlast every feeder. The feeder graph stays in one place. Decided by the main session on 2026-12-29 |
| `fib-kernel` sweeps an instance that waited for nothing no earlier than `sweep-delay` | Sweep at its completion | The sweep takes the leftover routes of every protocol, and they are not back yet when BGP starts its peers. The drafting agent's choice |
| The bus calls the in-process handlers of one event in the order they subscribed, and `fib-kernel` sweeps at the answer to a replay request sent after the completion (AC-28) | A fixed time after `selection-complete`; a second event from the start hook | The start hook subscribes first, so the replay is answered from a Loc-RIB with no stale candidate left, and the answer says that the selected routes were passed on. The main session's reasoning |
| One record for the router, format `ZGR3`, consumed once at one place | A record for each instance; a second version beside `ZGR2` | One owner and one use. A second consumption in the same start would answer "BGP ran before" on a first start ever |
| A redirect is held only when the table it names forwards the prefix | Trust the route in the kernel; never record a redirect | The kernel keeps a redirect whose source is gone |

## Known Limitations

- A `bgp-rib` that is restarted alone while the hold runs gets no bound and selects at once (R-16). Ze still advertises nothing before the reactor's hold ends.
- A daemon that is killed writes no record of its routes. The next start is a restarting start (D15) but seeds nothing, so an IGP route can replace a BGP route the kernel still holds. RFC 4724 Section 4.1 asks for retention "if possible".
- After `SIGTERM` or `request shutdown` and a start, Ze's peers have none of its routes until the deferral ends (R-20). The operator shortens the wait with `max-delay`, or turns it off with `max-delay 0`.
- After `request reboot`, or a kernel that booted again, the Restart State bit is set and no route is retained. The Forwarding State bit is clear then, because the record is not valid on another boot (the parent's AC-11 (b)). This spec delivers what AC-11 reads: the record-valid fact and the missing prefixes (AC-9), and the record (AC-10).
- A planned restart during the route selection after the restart before writes no record, so the start after it seeds nothing and sends F clear, also when the kernel kept every route (the parent's AC-11 (q)).
- A route the kernel holds at the start and loses during deferral stays a stale candidate until its family is released.
- An external route producer that installs as soon as it starts, without `OnRoutingActivate`, can replace a retained route of a VRF before that VRF is seeded (R-23). The fresh BGP route repairs it at the release.
- A record of another database tree is never used and never replaced by running, so on that router a crash is a cold start until the next planned restart writes a record of its own (AC-15).
- With both FIB writers and a VPP that stops with Ze, a kept BGP route holds the route of another protocol for the same prefix out of the new VPP until the family is released (d1-8). `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-vpp-forwarding-state.md` owns it.

## RFC Documentation (Scope: protocol)

The enforcing code quotes RFC 4724 Section 4.1 above the stale insert and the
sweeps, the preparation and the seeding, the release that emits the per-family
event, and each site where `sysrib` declines a stale winner.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4724 Section 4.1 (`RFC4724-4.1-1`, `RFC4724-4.1-2`, `RFC4724-4.1-3`, `RFC4724-4.1-6`) | With graceful restart enabled, `fib kernel` at its default `flush-on-stop` false and `bgp update-delay max-delay` unset, a planned restart keeps the BGP routes of the Loc-RIB in the kernel, marked stale in the Loc-RIB, against worse-ranked routes through deferral, and refreshes or removes them once selection has run | `flush-on-stop true` retains nothing; `max-delay 0` defers nothing and seeds nothing; `rib { distance }` ranking another protocol ahead of BGP installs that route during deferral | `test/plugin/gr-restart-keeps-bgp-route-over-igp.ci`, `TestLocRIBStaleCandidateCompetesAndIsSwept`, `TestStartHookSeedsOnlyHeldPrefixes`, `TestSysRIBDeferralRetainsBGPWinnerOverIGP_LocalAndForked`; in a VRF `test/plugin/gr-restart-vrf-keeps-bgp-route.ci`, and for `RFC4724-4.1-6` `TestSweepLeavesTheInstanceStillDeferred`, `TestShortBoundFedInstanceOutlastsItsFeeder`, `TestInstanceThatWaitedForNothingIsSweptAtSweepDelay` and `TestVPPStaleRouteOutlivesTheSelectionDeferral` | `TestPrepareWritesRetainedRoutes`, prefix R of the `.ci` |
| RFC 4724 Section 4.1 (`RFC4724-4.1-5`, `RFC4724-4.1-8`, D13) | With graceful restart enabled and nothing else set, a restarting start defers route selection until every peer's End-of-RIB or the default bound | `max-delay 0` never defers; `max-delay N` bounds every start at N seconds; a cold start defers nothing by default | `test/plugin/gr-restart-defers-by-default.ci`, `TestSelectionDeferralArmsOnDefaultBound`; for `RFC4724-4.1-5` also `TestNoElectionWhileFamilyIsDeferred`, and for `RFC4724-4.1-8` in each instance `TestInstanceHoldUsesItsOwnMaxDelay` | `TestDeferralBoundFollowsRestartAndMaxDelay`, `test/plugin/gr-update-delay-per-instance.ci` |
| RFC 4724 Section 4.1 (`RFC4724-4.1-4`) and Section 4.2 (`RFC4724-4.2-6`), D14 and D15 | Every restarting start sets the Restart State bit until the session is back, whatever the Restart Time and whether or not the restart was planned; no other start sets it | The first start ever, and a start with no usable record of this database, stay cold | `test/plugin/gr-restart-state-bit-without-restart-time.ci`, `test/plugin/gr-restart-state-bit-after-kill.ci`, `TestRestartStateBitEndsAtFirstEstablished`, `TestCutOffRunMakesARestartingStart` cases (a) to (e) and (i) | `TestCutOffRunMakesARestartingStart` cases (f) to (h) |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, checkboxes kept unticked
- [ ] No code snippets
- [ ] Subsystems changed names feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks every row Yes / No / N-A with reason

### Goal Gates (MUST pass)
- [ ] AC-1..AC-35 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Scoped unit tests and the three QEMU `.ci` tests pass in the main checkout (run by the main thread; GitHub CI runs whole-tree verification on push)
- [ ] Feature code integrated (`internal/*`, `pkg/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (before the fix)
- [ ] Tests PASS (after the fix)
- [ ] Boundary tests for all numeric inputs
- [ ] QEMU `.ci` tests reading the kernel route table

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] **Commit A:** code + tests + docs + edited spec + journal row closure
- [ ] **Commit B:** `remove plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding.md` only, in the same `./le commit create` script

## Implementation Summary

**Names of the runs.** "Lane N" is one run on the Linux server. Lane 87 ran the tree of
2026-12-31 01:51 (`tmp/session/2026-12-31-014343/scratch/r87.log`), lanes 88 and 89 are
`s88.log` and `s89.log` beside it. Lanes 70, 74 and 84 are `r70.log`, `v74.log` and `w84.log`
in `tmp/session/2026-12-30-073428/scratch`. Lane 90 runs the committed tree
(`~/tmp/win90-claude-s90.log` on the server). A result named here was read in its log.
"Owed" means that no log was read.

### What Was Implemented
- A planned restart records the BGP routes that the kernel holds, for every route table, beside the restart marker (`ea9d75d04b`, `a8a273f431`).
- The start puts them back as stale candidates before the first plugin phase, and only those that the kernel still holds. They compete at BGP's real distance until BGP has selected (`f327cf3035`, `171ac6773c`).
- A restarted Ze waits by default, 120 seconds at most, in each network instance that has a peer with graceful restart. `bgp-rib` gets the bound over the bus (`a8a273f431`, `d55662dc60`).
- The Restart State bit follows the restart: a crash, a kill, `SIGTERM` and a Restart Time of zero included.
- `fib-kernel` and `fib-vpp` sweep one instance at a time, after the answer to a replay request (`28644b1db5`, `8315df73c8`).
- `bgp-rib` elects nothing in a deferred family, FlowSpec rules included, and completes a fed instance after its feeders.

### Bugs Found/Fixed
- A sweep right after `selection-complete` deleted 882 to 933 of 1000 routes that BGP had to learn again (seen in lane 84 with the fix taken out). Covered by `TestRouteRefreshedAfterTheCompletionIsNotSwept` and the two `over-igp` tests.
- The bus called the handlers of one event in the order of a Go map. Covered by `TestEngineHandlersRunInSubscriptionOrder`.
- A `bgp-rib` that started removed the retained discard of an aggregate (`fbc07fd2d1`). Covered by `TestRetainedDiscardOutlivesTheStartOfTheRIB`, for the Loc-RIB alone.

### Documentation Updates
- Landed before the closure: the pages of rows 2 to 17 of the checklist, last in `a608e6ceb3`.
- Written at the closure: `docs/features/bgp-protocol.md` and `docs/guide/configuration.md` said that a member of a dynamic group never counts for the wait, which AC-30 made wrong. `website/data/comparisons/nos.json` and `bgp.json` said that Ze's own restart needs `update-delay`. The news fragment of this spec. `docs/architecture/testing/interop.md`, rows 100 and 101, has the runs of 2026-12-31.
- Second pass of the closure: the LLGR cells of `nos.json` and `bgp.json` (landed in `a37966f438`), and the note above the decision table of `docs/research/vpp-deployment-reference.md`.
- `docs/guide/graceful-restart.md`, "The Routes Ze Keeps While It Restarts": a paragraph on the VPP FIB beside the kernel FIB (d1-8).
- `./le doc check all`: owed after these edits.
- Wiki: it copies `docs/`, so its copies of the pages above stay behind until the next sync.

### Deviations from Plan
- The test plan and `## RFC Documentation` call six tests tagged that carry no RFC tag: `TestSelectionDeferralArmsOnDefaultBound`, `TestRestartStateBitOwedWithoutRestartTime`, `TestRestartStateBitEndsAtFirstEstablished`, `TestCutOffRunMakesARestartingStart`, `TestInstanceHoldUsesItsOwnMaxDelay` and `TestNoElectionWhileFamilyIsDeferred`. The tags are on `TestRFC4724RIBSelectionDeferralPerFamilyAndTimer`, `TestRFC4724SelectionDeferralTimerAndExclusions`, `TestDynamicMemberUpDuringTheWaitIsWaitedFor`, `TestRFC4724OpenInsideTheRestartWindowSetsRestartState` and `TestRFC4724OpenOutsideTheRestartWindowClearsRestartState`. The audits of `RFC4724-4.1-4`, `4.1-5`, `4.1-8` and `4.2-6` answer `enforced` on those.
- `RFC4724-4.1-1` is `partial`. Its row in `standards/rfc/short/rfc4724.md` names each restart after which Ze retains nothing.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Two public pages kept the sentence that a member of a dynamic group never counts | Route selection waits for a member that is up (AC-30), and the advertisement follows the selection | Closure, pages read against `evaluateReleasesLocked` | Both pages corrected |
| approach | The comparison data was in no row of the documentation checklist | Two cells described the defect that this spec fixes | Closure, search of `website/` for `update-delay` | Both cells corrected |
| escalation | No log was found of the tests of `internal/component/config/storage` since `ea9d75d04b`, and none of `internal/core/rib/locrib` since `f327cf3035` | Both packages are green | Closure, search of the session logs | Both ran on the Mac on 2026-12-31 |
| approach | The start puts a route back when each writer that claims to keep its routes holds it. The case of a second writer that lost them was not judged | VPP gets neither the stale BGP route nor the route that waits behind it (d1-8) | Closure, Run 2, `retainedByKernel` read beside `ForwardingStateHeld` | Owned by the VPP spec in Work Not Done |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| D7, retained routes stay candidates | Done | `internal/component/bgp/retainedroutes/start.go` `judge`, `putBack`; `internal/core/rib/locrib/stale.go` `InsertStale` | Kernel proof in lane 87 |
| D13, D27, default bound of 120 seconds | Done | `internal/component/bgp/reactor/deferral_bound.go` `DeferralBound`; the end of a held session `peer_up_delivery.go` `settlePeerUp`; the election outside the handlers `selection_deferral.go` `settleOwed` in `bgp-rib` | The rules of 2026-12-31 are in `816a3c21ba`. Two reviews of that code on the same day: three defects, then none |
| D14, D15, the bit follows the restart | Done | `internal/component/config/storage/restart_marker.go` `consumeRestartRecord`, `saysBGPRan` | |
| D28, one hold for each instance | Done | `internal/component/bgp/reactor/deferral_bound.go` `deferAtStart` | |
| D29, one sweep for each instance | Done | `internal/component/sysrib/stalesweep/schedule.go` `Step` | |
| D30, no election while deferred | Done | `internal/component/bgp/plugins/rib/rib_bestchange.go` `electRoute` | |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1, AC-2, AC-3 | Done | `gr-restart-keeps-bgp-route-over-igp` and its forked twin, lanes 87 and 94; red without the seeding, lane 84 | |
| AC-4 | Done | `TestRetainedStaleSweepOnEventsAndTimer`, `TestReactorEndsTheWaitOfTheStartHook`; (d) the forked twin | |
| AC-5 | Done | `TestPrepareWritesRetainedRoutes`, `TestStartHookHandsRecordValidFact`, `TestSecondRestartDuringSelectionWritesNoRecord`; no record after `SIGTERM` or `request shutdown`: `TestOnlyRestartPreparesGracefulRestart` and `gr-stop-for-good-keeps-no-record`, lane 94 | |
| AC-6 | Done | `TestSysRIBDeferralRetainsBGPWinnerOverIGP_LocalAndForked`; in the kernel both internal, both forked, and each one forked alone, lane 94 | |
| AC-7 | Done | `TestRestartRoutesFollowMarker`, `TestRetainedRoutesCodecAndBootIdentity` | The storage package is green on the Mac, 2026-12-31 |
| AC-8 | Done | (a) `TestAcceptedRestoreSeedsRetainedRoutes`; (a), (b) `TestRestartRoutesFollowMarker`; (c) `TestPrepareWritesRetainedRoutes` | The storage package is green on the Mac, 2026-12-31 |
| AC-9, AC-10 | Done | `TestStartHookHandsRecordValidFact`, `TestStartHookSeedsOnlyHeldPrefixes`, `TestPrepareWritesRecordWithNoRoutes` | |
| AC-11 | Done | (a) `gr-restart-defers-by-default` and its forked twin; (b) `TestSelectionDeferralArmsOnDefaultBound`, `TestUpdateDelayHoldArmsOnDefaultBound`; (c) `TestDynamicGroupsAloneWaitForTheBound`; `bgp-gr-default-deferral` | |
| AC-12 | Done | `TestDeferralBoundFollowsRestartAndMaxDelay`, `TestReloadArmsNoSelectionDeferral` | |
| AC-13 | Done | (a), (b) `gr-restart-state-bit-without-restart-time`; (c), (d) `TestRestartStateBitEndsAtFirstEstablished`, `TestRestartStateBitOwedWithoutRestartTime` | |
| AC-14 | Done | (a), (d), (f) `gr-restart-state-bit-after-kill`; the rest `TestCutOffRunMakesARestartingStart` | `TestUnfinishedRunFactLifecycle` is in the storage package, green on the Mac, 2026-12-31 |
| AC-15 | Done | (d), (e) `TestSecondBGPStartAsksTheStorageOwner`; (f) `TestStopForRestartRefusesBGPBeforeFirstClose`; (a) to (c) `TestReservationNeverReplacesIntactRecord` | The storage package is green on the Mac, 2026-12-31 |
| AC-16 | Done | (b), (c) the two `over-igp` tests; (a), (d), (e) `TestForwardingStateHeldListsZeRoutes`, `TestPrepareWritesRetainedRoutes` | |
| AC-17 | Done | (a), (b) `gr-restart-vrf-keeps-bgp-route`; (c), (e), (f) `TestNamedInstanceSeedNeedsItsDeviceAndTable`, `TestEndedWindowOfOneInstanceClearsItsBitsAlone`; (d) `TestInstanceWithoutBGPKeepsItsImportUntilItsOwnRelease` | |
| AC-18 | Done | (a) `gr-restart-vrf-keeps-bgp-route`; the rest `TestSweepLeavesTheInstanceStillDeferred`, `TestSweepWaitsForANamedInstanceAlone` | |
| AC-19 | Done | (a), (b) `gr-update-delay-per-instance`, lane 87; (c) `TestReactorPublishesDeferralBoundBeforePeersStart` | |
| AC-20 | Done | `TestNoElectionWhileFamilyIsDeferred` | |
| AC-21 | Done | `TestRestartRecordCarriesLongWindows`, `TestOtherRecordVersionStartsColdAndIsReplaced` | The storage package is green on the Mac, 2026-12-31 |
| AC-22 | Done | `TestFedInstanceCompletesAfterItsFeeders`, `TestShortBoundFedInstanceOutlastsItsFeeder` | |
| AC-23 | Done | (b) `gr-restart-vrf-keeps-bgp-route`, red when a device made again counts (lane 87); the rest `TestRedirectIsJudgedByTheTablesItNames`, `TestNamedInstanceSeedNeedsItsDeviceAndTable` | |
| AC-24 | Done | (a) `gr-restart-vrf-keeps-bgp-route`; `TestZeroBoundInstanceCompletesItself`, `TestInstanceThatWaitedForNothingIsSweptAtSweepDelay` | |
| AC-25, AC-26, AC-27, AC-34 | Done | The unit tests that the TDD plan names for each, in the reactor and in `bgp-rib` | |
| AC-28, AC-29 | Done | The four replay tests of `fib-kernel`, `TestReplayAnswerFollowsEveryEarlierChange`; `restart-deletes-no-refreshed-route`, lanes 84 and 94 | |
| AC-30, AC-31, AC-32 | Done | The unit tests that the TDD plan names for each | |
| AC-33 | Done | `TestSweepAfterALateStartWaitsForTheReplay` | |
| AC-35 | Done | The five `TestVPP...` sweep tests over a fake VPP channel, lane 90; `TestSweepWaitsForTheFirstReplay` | No run beside a real VPP |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| Every named unit test | Exists | One function of that name for each, searched on 2026-12-31 | The storage and Loc-RIB packages are green on the Mac, 2026-12-31 |
| The kernel tests and `restart-deletes-no-refreshed-route` | Pass | `test/plugin`, `test/ldp` | Promoted in `cf13df97c4`, green in lanes 93 and 94 |
| Five interop scenarios | Pass | `test/interop/scenarios` | Lanes 70, 74 and 89 |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| The directories of `## Subsystems changed` | Changed | Commits `f327cf3035` to `a608e6ceb3` |

### Audit Summary
- **Total items:** 35 criteria
- **Done:** 35
- **Partial:** 0
- **Skipped:** 0
- **Changed:** the place of the RFC tags (Deviations)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| An IGP route no longer replaces a retained BGP route during the wait | functional, Linux kernel in QEMU | `gr-restart-keeps-bgp-route-over-igp` passes in lane 87. Without the seeding (lane 84) the kernel "changed the retained route of 10.254.0.0/24", from 192.0.2.3 to the OSPF next hop 192.0.2.1 |
| The same with `bgp-rib` and `sysrib` forked | functional, QEMU | The forked twin passes in lane 87, and is red in lane 84 without the seeding |
| The same in a VRF | functional, QEMU | `gr-restart-vrf-keeps-bgp-route` passes in lane 87, and is red in lane 84 for table 1001 |
| A restarted Ze waits by default | interop | `bgp-gr-default-deferral` with FRR and BIRD passes in lane 74, and is red without the default bound |
| R after every restart, F clear after a crash | interop | `bgp-gr-restart-state-planned-frr`, `-bird`, `bgp-gr-restart-state-crash-frr` and `-bird` pass, with a red for each in lanes 70 and 89 |
| Each VRF has its own hold | functional, QEMU | `gr-update-delay-per-instance`, lane 87 |
| A session that ends during the wait leaves no route behind | functional | `held-session-leaves-no-route` passes 80 times under load on Linux (the message of `816a3c21ba`) |
| Stale routes stay in a VPP that kept running until BGP has selected (AC-35) | unit, against a fake VPP channel | The five `TestVPP...` sweep tests, lane 90. No run beside a real VPP proves it |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Retained routes in VPP: they are neither recorded nor put back | `fib-vpp` does not say that it keeps its routes | `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-vpp-forwarding-state.md` |
| Both FIB writers with a VPP that stops with Ze: a kept BGP route holds another protocol's route out of the new VPP until BGP has selected (d1-8) | Whether a route that one plane lost counts as held needs a design. Its open questions have the case | `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-vpp-forwarding-state.md` |
| FlowSpec rules over a restart | They are in no record and are not kept | `plan/release/fixes/spec-bgp-graceful-restart-flowspec-rules.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Verdict | CLEAN after Run 2: 0 BLOCKER and 0 ISSUE open |
| Artifact | The main thread records it with `./le spec review record`, which prints the path |
| `./le spec review check` | not run |
| Rounds | 2 at this closure. The review rounds of the implementation are in the handoffs |
| Reviewer lenses used | Run 1: record format and hostile input; start hook, wait and sweep order; pages and comparison data; criteria against tests and logs. Run 2: locks and goroutine order in the two holds; what a stale winner does in each FIB writer; comparison data against the code |

### Run 1 (closing agent, which wrote none of the code)

This run is from before the rules that D13 got on 2026-12-31 and does not cover their code.

Read whole: the package of the retained routes, the sweep schedule, the restart files of the
storage owner, the held answer of `fib-kernel`, the completion rule of `bgp-rib`, the deferral
bound of the reactor, and the call of the start hook. Not read whole: the hold of `bgp-rib`
and of the reactor, `sysrib`, and the two FIB writers. No defect was found in the code read. A
record from disk reaches no `panic`, and is refused whole when one value is wrong.
`./le repo check` and `./le test weakened check` are red. The lines seen are on files of other
work.

| # | Severity | Finding | State |
|---|----------|---------|-------|
| d1-1 | ISSUE | Two pages said that a dynamic group member never counts for the wait | fixed, needs a fresh reader |
| d1-2 | ISSUE | `nos.json` and `bgp.json` described the defect as present | fixed, needs a fresh reader |
| d1-3 | ISSUE | No news fragment | written, needs a fresh reader |
| d1-4 | ISSUE | No log of the storage and Loc-RIB packages | fixed: both green on the Mac, 2026-12-31 |
| d1-5 | ISSUE | `./le spec design check` is red: the row of 2026-09-18 on `peer-lifecycle.md` had no verdict here | fixed: row written, and the judge approved the design on 2026-12-31 |
| d1-6 | NOTE | Six tests are called tagged and are not | recorded in Deviations |
| d1-7 | NOTE | `docs/research/vpp-deployment-reference.md` opens with "not supported in the first release", and says the opposite above its decision table | reported. Other work has that page open |

### Run 2 (2026-12-31, a second closing agent, which wrote none of the code and none of Run 1's edits)

Limited to what Run 1 did not read whole and to the rules that D13 got in `816a3c21ba`.

Read whole: `deferral_bound.go`, `update_delay.go`, `peer_up_delivery.go` and
`peer_removal.go` in the reactor; `selection_deferral.go` and `selection_completion.go` in
`bgp-rib`; `sysrib.go`, `fibimport.go`, `stale_winner.go` and `stalesweep/schedule.go`;
`fibkernel.go`, `fibkernel_replay.go` and `forwarding_held.go` of `fib-kernel`; `fibvpp.go` and
`register.go` of `fib-vpp`. Read in part: `sessionDown`, the worker of the system RIB with its
replay, the start of `fib-kernel`, and `routesource.go` of `fib-vpp`. The rest of `sysrib` and
of the two writers was not read.

No defect in the rules of D13. A release is decided under the lock of the hold and elected by
one goroutine (`oweLocked`, `settleOwed`), and the end of the hold is reported after the last
election (`takeCompletion`). Each session has one peer-up, and the end of the session waits for
it (`claim`, `settlePeerUp`); a removed peer gets none after its down (`awaitClaimedPeerUp`).
One finding, d1-8, is about two FIB writers together.

| # | Severity | Finding | State |
|---|----------|---------|-------|
| d1-1 | ISSUE | Two pages on dynamic group members | resolved: a fresh reader confirmed both pages on 2026-12-31. They say what `evaluateReleasesLocked` does |
| d1-2 | ISSUE | The LLGR and graceful restart cells of `nos.json` and `bgp.json` | resolved: read against `forwardingStateKept` (`internal/component/bgp/reactor/peer_gr_flags.go`), `Record` and `ForwardingStateHeld`. The cells and their source lines are true |
| d1-3 | ISSUE | The news fragment | resolved: a fresh reader confirmed it on 2026-12-31. Run 2 moved `docs/guide/graceful-restart.md` from `checked` to `pages`, because work under the umbrella changed that page |
| d1-7 | NOTE | `docs/research/vpp-deployment-reference.md` contradicted itself | resolved: `879772cece` corrected its opening line, and this closure completes the note above its decision table |
| d1-8 | ISSUE | With `fib { kernel { } vpp { } }` and a VPP that stops with Ze (on the appliance, in a container), a planned restart can cut traffic. The kernel still holds the recorded routes, so `Start.judge` puts them back, because `ForwardingStateHeld` asks `fib-kernel` alone. `recomputeForwarding` publishes nothing for a stale winner (`retainedByKernel`), and the OSPF, IS-IS or static route of the same prefix loses to it. The new VPP then has no route for that prefix until the family is released, 120 seconds at most by default. Before this spec the other route went into VPP at once. Read, not run | resolved: the main session accepted `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-vpp-forwarding-state.md` as its owner on 2026-12-31. The defect itself is not fixed. Putting nothing back would lose the routes of the kernel, which `RFC4724-4.1-1` protects, so the answer needs the design of that spec. `docs/guide/graceful-restart.md`, "The Routes Ze Keeps While It Restarts", tells the operator about it, read against `ForwardingStateHeld` and `retainedByKernel` |
| d1-9 | NOTE | The note above the BGP GR table of `nos.json` says that Ze sets its forwarding bits "only after a planned restart". `forwarding-state-always` sets them at every start, for a router that forwards nothing. The cell of the LLGR row says so | reported |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| d1-1 | ISSUE | Stale sentence on dynamic group members | `docs/features/bgp-protocol.md`, `docs/guide/configuration.md` | Both say what `evaluateReleasesLocked` does |
| d1-2 | ISSUE | Stale comparison cells | `website/data/comparisons/nos.json`, `bgp.json` | New text and new source links |
| d1-3 | ISSUE | Missing fragment | `website/changes/fragments` | Written |
| d1-7 | NOTE | The page contradicted itself about VPP in the first release | `docs/research/vpp-deployment-reference.md` | Opening line in `879772cece`, the note above the decision table in this closure |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| The two `over-igp` tests, `gr-restart-vrf-keeps-bgp-route.ci`, `gr-update-delay-per-instance.ci` | yes | under `test/plugin`, committed in `cf13df97c4` |
| The two `gr-restart-defers-by-default` tests and the two `gr-restart-state-bit` tests | yes | `find test`: under `test/plugin` |
| `internal/component/bgp/retainedroutes`, `internal/component/sysrib/stalesweep` | yes | Read on 2026-12-31 |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 to AC-3, AC-16 (b), (c) | The kernel keeps the routes | Lane 87: `qemu over-igp rc=0`, `qemu forked rc=0` |
| AC-17 to AC-19, AC-23, AC-24 | The VRF rules | Lane 87: `qemu vrf rc=0`, `qemu delay-ni rc=0`, `qemu red-vrf-stands-on rc=1` |
| AC-4, AC-9 to AC-12, AC-20, AC-22, AC-25 to AC-34 | Unit tests | Lane 87: `rib`, `rea`, `ret`, `bcfg`, `bplg`, `sysrib`, `sweep`, `kern` with rc=0. Lane 90 repeats `rib`, `ret`, `bcfg` with rc=0 |
| AC-35 | Sweep of `fib-vpp` | Lane 90: `unit vpp rc=0` |
| AC-13, AC-14 | The Restart State bit | Lane 88: no failure in 80 runs of each of the two `.ci` tests. Lane 90: `ci promoted rc=0` |
| AC-7, AC-8, AC-15 (a) to (c), AC-21 | Storage | The storage and Loc-RIB packages green on the Mac, 2026-12-31 |
| AC-5, AC-6 | Stops for good, and one RIB forked alone | Lane 94: `qemu stop`, `igp-bgp-rib` and `igp-rib` rc=0, `red-shutdown`, `red-sigterm`, `red-igp-bgp-rib` and `red-igp-rib` rc=1 |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `request restart`, OSPF and static competing | `gr-restart-keeps-bgp-route-over-igp.ci` | The fixture was read: it restarts with `request restart`, watches the kernel over netlink, and requires that no neighbor got an UPDATE during the wait |
| The same, forked | the forked twin | Lane 87 |
| `request restart` with a VRF | `gr-restart-vrf-keeps-bgp-route.ci` | Lane 87 |
| `max-delay` in a VRF | `gr-update-delay-per-instance.ci` | Lane 87 |
| A start of Ze beside a VPP that kept running | none | `TestVPPStaleRouteOutlivesTheSelectionDeferral`, lane 90 |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `unit rib` in lanes 87 and 90, and the forked kernel test in lane 87 |
| A-2 | confirmed | `unit bcfg` in lanes 87 and 90, and `over-igp` in lane 87 |
| A-3 | confirmed | `unit srv` in lane 87: the one test that failed is `TestDenyEntryCoversAPathValueWhereverItIsTyped`, of other work |
| A-4 | confirmed | `unit rib`, and `over-igp`, which requires that no neighbor got an UPDATE during the wait |
| A-5 | confirmed | The forked kernel test in lane 87. Its `max-delay` of 600 seconds is longer than the test |
| A-6 | confirmed | The storage and Loc-RIB packages are green on the Mac, 2026-12-31 (d1-4) |
| A-7 | confirmed | `unit bcfg`, the case where a reload made the plane flush |
| A-8 | confirmed | `unit rea` in lane 87, and `gr-restart-defers-by-default-forked`, no failure in 80 runs on 2026-12-30 |
| A-9 | confirmed | `unit bcfg`, and `gr-restart-state-bit-after-kill`, no failure in 80 runs in lane 88 |
| A-10 | confirmed | `over-igp` in lane 87, which reads the kernel while Ze is down |
| A-11 | confirmed | `unit kern` in lane 87, and the seeding in `over-igp` before `fib-kernel` runs |
| A-12, A-13, A-15 | confirmed | `gr-restart-vrf-keeps-bgp-route` in lane 87 |
| A-14 | confirmed | `unit rib` in lanes 87 and 90 |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Startup hold, two pages | `deferAtStart`, `instanceDeferrals`, `awaitedPeers` | Yes, after the correction of d1-1 |
| The comparison cells on graceful restart and LLGR | `forwardingStateKept`, `Record`, `DeferralBound` | Yes, Run 2 |
| The one `departs` row: VPP is in the first release | The decision of 2026-12-30, `docs/architecture/cli/plugin-modes.md` | Yes, the page says it above its table |
| "The Routes Ze Keeps While It Restarts", `docs/guide/graceful-restart.md` | `Record`, `selectedRoutes`, `consumeRestartRecord` | Yes |
| The architecture pages of row 12 of the checklist | Their quotes in `## Design documents`: `./le spec design check` names no quote that is gone | Quotes hold. The pages were not read whole at the closure |
