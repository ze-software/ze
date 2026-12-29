# Spec: bgp-graceful-restart-rfc-defects-1-deferral-forwarding

| Field | Value |
|-------|-------|
| Status | design |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | RFC 4724 Section 4.1 requires a Restarting Speaker to retain BGP forwarding state across restart while route selection is deferred; competing IGP routes currently overwrite retained BGP routes in the kernel during deferral. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-22 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Split from `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects.md` (D7,
recorded 2026-11-24 from journal row
`reconciler-claims-state-another-owner-installed`). The parent owns D5a, D5b,
D8 to D12, D16 to D18, V1, I1, its own acceptance criteria and its journal
rows. This child owns D7 and, since 2026-12-22, D13, D14 and D15 (below), the
acceptance criteria AC-1 to AC-16 and the journal rows in `## Owned journal
rows`. AC-1 to AC-8 and AC-16 cover the retained routes. AC-9 and AC-10 carry
what the parent's D11 (its AC-11, the Forwarding State bit) reads from this
child: the record-valid fact, the recorded prefixes the kernel no longer holds,
and a record written at every stop that opens a retention window and preserves
forwarding, even one whose Loc-RIB holds no BGP route. AC-11 to AC-15 cover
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
administrative distance beats it. `sysrib` publishes it, `fib-kernel` finds P's
table in `staleTables`, treats the install as a replace, and the retained BGP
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
   The storage owner keeps them in a
   private host-local file beside the marker, next to `database.lock`, and the
   marker record names that file by digest and length. The record is written
   at every stop that opens a retention window while the running configuration
   preserves forwarding state, even when no BGP route qualifies: it then holds
   its format version and the kernel boot identity alone, which is still the
   evidence that this stop left the forwarding plane in place on this boot.
   Nothing is written when the running configuration does not preserve
   forwarding state (`flush-on-stop` true), and nothing is written on a stop
   that opens no retention window: `SIGTERM` or `request shutdown`, which tell
   the peers that the session ended, so they drop Ze's routes, and a planned
   restart where every Restart Time is zero. The next start is a Restarting
   Speaker's in each of these cases (D14, D15); it retains nothing. The parent's
   D16 widens that window to the Long-Lived Stale Time.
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
   nothing for it. Otherwise it seeds nothing.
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
   per family and then for all, so a waiting IGP route is promoted and
   `fib-kernel` sweeps what nothing refreshed. A timer derived from the deferral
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
| D13 | RFC 4724 Section 4.1 (`RFC4724-4.1-5`): "However, it MUST defer route selection for an address family until it either (a) receives the End-of-RIB marker from all its peers [...] or (b) the Selection_Deferral_Timer referred to below has expired." (`RFC4724-4.1-8`): "an implementation MUST support a (configurable) timer that imposes this upper bound" | With graceful restart configured and `bgp update-delay max-delay` unset, a restarted Ze defers nothing. `updateDelayHold.arm` (`internal/component/bgp/reactor/update_delay.go`) answers false unless `max-delay` is above zero. `installConfig` (`internal/component/bgp/plugins/rib/config_tx.go`) arms the deferral only for a value above zero, and `parseSelectionDeferralConfig` answers 0 for an absent leaf, so absent and `0` cannot be told apart. The schema gives the leaf `default 0`. So Ze selects and advertises from the first routes it hears, on the default configuration | A restarting start defers by default. `max-delay` unset: a restarting start uses the default bound, and a cold start holds nothing, as today. `max-delay 0`: no start defers, which is the operator's explicit choice. `max-delay` above zero: every start holds for up to that value, as today. The daemon decides the bound once, and both halves use that one answer: the reactor's first-advertisement hold and the selection deferral of `bgp-rib`, internal or forked. `show bgp update-delay` reports a hold that runs on the default, its value, and that the value is the default |
| D14 | RFC 4724 Section 4.1 (`RFC4724-4.1-4`): "To re-establish the session with its peer, the Restarting Speaker MUST set the "Restart State" bit in the Graceful Restart Capability of the OPEN message." Section 3, for a capability that lists no family: "In that case, the value of the "Restart Time" field advertised by the sender is irrelevant." | `prepareGRMarker` (`internal/component/bgp/config/register.go`) arms no marker when `grmarker.RestartWindow` answers 0. That window is read from the Restart Time of code 64 alone, which is `0` when a peer declares only `long-lived`, or an empty `graceful-restart { }`. The next OPEN then carries R clear after `request restart`, although `StopForRestart` closed every session in silence so that peers could retain. R is also dropped when the window runs out (`pluginCapabilitySnapshot`, `internal/component/bgp/reactor/peer.go`) | R follows the restart, never a time window: every restarting start sets it for each peer that declares graceful restart, until that peer's session is first Established in this run. The window keeps its other two uses, how long the retained routes and the Forwarding State bit are valid, and keeps its length, the longest Restart Time. The parent's D16 widens it by the Long-Lived Stale Time, in the same phase that makes F depend on evidence: widened alone, today's F rule, which reads the configuration only, would claim preserved forwarding for up to 194 days |
| D15 | RFC 4724 Section 4: "`Restarting Speaker` refers to a router whose BGP has restarted", and `RFC4724-4.1-4` as above | After a crash, a kill, a power loss, `SIGTERM` or `request shutdown` no restart preparation ran (`acceptStop`, `internal/component/plugin/server/daemon_restart.go`, runs it for a restart, a reboot and a restore only), so the marker is cold and the first OPEN carries R clear | After every such stop, the start is a restarting start: R set, F clear for every family of code 64, and the default deferral applies. The F bit of code 71 is a constant 1 today (`internal/component/bgp/plugins/gr/gr_llgr.go`), so it is wrong after such a stop as after any cold start; the parent's D16 makes it follow code 64 |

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
| BGP starts | Running | A cold, running, planned or restored record of this tree. Never a pending restore or a record of another tree | The storage owner, in the one atomic publication it makes before it answers BGP |
| A peer first declares graceful restart on a router that has no usable record | A new pair, created running | A missing or damaged pair only | The marker reservation (`reserveGRMarker`), as today |
| A planned restart is accepted while at least one peer declares graceful restart | Planned, with the expiry and the routes. It is written even when the retention window is zero, with an expiry already past (D14) | Any, as today | The marker preparation, as today |

When no peer declares graceful restart there is no pair to write to and no
capability that could carry R, so the preparation writes nothing and the restart
goes on, as today. Every other end of BGP (`SIGTERM`, `request shutdown`, a
kill, a crash, a power loss, BGP removed by a reload) writes nothing either, so
the record stays running.

Two properties follow, and the storage owner enforces both, whoever calls it:

- **Running never replaces a permission that is still to be used.** The
  reservation leaves an intact pair alone, whatever its mode. The plugin server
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

**When the start cannot write.** The owner read the record, so the start is
still a restarting start and sets R, but it gives no grant: a permission that
cannot be used up is not used. Whatever happens to the record, the owner tries
to remove the retained-routes file, which a full disk still allows. Each later
write of the run finishes the failed consumption first. If the store stays
read-only for the whole run, the planned record survives it. A later start can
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
  `ForwardingStatePreserved` in the plugin registry. Given the configuration and
  a set of prefixes, each with its route table, it answers which of them every
  preserving forwarding plugin still holds. The record names the table too, so a
  route of a VRF never answers for the same prefix of the main table.
  `fib-kernel` answers from one listing of Ze's own routes, the one
  `startupSweep` makes. A preserving plugin that cannot answer, or a listing
  that fails, holds nothing. When no plugin preserves under the given
  configuration, nobody is asked and no prefix is held. It works before
  `fib-kernel` runs, because
  `fib-kernel` runs in the daemon process only and its registration reads the
  kernel, not its own memory. The parent's D11 asked for this question first; it
  is built here, and D11 reads the answer.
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

### Design: BGP tells `bgp-rib` the deferral bound over the bus

This too is the drafting agent's choice. The storage owner's answer says whether
the start is a restarting start. The bound is decided once per start of BGP, in
the reactor, when it arms its own hold: every plugin has declared by then, and
no peer has started. It is `max-delay` when the operator wrote one, the default
when the start is a restarting start and a peer declares graceful restart, and
zero otherwise. The reactor then publishes a new BGP bus event, **deferral
bound**, carrying the number of seconds and whether that number is the default.
A bound of zero is published too. `bgp` declares the event in its sends and
`bgp-rib` in its receives, so an internal and a forked `bgp-rib` take it the
same way. `bgp-rib` arms its deferral on the event and no longer reads
`max-delay`. It still reads its static peers from its configuration. The peer
events that follow use the same delivery queue of the same process, so they
arrive after the bound. A `bgp-rib` that never gets the event does not defer
(R-15, R-16); the reactor's own hold does not depend on the event.

When the bound turns out to be zero although routes were seeded (the new
configuration has no graceful restart left), the stale candidates are removed at
that moment. The hook's timer starts at the hook and starts again here, so a
slow start does not use it up.

**`fib-kernel` waits from its first moment.** `fib-kernel` starts before the
bound is known. When its own start ends it reads the deferral once
(`waitAndSweepStale`, `ribevents.ActiveSelectionDeferral`) and otherwise sweeps
after `sweep-delay`, which the operator may set to `0`. Today `bgp-rib` notes the
deferral while it is configured, which is early enough inside the daemon and
never happens when it is forked. The bound event comes after every plugin
phase, too late for either. So BGP's start hook, which runs in the daemon before
the first plugin phase, notes the deferral itself, with the call that exists
(`ribevents.NoteSelectionDeferred`):

- It notes one at every start that can defer, whether it seeds routes or not:
  when `max-delay` is above zero, and when `max-delay` is unset on a restarting
  start.
- The value is `max-delay`, or the default bound when it is unset, plus the
  30 seconds of the hook's own timer. Whenever it notes one, the hook also
  subscribes to the completion events and arms that timer.
- The hook clears the note at `SelectionComplete`, at a bound of zero, when its
  timer fires and when it is stopped. A forked `bgp-rib` cannot clear a value of
  the daemon.

There is no moment, from the start of `fib-kernel` on, in which a start that can
defer looks to it like one that does not. When the bound turns out to be zero
after `fib-kernel` read the note, its first timer stays the longer one, so
leftover routes are swept later than `sweep-delay` that once (R-21).

`selection-deferred` and `selection-complete`, which `bgp-rib` publishes for
`fib-kernel`, keep their form. `selection-deferred` now follows the bound event,
and carries the bound plus the same 30 seconds. Its one reader is `fib-kernel`,
which restarts its timer with that value plus `sweep-delay`: with `sweep-delay
0` and the bare bound, the sweep and the release at the bound would fall due at
the same moment. A second start of BGP in the same daemon run needs no note,
because `fib-kernel` marks routes as stale only at its own start.

This also corrects a defect found while reading for the design. `installConfig`
arms the deferral at every accepted configuration, so a reload that adds
`max-delay` makes `bgp-rib` stop selecting in the middle of a run. The feature
page says the opposite: "The deferral is armed once per daemon start, and a
reload does not arm it again." (`docs/features/bgp-protocol.md`). With the event,
only the start of BGP's peers arms it.

What the operator writes stays as it is:

| Configuration | Cold start | Restarting start |
|---------------|------------|------------------|
| no `update-delay` | no wait | up to the default bound (C-1) |
| `bgp { update-delay { max-delay 60; } }` | up to 60 seconds | up to 60 seconds |
| `bgp { update-delay { max-delay 0; } }` | no wait | no wait |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - process boundary, shared machinery
  → Constraint: `bgp-rib` and `sysrib` run internal or forked, so deferral release reaches the daemon over the EventBus and the stale mark crosses the `route-view` RPC; a planned restart is authorized through the live database owner's restart-marker operations, never a raw file or a store key
- [ ] `ai/doors/core.md` - `internal/core/rib/locrib`, `internal/core/bgp/ribevents`
  → Constraint: `internal/core/` imports no component or plugin, so the stale mark and its sweeps on the Loc-RIB name a source id, never BGP; the restart record lives beside `database.lock` so a copied database authorizes nothing
- [ ] `ai/doors/config-yang.md` - `internal/component/config/storage`
  → Constraint: `config` holds zero BGP imports; the storage owner stores opaque bytes for the restart owner
- [ ] `ai/doors/forwarding.md` - `sysrib`, `fib-kernel`, kernel route ownership
  → Constraint: protocols never write the kernel; the proof reads the Linux kernel route table inside QEMU, never a backend mock alone
- [ ] `ai/doors/bgp-engine.md`, `ai/doors/bgp-plugins.md` - `bgp/config`, `bgp/plugin`, `bgp/plugins/rib`
  → Constraint: BGP compiles out with `ze_bgp`, so no always-on package imports it; `bgp-rib` reaches the daemon through the bus only
- [ ] `ai/doors/plugin-infra.md` - `pkg/plugin/rpc`, `plugin/registry`, `plugin/server`
  → Constraint: a JSON tag in `rpc` is wire, so the stale mark is one added optional field; `plugin/registry` and `plugin/server` name no BGP type, so the pre-tier hook is a generic `Registration` field
- [ ] `ai/doors/hub-engine.md` - daemon start and stop wiring
  → Constraint: the hub carries no BGP knowledge and is not changed: its existing restart-preparation call is enough, because BGP reads the running configuration from its own reactor
- [ ] `ai/doors/le-tooling.md` - test fixtures and `.ci` tests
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
  → Constraint: `TestRFC4724RestartingSpeakerForwardingState` (`internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go`) is not edited; D7's proofs are new tests

**Key insights:**
- The Loc-RIB is the one cross-protocol selection authority for internal and forked `sysrib`, so the retained BGP route has to be a candidate there. A candidate that wins there means `sysrib` sends no install for the losing IGP route, and `fib-kernel` is not asked to replace anything.
- The retained routes are host-local state of one planned restart. They ride the restart marker: same owner, same place, same single consumption. A store key would travel in a backup and seed another router's Loc-RIB.
- A kernel that booted again holds none of the routes the record describes. The record carries the kernel boot identity, and a start on another boot seeds nothing while the marker still sets the Restart State bit.
- `ribevents.ActiveSelectionDeferral` is a process-local value a forked `bgp-rib` cannot set in the daemon, so BGP's start hook, which runs in the daemon, sets it before the first plugin phase and clears it. The release is coordinated on the bus and bounded by a timer the daemon derives from the deferral bound of this start (D13).
- An unprogrammed stale winner is safe only over a kernel that holds the route, so the kernel is asked at the stop and again at the start.
- Neither FRR 10.7.1 nor BIRD 3.4.1 detects its own restart: FRR sets R for 120 seconds after any start, BIRD while it was started with `-R`. Neither checks the kernel before it claims preserved forwarding (`docs/architecture/testing/interop.md`, Facts). There is no behavior of theirs to copy for D15 or for the seeding.

## Current Behavior (MANDATORY)

**Source files read (at HEAD on 2026-12-07):**
- [ ] `internal/core/rib/locrib/candidate.go` - `Path` carries the selection and forwarding fields and `Hidden`; `Equal` compares them; `key` is `(Source, Instance)`. It has no stale mark
- [ ] `internal/core/rib/locrib/entry.go` - `selectBest` orders by `AdminDistance` then `Metric` and skips invalid and hidden paths
- [ ] `internal/core/rib/locrib/manager.go` - `Insert`, `InsertForward` and `Remove` are the only ways a path enters or leaves; no call inserts a stale path or removes every path of one source
- [ ] `internal/core/rib/locrib/distance.go`, `internal/core/rib/locrib/policy.go` - `resolvedDistance` ranks a BGP path as `ebgp` or `ibgp`; `Reselect` re-judges each stored path from `producerPath`, which copies the whole path and restores only the chain-settable fields
- [ ] `internal/core/bgp/ribevents/ribevents.go` - declares `SelectionDeferred` and `SelectionComplete`; no per-family completion event; `ActiveSelectionDeferral` reads a process-local atomic
- [ ] `internal/component/bgp/plugins/rib/selection_deferral.go`, `internal/component/bgp/plugins/rib/config_tx.go`, `internal/component/bgp/plugins/rib/register.go` - `arm` runs whenever `max-delay` is above zero; `evaluateReleasesLocked` marks every known family released but hands only dirty families to `reselectDeferredFamily`; `releaseAll` walks only dirty families; `reselectDeferredFamily` publishes the family's best changes before it returns; `emitSelectionComplete` fires once all families are released; `ribBusSends` declares the two existing selection events
- [ ] `internal/component/config/storage/restart_marker.go`, `internal/component/config/storage/restart_record.go`, `internal/component/config/storage/restart_recovery.go` - `RestartMarkerStorage` offers `ReserveRestartMarker`, `PrepareRestartMarker` and `ConsumeRestartMarker`; the record is a 4 KiB checksummed file pair `database.gr-state` and `database.gr-stage` beside `database.lock`, holding a mode, a sequence, the database tree identity, an expiry and a recovery identity, with the rest of the record unused; `ConsumeRestartMarker` publishes a cold record before it returns a grant and refuses a record of another tree; `replaceRestartTree` rebinds the record of an accepted restore to the new tree and discards every other
- [ ] `internal/component/config/infra/bgp.go`, `cmd/ze/hub/infra_setup.go` - `GRMarkerHooks` holds `Reserve` and `Prepare`, taking the accepted capabilities, the store and a recovery identity; the hub installs reserve, prepare, restart and reboot together through `SetCapabilityRestartLifecycle`
- [ ] `internal/component/plugin/server/daemon_restart.go` - `acceptStop` runs the restart preparation for a restart, a reboot and a restore, never for a shutdown, and refuses the stop when it fails
- [ ] `internal/component/plugin/types.go` - the reactor's `GetConfigTree` returns the running map of the whole configuration, which `SetConfigTree` replaces after a successful reload
- [ ] `internal/component/bgp/config/register.go`, `internal/component/bgp/config/loader.go` - `prepareGRMarker` arms the marker for the longest declared restart time and writes nothing for zero; `createReactorFromCoordinator` consumes the marker through `readGRMarker` while BGP itself starts, and records `RestartUntil` and `ForwardingStatePreserved` on the reactor; failures are reported under `doctor-bgp-gr-marker`
- [ ] `internal/component/bgp/grmarker/grmarker.go` - translates the restart window into the R and F bits; it no longer reads or writes a marker
- [ ] `internal/component/bgp/plugin/register.go` - the BGP registration declares `Receives`, `Dependencies` and `StartAfter`; it declares no hook that runs before the plugin tiers
- [ ] `internal/component/plugin/registry/registry.go` - `Registration.BootEffect` runs once at daemon start; `PreservesForwardingState` answers `ForwardingStatePreserved(tree)` from the whole lowered configuration
- [ ] `internal/component/plugin/server/startup.go`, `cmd/ze/hub/main.go` - `runPluginStartup` resolves the selected phases and starts them with `runPluginPhase`; `RunBootEffects` is called from the hub after the plugin server is started, so a boot effect runs too late to seed a table the first tier reads
- [ ] `pkg/zefs/keys.go` - holds no graceful-restart key: the marker left the restorable key space
- [ ] `pkg/plugin/rpc/route_view.go` - `RouteViewPath` carries every selected-path field over the `route-view` RPC; it has no stale field
- [ ] `internal/component/sysrib/route_view_path.go`, `internal/component/sysrib/projection_path.go`, `internal/component/sysrib/route_view_forwarding.go` - `routeViewCopyEntry` writes a `locrib.Path` to the wire, `projectionPath` reads it back, `prepareRouteViewSelectedMetadata` builds the `protocolRoute`
- [ ] `internal/component/sysrib/sysrib.go`, `internal/component/sysrib/fibimport.go` - `recomputeForwarding` emits an Add for a new winner, declines an `osInstalled` or withheld winner through `recordOSInstalledWinner` and `recordWithheldWinner`, and treats an unchanged winner as a no-op; `cascadeRecompute`, `trackNextHopGroup`, `applyFIBImport` and `fibStateChange` guard `osInstalled` and FIB permission, and nothing guards a winner the kernel already holds from a previous run
- [ ] `internal/plugins/fib/kernel/fibkernel.go`, `internal/plugins/fib/kernel/backend_linux.go`, `internal/plugins/fib/kernel/register.go` - `startupSweep` records every surviving route in `retained` and `staleTables`; `ownsSlotLocked` lets an install replace a stale slot; `replaceOwnedRoute` then removes the superseded entry; `waitAndSweepStale` sweeps on `SelectionComplete` or its own timer; `preservesForwardingState` answers from `flush-on-stop`
- [ ] `internal/plugins/traffic/netlink/snapshot_linux.go` - `currentBootID` reads `/proc/sys/kernel/random/boot_id` and binds a saved qdisc snapshot to one kernel boot

**Behavior to preserve:**
- A cold start installs IGP and BGP routes at once, as today, unless the operator set `max-delay` above zero. Any start that seeds no stale candidate (a cold start, no valid retained-routes record, `flush-on-stop` true or `max-delay 0`) installs IGP routes at once; whether its BGP routes wait is decided by D13 alone.
- During deferral, a prefix with no stale candidate takes an IGP or static route at once, and so does a prefix whose stale candidate loses on administrative distance.
- `max-delay` above zero holds on every start, cold ones included, and `max-delay 0` holds on none. `establish-wait` without a `max-delay` stays refused.
- The marker's own behavior: reservation, the refusal of a restart whose marker cannot be persisted, and single consumption. The Restart State bit changes as D14 and D15 say. The Forwarding State bit of code 64 keeps today's rule: set only while a consumed grant is unexpired, from `registry.ForwardingStatePreserved` over this start's configuration. A restarting start with no grant therefore sends F clear. The parent's AC-11 adds the evidence this spec hands the reactor (the record-valid fact and the prefixes the kernel lost).
- `fib-kernel`'s `startupSweep`, `waitAndSweepStale`, `staleTables` and `retained`, and `TestRFC4724RestartingSpeakerForwardingState`, are untouched.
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

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Modes of the marker record | `internal/component/config/storage/restart_record.go` `restartMarkerRecord`; `restart_marker.go` `ConsumeRestartMarker` | A record is cold, local, pending restore or restored. Consumption publishes a cold record before it answers | Extends (D14, D15): a fifth mode, running, with no expiry and no routes. Consumption publishes running in place of cold, for a cold record too, and answers whether BGP ran before |
| Marker reservation at each publication of capabilities | `internal/component/bgp/config/register.go` `reserveGRMarker`; called through `SetCapabilityRestartLifecycle` when `publishCapabilities` runs (`internal/component/plugin/server/capability_observer.go`), at every declaration, reload and release of a plugin | Makes sure a marker could be written later, whenever a peer declares graceful restart. It keeps an intact pair and builds a missing or damaged one, cold | Extends: the pair it builds is running, not cold. An intact pair is still left alone. The plugin server and the hub are unchanged. Peers start after every plugin phase, so the record is durable before the first OPEN |
| Orderly end of BGP | `internal/component/bgp/reactor/reactor.go` `Stop`, `StopForRestart` | `Stop` sends each peer a NOTIFICATION within the shutdown budget and logs an overrun. `StopForRestart` closes in silence | `Stop` is unchanged, and writes no record. Extends `StopForRestart`: it first makes the daemon's Loc-RIB refuse later changes of BGP. It writes no record: the preparation already did |
| Ze's own routes in the kernel | `internal/plugins/fib/kernel/backend_linux.go` `listZeRoutes`; `internal/component/plugin/registry/registry.go` `Registration.PreservesForwardingState` | One netlink listing of every protocol-250 route outside the MPLS push-context tables, read by `startupSweep`. The registry asks each plugin whether it keeps routes, from configuration | Extends: a sibling registry question, `ForwardingStateHeld`, which `fib-kernel` answers from that listing, at the stop and at the start |
| Why Ze stopped last time | `last_stop.go`, key `meta/plugin/last-stop` | Remembers the reason of an accepted stop | Does not apply: nothing writes it on a kill, and it lives in the key space a backup copies |
| Bus events between BGP and `bgp-rib` | `internal/component/bgp/plugin/register.go` `bgpBusSends`; `ribBusReceives` and `dispatchReplayRequest` in `internal/component/bgp/plugins/rib`; `internal/component/plugin/server/dispatch.go` `deliverEventCaptured` | `bgp-rib` takes declared bus events, internal and forked, through the queue that also carries its peer events | Extends with one declared event, the deferral bound |
| Arming of the two waits | `internal/component/bgp/reactor/update_delay.go` `updateDelayHold.arm`; `internal/component/bgp/plugins/rib/config_tx.go` `installConfig` | Each reads `max-delay` from its own configuration. The second also arms on a reload | Extends the first, which takes the bound from the start hook. Replaces the second: the event arms the deferral |
| Process-local deferral value | `internal/core/bgp/ribevents/ribevents.go` `NoteSelectionDeferred`, `ClearSelectionDeferred`, `ActiveSelectionDeferral` | Tells `fib-kernel`, which only runs in the daemon, that an internal `bgp-rib` is deferring | Extends its callers, not the value: BGP's start hook also notes the longest deferral plus 30 seconds before the first plugin phase, and clears it. It cannot carry the bound to a forked `bgp-rib`, so the bus event does |
| Restart marker owned by the storage owner | `internal/component/config/storage/restart_marker.go` `RestartMarkerStorage`; `internal/component/config/storage/restart_record.go` `restartMarkerRecord`; `docs/architecture/storage-backends.md`, "BGP graceful-restart permission" | Keeps one router's restart permission in a private file pair beside `database.lock`, bound to the database tree, consumed once | Extends: the record names one more private file, the retained routes, by digest and length; prepare takes the bytes and consume returns them with the grant. No second owner, place or lifecycle is added |
| Restart preparation seam | `internal/component/config/infra/bgp.go` `GRMarkerHooks`, `PrepareGRMarker`; `cmd/ze/hub/infra_setup.go` `SetCapabilityRestartLifecycle`; `internal/component/plugin/server/daemon_restart.go` `acceptStop` | Runs BGP's marker preparation before a restart, reboot or restore is accepted, and refuses the stop when it fails | Reuses unchanged: BGP's preparation, already called there, also records the routes. It reads the running configuration from the reactor BGP built (`GetConfigTree`), so the seam carries nothing new |
| Marker consumption at BGP start | `internal/component/bgp/config/loader.go` `readGRMarker`, `consumeGRMarker` | Consumes the marker while the BGP plugin builds its reactor, in the second startup tier | Replaces the call site for the first reactor of a daemon run: consumption moves before the first tier, and that reactor takes what was consumed. A later reactor of the same run consumes when it is built, as today. One consumption per start of BGP remains |
| Forwarding-state prediction | `internal/component/plugin/registry/registry.go` `ForwardingStatePreserved`, `Registration.PreservesForwardingState` | Answers from configuration whether a forwarding plugin keeps its routes after ze stops | Uses it at stop (running configuration) and at start, and changes nothing in it here. Until the parent's D16 (its phase 5b) lands, it sees only a written `fib` block. From then on it asks only the FIB writers that will run. One that Ze loads itself, for `static`, OSPF or IS-IS, counts too, and `fib-kernel` answers with its defaults when no block is written |
| Kernel boot identity | `internal/plugins/traffic/netlink/snapshot_linux.go` `currentBootID`; `docs/architecture/storage-backends.md`, Facts | Binds a saved qdisc snapshot to the kernel boot that it describes | Extends the same rule to the retained routes: the record carries the boot identity and is ignored on another boot. BGP reads the file itself, because a BGP package cannot import a traffic backend |
| Unified Loc-RIB selection | `internal/core/rib/locrib/manager.go` `RIB.Insert`, `Remove`; `internal/core/rib/locrib/entry.go` `selectBest`; `internal/core/rib/locrib/distance.go` `resolvedDistance`, `Reselect` | Selects across protocols by distance then metric for internal and forked `sysrib` | Extends: a stale mark on `Path`, an insert that sets it, and a removal of every stale path of one source, for one family or all. Selection itself is unchanged |
| Selected routing view | `pkg/plugin/rpc/route_view.go` `RouteViewPath`; `internal/component/sysrib/route_view_path.go` `routeViewCopyEntry`; `internal/component/sysrib/projection_path.go` `projectionPath` | Carries the selected path from the daemon's Loc-RIB to a forked `sysrib` | Extends: one optional `stale` field, written and read at those two sites |
| `sysrib` winners Ze does not program | `internal/component/sysrib/sysrib.go` `recordOSInstalledWinner`; `internal/component/sysrib/fibimport.go` `recordWithheldWinner`, `trackNextHopGroup`, `fibStateChange` | Records a best route without an install, and keeps it out of next-hop tracking, cascades and the permission sweep | Extends: an unprogrammed stale winner is a third such state, declined at the same five sites |
| Selection deferral and its bus events | `internal/component/bgp/plugins/rib/selection_deferral.go` `evaluateReleasesLocked`, `releaseAll`, `reselectDeferredFamily`, `emitSelectionComplete`; `internal/core/bgp/ribevents/ribevents.go` `SelectionComplete` | Holds selection per family, reselects dirty families on release and announces the end of deferral | Extends: every released family, dirty or route-less, is announced in a per-family event after its reselection |
| Boot effect of a registration | `internal/component/plugin/registry/registry.go` `Registration.BootEffect`; `cmd/ze/hub/main.go` `RunBootEffects` | Runs a plugin's own boot work once per daemon start, after the plugin server is started | Does not apply: it runs after the first tier started. A sibling field, `BeforeStart`, runs before the first tier and follows the same shape |
| Stale retention in `fib-kernel` | `internal/plugins/fib/kernel/fibkernel.go` `startupSweep`, `waitAndSweepStale`, `ownsSlotLocked` | Keeps the previous run's routes and sweeps the unrefreshed ones after `SelectionComplete` | Reuses untouched: with the stale candidate winning in the Loc-RIB, no install arrives for the losing IGP route, and the deferral it reads at its start is the one BGP's start hook noted |
| Kernel proof of a restart in a `.ci` | `test/ldp/restart-keeps-bgp-route-at-push-slot.ci`; `internal/test/fixture/ldp_label_ownership_linux.go` | Drives a restart in network namespaces under QEMU and reads the kernel routes | Extends: two new `.ci` tests and one fixture of the same shape, restarting through the real `request restart` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Code that only works internal is broken." | agrees | Release reaches the daemon over the EventBus and the stale mark crosses the `route-view` RPC, so internal and forked `bgp-rib` and `sysrib` behave alike |
| `ai/doors/system.md` | Shared machinery you use rather than rebuild | the door every change reads | "Use the live database owner's restart-marker operations." | agrees | The retained routes are written and consumed through those operations, in the same private place |
| `docs/architecture/storage-backends.md` | BGP graceful-restart permission | subsystem `internal/component/config/storage`; page this spec changes | "A backup copies keys inside the database. Neither file travels with it." | agrees | The retained-routes file is a third private file beside `database.lock`, named by the record, and travels with no backup |
| `docs/architecture/storage-backends.md` | Facts | fact the design rests on | "Linux exposes `/proc/sys/kernel/random/boot_id`, a read-only random string the running kernel generates once, so a value that differs from a recorded one shows the kernel has booted again since the record was written." | agrees | The record carries the boot identity, and a start on another boot seeds no stale route |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "A backup never arms another router" | agrees | The retained routes are never under a store key: the marker record names them, so only the router and database tree that recorded the restart can consume them, once. This replaces the earlier plan of a `meta/bgp/retained-routes` key, which a restored backup would have carried to another router |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active saved filter records" | agrees | The record is no restore input and holds no filter record; a configuration restore reads and writes none of it |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "stage the selected configuration with its filter inputs" | agrees | Live restore staging is untouched; the retained routes follow only an accepted full-store restore, with the marker that names them |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | Marker reservation and the refusal of a restart whose marker cannot be persisted are unchanged. The retained routes are written before the marker is published; when that write fails the marker is still published, without them, the failure is reported, and the next start seeds nothing. No acknowledgement follows a failed marker publication |
| `docs/architecture/behavior/peer-lifecycle.md` | The startup convergence hold | page this spec changes | "An absent `max-delay`, or `max-delay 0`, arms nothing" | departs | D13: an absent `max-delay` arms the default bound on a restarting start. See `### Documents departed from` |
| `docs/features/bgp-protocol.md` | Startup convergence hold (`update-delay`) | page this spec changes | "An absent `max-delay`, or `max-delay 0`, is the default and holds nothing." | departs | D13, the same change. See `### Documents departed from` |
| `docs/guide/configuration.md` | Startup Convergence Hold (`update-delay`) | page this spec changes | "0, the default, disables the hold" | departs | D13: 0 disables the hold and is no longer the default. See `### Documents departed from` |
| `docs/guide/graceful-restart.md` | The Two Bits Ze Sets at Connection Time | page this spec changes | "the window a new connection gets 0, which is a cold start." | departs | D14 and D15: the Restart State bit follows the restart, not a window. See `### Documents departed from` |
| `docs/guide/graceful-restart.md` | The Two Bits Ze Sets at Connection Time | page this spec changes | "If startup cannot read or durably consume the local marker, the Restart State and Forwarding State bits stay clear." | departs | D15: when the marker was read and only its consumption could not be saved, the restart is known, so R is set. F stays clear. See `### Documents departed from` |
| `docs/architecture/storage-backends.md` | BGP graceful-restart permission | subsystem `internal/component/config/storage`; page this spec changes | "At startup BGP can use an unexpired permission once, after the owner durably publishes a cold record. If the reservation is damaged, provisioning a fresh cold pair gives the next planned restart a clean starting point." | departs | D15: the start and the reservation publish a running record, not a cold one. The permission is still used once, after that publication. See `### Documents departed from` |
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
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-10-14 | "Preserve LLGR_STALE on every further advertisement of a route whose received COMMUNITIES carries it" | agrees | Touches no COMMUNITIES attribute and no further advertisement: the RFC 4724 Section 4.1 stale mark here is the Restarting Speaker's own forwarding state in the Loc-RIB, distinct from the LLGR_STALE community of a received route, and a stale candidate is never advertised (A-4), so no path this design adds can remove or add LLGR_STALE |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-10-14 | "the Section 4.6 NO_EXPORT the GR egress filter adds is not dropped by the Suppress" | agrees | Sends no route to any neighbour and changes no egress filter or `send-community` handling, so it neither adds nor drops a Section 4.6 NO_EXPORT; that fix is the parent's D5b |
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
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | decision of 2026-12-04 | "fib-kernel itself rewrites each protected kernel route" | agrees | `fib-kernel` is unchanged, and an unprogrammed stale winner hands it nothing to arm; a route OSPF wins is programmed with its backup as today |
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
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "checks only the kernel capabilities it actually requires" | agrees | The interop scenarios of D13 to D15 need no kernel capability of the host and declare none. The two kernel `.ci` tests declare `needs-linux` with `net-admin` and nothing wider |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (C-1, D15) | "FRR 10.7.1 defers route selection for 120 seconds by default (`bgp graceful-restart select-defer-time`), once it is in restart mode (`bgp graceful-restart`, or `graceful-restart` on a neighbor). The default helper mode defers nothing. It is one timer per family. A cold start in restart mode waits too. It ends early when every awaited peer sent End-of-RIB; a peer that never comes up is awaited to the end, and a peer that came up and went down again is not." | agrees | C-1 proposes the same number. FRR also waits on a cold start in restart mode; Ze waits on a restarting start only, because RFC 4724 Section 4.1 binds the Restarting Speaker |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D15) | "Neither FRR 10.7.1 nor BIRD 3.4.1 detects that its BGP restarted. FRR sets the Restart State bit for the first 120 seconds after any start, a first start and a crash included. BIRD sets it only while it recovers from a start with `-R`." | agrees | There is no behavior to copy, so D15 follows the RFC text alone |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (C-1, R-13) | "As a helper, FRR 10.7.1 waits for the neighbor for the announced Restart Time. When the session is back in time, it keeps the stale routes until End-of-RIB or until 360 seconds after the loss of the session (`stalepath-time`). BIRD 3.4.1 also waits for the announced Restart Time, and no timer was found that ends the stale routes once the session is back." | agrees | A default bound of 120 seconds ends before either gives up on Ze's old routes |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (C-1) | "BIRD 3.4.1 waits up to 240 seconds by default after a restart (`graceful restart wait`), with one timer for the whole daemon, and only when it was started with `-R`. It holds its exports and not its selection. A configured peer that never comes up holds the whole wait." | agrees | C-1 names it as the second option. The bound of both runs in full when a peer stays down, as Ze's does |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison" | agrees | Touches no ExaBGP comparison |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4" | agrees | Touches no VPN helper |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support" | agrees | Suppresses no route on flap history: a stale candidate is held by the restart, for one bounded window |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | "runs the first flip immediately, then coalesces bursts behind a per-peer cooldown" | agrees | Changes no re-advertisement |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "is the candidate family toward the peer whose answer changed" | agrees | Changes no re-advertisement unit |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "A peer's link scope is published by the watch fan-out" | agrees | Publishes no link scope |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-12-09 | "A Ze release is named YY.WW.DR" | agrees | Names no release |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "is resolved by the VPP lifecycle rules" | agrees | Touches no PPPoE or VPP lifecycle; only a test fixture directory is shared |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "When Ze adopts the VPP, retained owners are read back by exact identity" | agrees | Touches no VPP adoption |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "Adoption happens only inside the single VPP loss timer: a reconnect" | agrees | Touches no VPP loss timer |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "resolves on the VPP lifecycle's two recovery forms" | agrees | Touches no VPP recovery |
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
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-25 | "runs as one VRF-aware process serving all network instances" | agrees | Changes no process model. The record names the route table of each prefix, so a VRF keeps its own routes (AC-16 (d)) |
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
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze refuses to run VPP unmanaged" | agrees | Touches no VPP. The page is owed because the test fixture directory is shared. The same holds for each row of this page below |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze knows how to manage and restart an external VPP" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a failure, when the VPP process is alive, forwarding continued" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "When VPP could have crashed or stopped forwarding, Ze reflects it in its own model" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "One timer: the alive test and the loss declaration use the same time" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "As soon as a loss is declared, Ze makes sure the process is terminal" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Inside the single timer Ze reconnects to the same pidfd-proven process and a full readback" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Blackholing during the restart is accepted." | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze cannot be sure that an OS update will not change the unit's settings" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Two limits. The alive test and the loss declaration use the same time" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Form (1) adopts on the presence of data" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a withdrawal Ze keeps retrying recovery with a growing backoff" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "The VPP loss itself triggers no withdrawal" | agrees | Touches no VPP and no BGP hold timer |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "is reported under `doctor-vpp-outside-unit` and used while it works" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Ze's own VPP build is always shipped with Ze" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Ze starts only its own VPP, the one installed with Ze" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Every Ze patch is ported to VPP version 26" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Every appliance image carries Ze's VPP, test images included" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "nFPM stays the tool that assembles the package" | agrees | Touches no package |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "VPP is post-release. The first release ships the Linux kernel data plane and carries no VPP" | agrees | Touches no VPP |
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

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- **Planned stop:** `request restart`, `request reboot` or an accepted full-store restore reaches `acceptStop` (`internal/component/plugin/server/daemon_restart.go`), which runs the restart preparation before it accepts the stop.
- **Start:** the plugin server's startup, before the first plugin phase is started.
- **During deferral:** IGP and static routes entering the Loc-RIB, and `sysrib` following its selection locally or over the routing view.
- **Release:** `bgp-rib` releasing a family, on End-of-RIB or on `Selection_Deferral_Timer` expiry.

### Transformation Path
1. **Record at a planned stop.** BGP's preparation is called as today with the accepted capabilities, the store and the recovery identity. It reads the running configuration from the reactor BGP built. When at least one peer declares graceful restart, it records that this stop is a planned restart whatever the times are (D14). When none does, it writes nothing and the restart is accepted. When the retention window, the longest Restart Time over the declared peers until the parent's D16 widens it, is above zero and `ForwardingStatePreserved` holds for that configuration, it walks the daemon's Loc-RIB, collects every prefix whose selected path is a BGP path that is not itself stale, asks `ForwardingStateHeld` which of them the kernel holds, and encodes those: route table, family, prefix, the distance inputs (eBGP or iBGP, distance override), metric, and the forwarding fields of the path and of its equal-cost members. The encoding opens with a format version and the kernel boot identity. It is written whether or not any prefix qualifies: a Loc-RIB with no BGP best, or a kernel that holds none of them, gives a record of the header alone, so the next start can still learn that this stop preserved forwarding on this kernel boot. When the boot identity cannot be read, no record is written and the failure is reported under `doctor-bgp-gr-marker`, as a write failure is. BGP passes the encoding to the storage owner with the marker expiry. When the stop then begins, `StopForRestart` makes the daemon's Loc-RIB refuse every later change of source `bgp` before it closes the first session, so the kernel keeps what the record names.
2. **Publication by the storage owner.** The owner writes the bytes to a private staging file beside `database.lock`, syncs it, renames it to the retained-routes name and syncs the directory. Only then does it publish the marker record, as today, with the file's digest and length added. A record whose digest field is zero names no file. When the write of the file fails, the owner publishes the marker with a zero digest and returns the failure beside success of the marker; BGP reports it under `doctor-bgp-gr-marker` and the restart proceeds. When the marker publication fails, the stop is refused as today and the file, which no record names, is inert and removed at the next reservation, preparation or consumption. The in-memory store keeps the bytes in memory with its marker.
3. **Restore.** `replaceRestartTree` rebinds the record of an accepted restore to the new tree. The record keeps its digest and length, so the retained routes follow the marker; every path that discards the marker pair also removes the retained-routes file.
4. **Consumption before the first tier.** The plugin server calls `Registration.BeforeStart` of each registration in the selected startup set, in plugin-name order, before it starts the first plugin phase, with the lowered configuration of this start, the live store and the event bus, and registers the stop function each returns. BGP's hook consumes the marker. The storage owner first publishes a running record in place of the one it read, a cold one included; a pending restore and a record of another tree stay as they are, and a missing pair is left to the reservation. Then it answers whether BGP ran before and, when the expiry is unexpired, the expiry; when the record also names a file whose length and digest match, it returns its bytes. It removes the file in every case but the pending restore's. When the publication fails, it still answers the first question, returns no expiry and no bytes, removes the file if it can, and reports the failure. BGP's hook then decides the record-valid fact: true only when bytes came back, decode whole and carry a boot identity equal to the running kernel's, and false for every other case (no grant, an expired grant, a record that named no file, a length or digest mismatch, a truncated or altered encoding, another boot, a boot identity that cannot be read). For a valid record it then asks `ForwardingStateHeld` about every recorded prefix, and keeps the ones the kernel no longer holds as the missing prefixes. Both answers are found whenever bytes come back, before and independent of the seeding conditions of step 5, so `bgp update-delay max-delay` never changes them. BGP keeps the storage owner's answer, the fact and the missing prefixes for the first reactor it builds, which takes them in place of consuming the marker itself. In this spec the reactor stores the fact and the missing prefixes beside the grant, and its Forwarding State input keeps today's rule; the parent's AC-11 reads them.
5. **Seeding.** BGP seeds when all of these hold: the record-valid fact is true, `ForwardingStatePreserved` holds for this start's configuration, `max-delay` is not `0`, and the record holds at least one route the kernel still holds. It inserts each of those paths into the Loc-RIB as a stale candidate of source `bgp`, and never a missing prefix. The Loc-RIB resolves its distance and applies import policy as for any insert. A reason not to seed is logged; a damaged record is also reported under `doctor-bgp-gr-marker`. Then, at every start that can defer (`max-delay` above zero, or unset on a restarting start), whether or not it seeded a path, the hook notes the deferral for `fib-kernel` (`ribevents.NoteSelectionDeferred`) with the value `max-delay`, or the default when it is unset, plus 30 seconds, subscribes to the two completion events and arms a timer of the same length. A start that cannot defer notes nothing, subscribes to nothing and arms no timer. The hook's stop function cancels the timer, unsubscribes, clears the note, and removes the remaining stale candidates.
5b. **The running record and the bound.** When the plugins' capabilities are accepted, the marker reservation creates the pair, running, if a peer declares graceful restart and no usable pair exists. Then the reactor starts its peers: it decides the bound, arms its hold with it, starts the hook's timer again and publishes the deferral-bound event first, and `bgp-rib` arms its deferral on that event. A bound of zero removes the stale candidates and clears the note at once.
6. **Selection while deferred.** `selectBest` is unchanged and does not read the stale mark. For a prefix whose stale candidate wins, an arriving worse route is stored as a losing candidate and the Loc-RIB dispatches no change. `sysrib` carries the mark from the Loc-RIB path, or from `RouteViewPath.stale` when forked, into its `protocolRoute`. A stale winner for a prefix Ze has not programmed is recorded as best with no install, no next-hop tracking, no cascade and no permission-sweep install, as an `osInstalled` winner is. A stale winner for a prefix Ze has programmed in this run (a better route won it and then left) is programmed from the stale path's fields with an Update, so the prefix is not left without a route. A change from a stale winner to a fresh one is never a no-op: `sysrib` emits the Add that refreshes the kernel route even when every forwarding field is equal.
7. **Release.** `evaluateReleasesLocked` and `releaseAll` return every family they release, dirty or not. For each, `bgp-rib` runs `reselectDeferredFamily` when the family is dirty, which publishes its best changes before it returns, and then emits the per-family completion event. A fresh BGP insert replaces the stale path of the same `(source, instance)` key; `Equal` compares the mark, so the Loc-RIB dispatches the change. The daemon's subscriber removes the family's remaining stale candidates on the per-family event and all of them on `SelectionComplete`, after which it clears the note, cancels the timer and unsubscribes. A prefix with a waiting candidate is promoted and programmed; a prefix with none is removed from the Loc-RIB, `sysrib` sends no Withdraw for an entry it never programmed, and `fib-kernel` sweeps the kernel route on `SelectionComplete`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| BGP ↔ storage owner | `RestartMarkerStorage` prepare and consume, carrying opaque bytes | No |
| Plugin server ↔ `ze_bgp`-gated BGP | `Registration.BeforeStart`; the existing `GRMarkerHooks` seam, unchanged | No |
| BGP ↔ forwarding plugin | `ForwardingStateHeld` through the registry, a set of prefixes in and the held ones out, at the stop and at the start | No |
| BGP reactor ↔ daemon Loc-RIB | The refusal of source `bgp` that `StopForRestart` sets | No |
| BGP start hook ↔ reactor | The storage owner's answer, the record-valid fact and the missing prefixes, kept in process by the hook and taken by the reactor when BGP builds it in the second tier; no plugin boundary is crossed | No |
| `bgp-rib` (internal or forked) ↔ daemon | EventBus per-family and final completion events; the existing `route-install` RPC for fresh paths | No |
| Daemon Loc-RIB ↔ `sysrib` (internal or forked) | `locrib.Path` directly, or `RouteViewPath.stale` over the `route-view` read | No |
| BGP reactor ↔ `bgp-rib` (internal or forked) | The deferral-bound event on the bus, ahead of every peer event of the run | No |

### Changed-Wire Census

**Search evidence:** searched `pkg/plugin/rpc`, `internal/component/sysrib`, `internal/core/bgp/ribevents`, `internal/component/bgp/plugins/rib`, `internal/plugins/fib/kernel` and `internal/component/config/storage` for `RouteViewPath`, `routeViewCopyEntry`, `projectionPath`, `EventSelectionComplete`, `SelectionComplete.Subscribe`, `restartMarkerRecord` and `ConsumeRestartMarker`, and the whole tree for `.OnChange(` and for `RestartMarkerFor`. Positive controls: `RouteViewPath.SRv6SID` is written in `routeViewCopyEntry` and read in `projectionPath`; `SelectionComplete` is emitted in `emitSelectionComplete` and subscribed in `waitAndSweepStale`; the marker record is written by `publishRestartFile` and read by `readRestartRecord`. No shell, Python or embedded script reads any of the three. Four wires change: these three and the deferral-bound event, which is new.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| EventBus BGP deferral bound | writer | The reactor, where it arms `updateDelayHold` (`internal/component/bgp/reactor/update_delay.go`); declared in `bgpBusSends` | No event carries the bound today: each side reads `max-delay` for itself | Change: new event carrying the seconds and whether they are the default. Sent once per start of BGP's peers, zero included |
| EventBus BGP deferral bound | reader | `bgp-rib`, through `dispatchReplayRequest` (`internal/component/bgp/plugins/rib/rib_event_sdk.go`); declared in `ribBusReceives` | `installConfig` arms from `max-delay` today | Change: the event replaces that read. No other reader |
| Restart marker record, running mode | writer | The storage owner (`internal/component/config/storage/restart_marker.go`): at the consumption, at the reservation of a missing or damaged pair, and in place of the cold record that compensates a failed publication today | The mode is one field of the record | Change: one more mode value. A binary from before this change refuses a mode it does not know, reports it and starts cold |
| Restart marker record, running mode | reader | `ConsumeRestartMarker`; `replaceRestartTree`, which keeps a pending or restored record and discards any other | The only readers of the mode | Change: consumption answers whether BGP ran before, beside the grant. A running record of the tree a restore replaced is discarded, as a local one is today |
| `route-view` read, `RouteViewPath.stale` | writer | `internal/component/sysrib/route_view_path.go` `routeViewCopyEntry` | Builds every wire path from the Loc-RIB best | Change: optional boolean, omitted when false, so every other entry is byte-identical |
| `route-view` read, `RouteViewPath.stale` | reader | `internal/component/sysrib/projection_path.go` `projectionPath` | The only decoder of a wire path into a `locrib.Path` | Change: reads the field; a third-party reader that ignores an unknown field sees an ordinary BGP path |
| EventBus `bgp-rib` per-family completion | writer | `internal/component/bgp/plugins/rib/selection_deferral.go`, beside `emitSelectionComplete`; declared in `ribBusSends` | Both release paths end in `runReleasedFamilies` | Change: new event carrying the family; the form of `selection-deferred` and `selection-complete` is unchanged. The value `selection-deferred` carries is the bound plus 30 seconds, not the bare `max-delay`; `fib-kernel` is its one reader |
| EventBus `bgp-rib` per-family completion | reader | BGP's `BeforeStart` hook, declared in `bgpBusReceives` | No reader exists today; `fib-kernel` reads only `SelectionComplete` and is unchanged | Change: one new reader in the daemon |
| Restart marker record and retained-routes file | writer | `internal/component/config/storage/restart_record.go` `publishRestartFile`, `restartMarkerRecord.encode`; callers `prepareGRMarker` and the fixtures `internal/test/fixture/plugin_shell_extra_3.go`, `internal/test/fixture/ldp_label_ownership_linux.go` | The record's bytes after the recovery identity are unused today | Change: digest and length in that unused space; a record written before this change, and a caller that arms a marker with no routes, name no file |
| Restart marker record and retained-routes file | reader | `internal/component/config/storage/restart_record.go` `readRestartRecord`; `internal/component/config/storage/restart_marker.go` `ConsumeRestartMarker`; `internal/component/config/storage/restart_recovery.go` `replaceRestartTree`, `discardRestartFiles` | The only readers and removers of the pair | Change: consume returns the bytes; rebind keeps the fields; discard removes the file |

Loc-RIB change subscribers other than `sysrib` (the AIGP, forward-observer and forward-tracker subscribers of `bgp-rib`, the reactor's AIGP re-advertisement and OSPF's default-route watch) read no new field. They are preserved: a stale best is a BGP best to them, as the route was before the restart (A-4).

### Integration Points
- `RestartMarkerStorage` prepare and consume gain the retained-routes bytes; every caller is updated, the two test fixtures included.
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
| A-1 | `reselectDeferredFamily` has published the family's fresh paths into the daemon's Loc-RIB when it returns, internal and forked | `selection_deferral.go`: it calls `publishBestChanges` before returning | The per-family sweep could remove a path BGP re-learned | `TestSelectionDeferralEmitsFamilyCompleteBeforeAllComplete`, and the forked `.ci` | unvalidated |
| A-2 | The Loc-RIB still holds BGP's selected paths when the preparation runs | `acceptStop` runs the preparation before the stop action; the hub's restart action stops the reactor afterwards | An empty record, so no retention | `TestPrepareWritesRetainedRoutes`, and the `.ci` | unvalidated |
| A-3 | The plugin server has this start's lowered configuration, the live store and the event bus before it starts the first phase | The server reads `s.reactor.GetConfigTree()` in its autoload step and is itself the event bus | The hook needs them passed in by the hub, which then joins the changed subsystems | `TestBeforeStartRunsBeforeFirstPhase` | unvalidated |
| A-4 | No Loc-RIB change subscriber advertises a route to a BGP peer from a stale best | The five subscribers named in the census recompute metrics, track forwarding or originate an OSPF default | A stale path advertised before selection, against RFC 4724 Section 4.1 | Read each subscriber at implementation; the `.ci` asserts no UPDATE for a retained prefix before End-of-RIB | unvalidated |
| A-5 | An in-daemon subscription made from the hook receives `bgp-rib` events from an internal and a forked `bgp-rib` under the default bus registration | `fib-kernel` subscribes to `SelectionComplete` the same way | The sweep waits for the timer | The forked `.ci` asserts the IGP route is installed before the timer could fire | unvalidated |
| A-6 | The restart record has room for a digest and a length | `restart_record.go`: 72 of 4064 payload bytes are used | A second record version | `TestRestartRoutesFollowMarker` | unvalidated |
| A-7 | The reactor's running map holds the `fib` root, and a reload that changes `flush-on-stop` replaces it | `internal/component/plugin/types.go`: `GetConfigTree` is the whole configuration tree and `SetConfigTree` replaces it after a reload | A record written for a stop that flushes the kernel, or none for one that keeps it | `TestPrepareWritesRetainedRoutes`, reload case | unvalidated |
| A-8 | The deferral-bound event reaches `bgp-rib` before any event of a peer of the same run, internal and forked | `internal/component/plugin/server/dispatch.go` and `internal/component/bgp/server/events.go` both end in the one delivery queue of the receiving process, and the reactor publishes the bound before it starts a peer | `bgp-rib` selects from the first routes before it learns that it must wait | `TestReactorPublishesDeferralBoundBeforePeersStart`, and `gr-restart-defers-by-default-forked.ci` | unvalidated |
| A-9 | The running record is on disk before the first OPEN that carries graceful restart | The reservation runs when capabilities are published, and peers start after every plugin phase | A crash in the first seconds of a run is taken for a cold start | `TestCutOffRunMakesARestartingStart` | unvalidated |
| A-10 | Once the Loc-RIB refuses BGP's changes, nothing else in the stopping daemon removes a retained BGP route from the kernel: not `sysrib` when a next hop goes away with a stopping IGP, not `fib-kernel` with `flush-on-stop` false | Not read to the end: the path from the Loc-RIB through `sysrib` to `fib-kernel` during the stop | The kernel loses the route while Ze is down. The held question at the start then seeds nothing for it, so the start is safe and the route is not retained | `gr-restart-keeps-bgp-route-over-igp.ci` reads the kernel table while the daemon is down | unvalidated |
| A-11 | `fib-kernel`'s listing can be made before its own start, from the daemon process, with the start's configuration | Its registration already answers `PreservesForwardingState` there, and the listing reads netlink alone | The hook cannot ask, so it seeds nothing | `TestForwardingStateHeldListsZeRoutes` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-15 | The operator writes a `bus` block that keeps the deferral-bound event from `bgp-rib`, which then selects at once | `show bgp update-delay` reports a hold while `bgp-rib` publishes routes to the Loc-RIB | The reactor's own hold still withholds every advertisement. The registered default is shown beside what the operator wrote, and the guide names the event |
| R-16 | `bgp-rib` alone restarts while the hold runs. No start of BGP follows, so no event reaches it and it selects at once | Its start is logged | The same: the reactor's hold still withholds every advertisement. Stated under Known Limitations |
| R-17 | A full table makes the kernel listing slow, at the stop and at the start | Time of the preparation and of the hook in the `.ci` | One listing answers for every prefix. At the stop, the request's own context bounds it as it bounds the record (R-7). At the start, `startupSweep` makes the same listing today |
| R-18 | The held question answers no for a route the kernel has, for example one held only in an MPLS push-context table, which the listing leaves out | A retained prefix is missing from `show rib` during deferral | The error is on the safe side: the prefix is not seeded, and it behaves as it does today |
| R-19 | A planned restart that fails after the Loc-RIB refused BGP's changes leaves a running daemon whose BGP routes no longer move | None: the stop has no way back once it was accepted | `StopForRestart` sets the refusal, and only an accepted stop calls it. A refused preparation never reaches it (AC-15) |
| R-1 | An IGP or `sysrib` starts before the stale candidates are seeded and replaces a retained route | `TestBeforeStartRunsBeforeFirstPhase` | Seeding runs before the first plugin phase is started |
| R-2 | `bgp-rib` fails, is absent or completes before the subscription exists, and stale candidates block IGP routes | `TestRetainedStaleSweepOnEventsAndTimer` | The subscription exists before any plugin starts; the timer and the hook's stop function remove what is left |
| R-3 | The kernel booted again between stop and start and holds none of the recorded routes, so a stale winner would keep a prefix unprogrammed | `TestRetainedRoutesCodecAndBootIdentity` | The record carries the boot identity; another boot seeds nothing |
| R-4 | A backup, a copied database or a separately restored backup carries the routes to another router or another tree | `TestRestartRoutesFollowMarker` | The file is outside the database and is returned only with a grant of this tree |
| R-5 | A better route wins a stale prefix during deferral and leaves before release, or a fresh BGP path equals the stale one field for field | `TestSysRIBDeferralRetainsBGPWinnerOverIGP_LocalAndForked` | A stale winner over a programmed prefix is programmed; stale to fresh is never a no-op |
| R-6 | The record cannot be written (disk full) at a planned restart | `TestPrepareWritesRetainedRoutes`, write-failure case | The marker is still published, the failure is reported, and the next start behaves as today |
| R-7 | A full table makes the record large and slow to write inside the preparation | Time of the preparation in the `.ci` | The encoding is binary and streamed to the staging file; the request's own context bounds it, and a preparation that exceeds it publishes the marker without the routes |
| R-8 | On release, `fib-kernel`'s own sweep and the promoted IGP install race for a prefix BGP did not re-learn | The `.ci` reads the final kernel route | Both orders end with the IGP route installed; the per-family event promotes before `SelectionComplete` in the usual case |
| R-9 | The record-valid fact is decided only when seeding would run, so a start with `max-delay 0` or `flush-on-stop` true hands the reactor false for a valid record | `TestStartHookHandsRecordValidFact`, `max-delay 0` case | The fact is decided in step 4, before and apart from the seeding conditions of step 5 |
| R-12 | One configured peer that stays down after a restart keeps Ze from selecting and advertising for the whole default bound (D13): `evaluateReleasesLocked` releases nothing until every expected static peer was seen. A router with only dynamic groups expects no static peer, so it releases nothing before the bound and always waits the whole of it | AC-11 cases (b) and (c) | The RFC requires the wait, and the bound ends it. FRR 10.7.1 and BIRD 3.4.1 wait the whole bound for a peer that stays down too. `show bgp update-delay` says how many peers Ze waits for, and `max-delay` shortens it or turns it off |
| R-13 | A helper drops the stale routes it kept for Ze before Ze has advertised again, because its own stale limit is shorter than the restart and the deferral together. Ze's own helper is the case at hand: it removes them the Restart Time plus 5 seconds after the loss, 125 seconds by default, even when the session is back | The outage in a Ze-to-Ze restart whose peer set is incomplete | The parent's D18 gives the helper a limit of its own that starts when the session is back. FRR 10.7.1 keeps them until 360 seconds after the loss and no limit was found in BIRD 3.4.1, so 120 seconds fits both. A peer with a shorter limit needs a lower `max-delay`, which the guide says |
| R-14 | The record stays running however long ago BGP ended: also when BGP or graceful restart was removed from the configuration and comes back months later | AC-14, `TestUnfinishedRunFactLifecycle` | BGP did run on this database before and has restarted, so R is true, and the cost is one deferral window |
| R-20 | After `SIGTERM` or `request shutdown` and a start, the peers hold no route of Ze, and get none until the default deferral ends: the whole bound when a configured peer stays down (D15) | AC-14 (d), (e); `show bgp update-delay` reports the hold | The RFC requires the deferral of every Restarting Speaker (`RFC4724-4.1-5`). It ends at the last End-of-RIB, the bound ends it otherwise, and `max-delay` shortens it or turns it off. The guide says so |
| R-21 | The hook notes a deferral and the bound then turns out to be zero, because the new configuration has no graceful restart left. `fib-kernel` keeps its longer first timer, so leftover routes stay in the kernel up to the default bound, 30 seconds and `sweep-delay` after its start | The orphan warning of the sweep comes late | It happens at a start without graceful restart that follows a run with it. The stale candidates themselves are removed at the zero bound, so a waiting IGP route replaces a leftover route at once; only a prefix with no other route keeps the old one that long |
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

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | The previous run selected an eBGP route for prefix P and left it in the kernel; `ze` came back from `request restart` with `flush-on-stop` false and `max-delay` unset or above zero; an OSPF route for P, ranked behind eBGP, enters the Loc-RIB before P's family is released | The Loc-RIB's best for P is the stale eBGP candidate and the OSPF route is a losing candidate; the routing view entry for P carries `stale`; `sysrib`, internal and forked, emits no FIB change for P; the kernel holds the previous run's route for P, same next hop and priority, for the whole window | The OSPF candidate stays stored, ready for promotion. Prefixes with no stale candidate are untouched |
| AC-2 | The same restart; P's family is released: (a) BGP re-learns P, with the same or another next hop; (b) BGP does not re-learn P, including a family for which the peer sent only End-of-RIB while another family is still deferred | (a) the fresh path replaces the stale one, `sysrib` emits an Add or Update, and `fib-kernel` refreshes P so the final sweep keeps it. (b) the per-family event removes the stale candidate at once, the OSPF route is promoted and installed, and the BGP route is gone from the kernel | A prefix with neither a re-learned BGP path nor another candidate leaves the Loc-RIB, and `fib-kernel` removes its kernel route on `SelectionComplete` |
| AC-3 | The same restart; prefix Q has no retained BGP route; prefix R has one, and a static route for R ranked ahead of eBGP arrives | Q and R are selected and installed in the kernel at once, during deferral | R's stale candidate stays a losing candidate until release removes it |
| AC-4 | After seeding: (a) `bgp-rib` never emits `SelectionComplete`; (b) the bound is zero when the reactor arms its hold, because the new configuration has no graceful restart left; (c) the start is so slow that BGP arms its hold after the first timer of the hook would have fired; (d) `fib kernel sweep-delay 0`, with `bgp-rib` internal and forked, and `max-delay` unset or above zero | (a) the timer removes the stale candidates the deferral bound plus 30 seconds after the reactor armed its hold, or after the hook when BGP never starts, and the waiting routes are installed. (b) they are removed at once. (c) the candidates that the first timer removed are gone, no IGP route waited longer than that timer, and the start goes on. (d) from its own start on, `fib-kernel` sweeps no retained route before `SelectionComplete`, or before the timer of (a) when that never comes. In every case the deferral noted for `fib-kernel` is cleared when the stale candidates are released | Routes inserted by live protocols are untouched. In (b) `fib-kernel` sweeps a leftover route with no other candidate later than `sweep-delay` (R-21) |
| AC-5 | A stop that owes no retained-routes record: `flush-on-stop` true in the running configuration, including after a reload changed it; no FIB writer that keeps its routes (before the parent's phase 5b lands, that means no written `fib` block that keeps them; once it lands, a writer that Ze loads itself, for `static`, OSPF or IS-IS, counts as a written one, so such a stop owes a record); every Restart Time zero (once the parent's D16 lands, only when no peer has a Long-Lived Stale Time above zero either); `SIGTERM` or `request shutdown`. A start that must not seed: `max-delay 0`, `flush-on-stop` true, an expired grant, a truncated or altered record | No retained-routes record is written by such a stop, and one left by an earlier stop is not reused. Such a start seeds nothing, removes the record, and installs IGP routes at once; BGP's own deferral runs as D13 says. A damaged record is reported under `doctor-bgp-gr-marker` with its fix, and `ze` starts. A start that seeds nothing still hands the reactor its record-valid fact (AC-9) | Non-BGP routes are unchanged. The Restart State bit of the next start is decided by AC-13 to AC-15, not by this record |
| AC-6 | AC-1 to AC-3 with `bgp-rib` and `sysrib` each internal and forked | The Loc-RIB selection, the absence of FIB writes during deferral and the state after release are the same in every placement; `TestRFC4724RestartingSpeakerForwardingState` is unedited and green | The routing view's snapshot, delta and reset guarantees are unchanged |
| AC-7 | The retained routes of router A: its database is backed up, copied, inspected, or restored on router B or into another database directory; A is started twice; A's kernel boots again between stop and start | Only A's first start after the planned restart, on the same kernel boot and database tree, seeds stale candidates. B seeds none. A's second start seeds none. After a kernel boot A seeds none, while the marker still sets the Restart State bit | The marker's own grant is unchanged in each case |
| AC-8 | (a) A full-store restore is accepted with its restart, on a router that preserves forwarding state. (b) A restore is rejected. (c) The retained-routes file cannot be written at `request restart` | (a) the routes follow the marker to the restored tree and are seeded at the next start. (b) no retained-routes file remains. (c) the restart is accepted with its marker, the failure is reported under `doctor-bgp-gr-marker`, and the next start seeds nothing | In (c) the retained BGP routes can be displaced during deferral, as today: RFC 4724 asks for retention "if possible", and refusing the restart would undo the marker's reservation for a full disk |
| AC-9 | The start after a planned restart, on a store fake with an injected kernel boot identity: (a) a valid record of the same boot, with `bgp update-delay max-delay` unset or above zero; (b) the same with `max-delay 0`; (c) the same with `flush-on-stop` true in this start's configuration; (d) a record of another boot; (e) a truncated, altered or length-mismatched record; (f) a marker with no record (the stop flushed, or the write failed); (g) an expired grant; (h) no marker | The reactor BGP builds holds the consumed grant and the record-valid fact the hook decided: true in (a), (b) and (c), false in (d) to (g); in (h) it holds no grant and the fact is false. In (a) and (b), when the kernel no longer holds one recorded prefix, the reactor also holds that prefix as missing. In (c) no plugin preserves under this start's configuration, so the reactor holds every recorded prefix as missing. Only (a) seeds stale candidates. In every case the reactor's Forwarding State input is today's `ForwardingStatePreserved` over this start's configuration, and is read only with an unexpired grant | The Restart State bit follows AC-13 to AC-15. The parent's AC-11 makes the Forwarding State bit depend on the fact and on the missing prefixes; until it lands, no bit reads them |
| AC-10 | `request restart` with GR, `flush-on-stop` false and the Loc-RIB holding no BGP best (no GR peer has come up, or every BGP route was withdrawn) | The storage owner holds a retained-routes file the marker record names, holding the format version and the boot identity and no route; the next start on the same boot hands the reactor a true record-valid fact, seeds no stale candidate, and installs IGP and static routes at once. The deferral it notes for `fib-kernel` ends as in AC-4 | The ordinary BGP start and every non-BGP route are unchanged: with nothing seeded, no IGP route waits for BGP. BGP's own deferral runs as D13 says |
| AC-11 | `request restart` with graceful restart on every peer, `max-delay` unset, peers A and B configured, `bgp-rib` internal and forked. (a) A sends its End-of-RIB 5 seconds after Ze is back and B 10 seconds after. (b) B never comes up. (c) The router has only dynamic groups | (a) Ze sends no UPDATE and no End-of-RIB to A or B before B's End-of-RIB, then advertises routes chosen from what both sent. (b) The same silence toward A until the default bound expires, then Ze advertises. (c) As (b), however early the peers send their End-of-RIB: Ze cannot know how many will come. During the wait `show bgp update-delay` reports the hold as running, its value, that the value is the default, and how many peers it waits for | A family for which every peer already sent its End-of-RIB is selected without waiting for another family, as today |
| AC-12 | `max-delay` unset, `0` and `45`, each on a cold start and on a restarting start; `establish-wait 10` with no `max-delay`; and a reload that adds `max-delay 60` in the middle of a run | The reload holds nothing: `bgp-rib` goes on selecting, and 60 applies at the next start. Unset: nothing held on the cold start, the default bound on the restarting start. `0`: nothing held on either. `45`: a hold of at most 45 seconds on both. `establish-wait 10` alone is refused at commit with its fix, as today | A configuration with no graceful restart anywhere never has a deferral bound by default, so `max-delay` unset holds nothing there |
| AC-13 | `request restart` with a peer that declares (a) `long-lived` alone, (b) an empty `graceful-restart { }`, (c) `short-lived` with a Restart Time of 30 seconds, where Ze comes back after 60 seconds; (d) `request restart` where no peer declares graceful restart | In (d) nothing is written, the restart is accepted, and the next start sends no code 64 and, with `max-delay` unset, defers nothing. In (a) to (c) the next OPEN to that peer carries R set, and the start defers as D13 says. In (a) and (b) every Restart Time is zero, so no retained-routes record is written and nothing is seeded. For (a) this holds until the parent's D16 lands. Once the session was Established, a later OPEN to the same peer in the same run carries R clear (`RFC4724-4.2-6`) | In (a) and (b) code 64 lists no family today, so it holds no Forwarding State bit. The parent's D16 widens the window of (a), and code 64 of (a) goes on listing no family (the decision of 2026-11-22 in `docs/guide/graceful-restart.md`). In (c) the grant expired, so F is clear and nothing is seeded, as today |
| AC-14 | Ze runs BGP with graceful restart and ends by (a) `kill -9`, (b) a crash, (c) a stop cut off before it told every peer, (d) `SIGTERM`, (e) `request shutdown`; (f) the first start ever; (g) the database of (a) copied to, or restored on, another router; (h) as (a), but the pair could not be created during that run; (i) a planned restart whose start cannot publish the consumption (the store turned read-only) | (a) to (e): the first OPEN to each peer carries R set and F clear for every family of code 64, and the start defers as D13 says. (f) and (g): R clear, and with `max-delay` unset nothing is held. (h): Ze started and ran as usual, `doctor-bgp-gr-marker` reported the failure with its fix, and the next start is cold. (i): R set, F clear, no route seeded, the failure reported, and the retained-routes file removed when the store allows it | The retained routes of an earlier planned restart are never used after (a) to (e): that record was consumed at the start of the run that ended. After (i) a later start can still use the planned record, before its expiry, on the same kernel boot and for prefixes the kernel holds. The F bit of code 71 stays a constant until the parent's D16 |
| AC-15 | Who may write the record. (a) Capabilities are published between the acceptance of `request restart` and the stop. (b) They are published by a start that found a pending restore. (c) `bgp-gr` is released for a replacement, and the daemon is killed before the new one declares. (d) A reload removes graceful restart, and the daemon is killed. (e) A reload removes BGP and a later one adds it again, in one daemon run, with graceful restart before and after. (f) `request restart` is refused because its marker cannot be persisted | (a) the planned record is unchanged, and the next start has its grant and its routes. (b) the pending record is unchanged. (c) the next start is a restarting start. (d) the next start sends no code 64 and defers nothing. (e) the second BGP is a restarting start with F clear, no grant and nothing seeded, whether or not the first one could tell every peer that it stopped. (f) the record stays as it was and BGP's routes go on changing in the Loc-RIB | A record of another database tree is reported at each start and left alone until a planned restart replaces it, so the start after any other stop before that is cold |
| AC-16 | Only what the kernel holds. (a) A BGP winner that `sysrib` left unprogrammed at the stop. (b) A recorded prefix whose kernel route another program removed while Ze was down, with an OSPF route for it. (c) A planned restart where peer A negotiated graceful restart and peer B did not, both with routes in the kernel, `bgp-rib` internal and forked. (d) The same prefix in the main table and in a VRF, and the kernel lost one of them. (e) The kernel listing fails | (a) it is not recorded. (b) it is not seeded, and the OSPF route is installed at once. (c) the kernel holds the routes of A and of B while the daemon is down, and both are seeded. (d) only the one still held is seeded. (e) nothing is recorded at the stop, or nothing is seeded at the start, and the failure is reported | `Stop` (after `SIGTERM` or `request shutdown`) still withdraws as today. A route the kernel holds at the start and loses during deferral is not looked at again |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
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
| `TestRetainedRoutesCodecAndBootIdentity` (`internal/component/bgp/config`) | AC-5, AC-7: round trip of every recorded field; a truncated or altered encoding and another boot identity seed nothing | new |
| `TestPrepareWritesRetainedRoutes` (`internal/component/bgp/config`) | AC-5, AC-8: records the selected BGP paths when the running configuration preserves forwarding; writes none for `flush-on-stop` true, also after a reload set it, or when every Restart Time is zero (once the parent's D16 lands, only when no peer has a Long-Lived Stale Time above zero either); leaves out a winner the kernel does not hold (AC-16 (a), (d), (e)); a storage write failure leaves the marker prepared and raises the report | new |
| `TestStartHookSeedsOnlyHeldPrefixes` (`internal/component/bgp/config`) | AC-9, AC-16: a recorded prefix the forwarding plane no longer holds is not seeded and is handed to the reactor as missing; a held one is seeded, marked stale; an answer that fails seeds nothing (tagged `RFC4724-4.1-2`) | new |
| `TestForwardingStateHeldNeedsEveryPreservingPlane` (`internal/component/plugin/registry`) | AC-9 (c), AC-16: a prefix is held only when every preserving plugin holds it; a preserving plugin with no answer holds nothing; one that flushes is not asked; with no preserving plugin no prefix is held | new |
| `TestForwardingStateHeldListsZeRoutes` (`internal/plugins/fib/kernel`) | AC-16: the answer comes from the listing of Ze's own routes, by table and prefix, before the plugin runs; a route of another protocol number does not count; a failed listing holds nothing | new |
| `TestLocRIBRefusesClosedSource` (`internal/core/rib/locrib`) | AC-16 (c): once a source is refused, its inserts and removals change nothing and dispatch nothing, in every table; other sources go on | new |
| `TestStopForRestartRefusesBGPBeforeFirstClose` (`internal/component/bgp/reactor`) | AC-16 (c), AC-15 (f): the refusal is set before the first session closes, `Stop` never sets it, and a refused restart leaves it unset | new |
| `TestReservationNeverReplacesIntactRecord` (`internal/component/config/storage`) | AC-15 (a), (b), (c): reservation over a planned, pending, restored, running and cold pair changes no byte; over a missing or damaged pair it creates a running one | new |
| `TestSecondBGPStartAsksTheStorageOwner` (`internal/component/bgp/config`) | AC-15 (d), (e): only the first reactor takes the hook's answer; a later one is a restarting start with no grant and no seed; a start with no graceful restart left sends no code 64 and gets a bound of zero | new |
| `TestDeferralBoundFollowsRestartAndMaxDelay` (`internal/component/bgp/config`) | AC-12: the bound for `max-delay` unset, `0` and `45` on a cold and on a restarting start; a configuration with no graceful restart gives none; the default is declared once and both halves read it | new |
| `TestSelectionDeferralArmsOnDefaultBound` (`internal/component/bgp/plugins/rib`) | AC-11: with `max-delay` unset, deferral arms on a restarting start and not on a cold one; it releases on the last peer's End-of-RIB, and at the default bound on a fake clock when a peer never comes up (tagged `RFC4724-4.1-5` and `RFC4724-4.1-8`) | new |
| `TestReactorPublishesDeferralBoundBeforePeersStart` (`internal/component/bgp/reactor`) | AC-11, AC-12: the reactor publishes the bound once per start of its peers, before the first peer starts, with the default mark; a bound of zero is published too | new |
| `TestReloadArmsNoSelectionDeferral` (`internal/component/bgp/plugins/rib`) | AC-12: an accepted configuration that adds or raises `max-delay` in the middle of a run arms no deferral, and selection goes on. Red before the fix | new |
| `TestConsumeLeavesRecordRunning` (`internal/component/config/storage`) | AC-14: reading a planned, restored, running or cold record publishes a running one, and a pending restore stays as it is; the answer says "ran before" for each but the cold one; a second read answers "ran before" with no expiry and no routes; a planned record whose expiry has passed still answers a restarting start (AC-13); a publication that fails answers "ran before" with no grant and removes the routes file (AC-14 (i)) | new |
| `TestUpdateDelayHoldArmsOnDefaultBound` (`internal/component/bgp/reactor`) | AC-11: the same for the first-advertisement hold, and what `show bgp update-delay` reports for a hold that runs on the default | new |
| `TestRestartStateBitOwedWithoutRestartTime` (`internal/component/bgp/config`) | AC-13: preparation with `long-lived` alone, an empty `graceful-restart { }`, and a mix of peers, then the capability bytes of the next start: R set in each, and the window is the longest Restart Time until the parent's D16 widens it. With no peer that declares graceful restart, preparation writes nothing and answers no error, on a store with no reserved pair (AC-13 (d)) (tagged `RFC4724-4.1-4`) | new |
| `TestRestartStateBitEndsAtFirstEstablished` (`internal/component/bgp/reactor`) | AC-13: R stays set across failed attempts and after the window ran out, clears for a peer once its session was Established, and stays set for a peer whose session was not (tagged `RFC4724-4.1-4` and `RFC4724-4.2-6`) | new |
| `TestUnfinishedRunFactLifecycle` (`internal/component/config/storage`) | AC-14: durable before it is relied on, still running after the store was closed and opened again, refused for another database tree, absent from a backup, and a failed write is returned to the caller | new |
| `TestCutOffRunMakesARestartingStart` (`internal/component/bgp/config`) | AC-14: cases (a) to (i) on a store fake: R, F and the bound of the next start (tagged `RFC4724-4.1-4`) | new |
| `TestStartHookHandsRecordValidFact` (`internal/component/bgp/config`) | AC-9: cases (a) to (h) drive the hook with a store fake and an injected boot identity, then build the reactor and read the grant, the fact and the missing prefixes it holds; in (c) every recorded prefix is missing; only (a) seeds; the Forwarding State input equals `ForwardingStatePreserved` of the start's configuration in every case | new |
| `TestPrepareWritesRecordWithNoRoutes` (`internal/component/bgp/config`) | AC-10: preparation over a Loc-RIB with no BGP best writes a header-only record the marker names; consuming it on the same boot gives a true fact and no stale candidate | new |
| `TestBeforeStartRunsBeforeFirstPhase` (`internal/component/plugin/server`) | AC-4: the hook of a selected registration runs before any plugin process is started, an unselected one's does not, and its stop function runs at server stop | new |
| `TestStartHookNotesDeferralForKernelSweep` (`internal/component/bgp/config`) | AC-4, AC-10: when the hook returns, `ribevents.ActiveSelectionDeferral` answers `max-delay` or the default plus 30 seconds, on a restarting start with `max-delay` unset and on any start with it above zero, seeded or not; it answers zero on a cold start with `max-delay` unset and on any start with `0`; `SelectionComplete`, a bound of zero, the timer and the stop function each clear it | new |
| `TestSelectionDeferredCarriesReleaseMargin` (`internal/component/bgp/plugins/rib`) | AC-4 (d): `selection-deferred` carries the bound plus 30 seconds. Red before the fix | new |
| `TestRetainedStaleSweepOnEventsAndTimer` (`internal/component/bgp/config`) | AC-4: the per-family event sweeps one family, the final event sweeps all and cancels the timer, a bound of zero sweeps all, and the timer sweeps when no event arrives | new |
| `TestSelectionDeferralEmitsFamilyCompleteBeforeAllComplete` (`internal/component/bgp/plugins/rib`) | AC-2: a dirty family's event follows its reselection; a route-less family's event is emitted on its End-of-RIB while another family is deferred; the timer path emits one per family | new |
| `TestSysRIBDeferralRetainsBGPWinnerOverIGP_LocalAndForked` (`internal/component/sysrib`) | AC-1, AC-2, AC-3, AC-6: in both modes an unprogrammed stale winner emits nothing and is not tracked, cascaded or installed by the permission sweep; Q and R are installed; stale to fresh emits an Add with equal fields; a stale winner over a programmed prefix emits an Update | new |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Retained-routes length in the marker record | 0 (no file) or the exact file length | the file's length | a file shorter than the record says: none returned, file removed | a file longer than the record says: none returned, file removed |
| `bgp update-delay max-delay` | `0..3600` seconds, existing parser; unset is its own case (D13) | `3600`; `0` defers and seeds nothing | refused by the existing parser | refused by the existing parser |
| Retention window (longest Restart Time, until the parent's D16 adds the Long-Lived Stale Time) | `0..4095` seconds | `4095` | `0`: R is set when a peer declares graceful restart, and no retained-routes record is written | refused by the existing parser of the leaf |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `gr-restart-defers-by-default` | `test/plugin/gr-restart-defers-by-default.ci` | AC-11 (a): graceful restart on two peers, no `update-delay`, `request restart`. Peer A sends routes and End-of-RIB first, peer B later with a better path for one of them. A sees no UPDATE before B's End-of-RIB and never sees the losing path. Control: a cold start of the same configuration advertises without waiting. Red before the fix | new |
| `gr-restart-defers-by-default-forked` | `test/plugin/gr-restart-defers-by-default-forked.ci` | The same with `bgp-rib` forked | new |
| `gr-restart-state-bit-without-restart-time` | `test/plugin/gr-restart-state-bit-without-restart-time.ci` | AC-13 (a) and (b): after `request restart` the OPEN each peer receives has R set. Red before the fix | new |
| `gr-restart-state-bit-after-kill` | `test/plugin/gr-restart-state-bit-after-kill.ci` | AC-14 (a), (d) and (f): the first start ever sends R clear; the daemon is killed and started again, and the peer's next OPEN has R set and F clear; then it is stopped by `SIGTERM` and started again, and the next OPEN has R set and F clear again. Red before the fix | new |
| `gr-restart-keeps-bgp-route-over-igp` | `test/plugin/gr-restart-keeps-bgp-route-over-igp.ci` | Linux, in QEMU, with network namespaces: `ze` with `fib kernel`, GR and `max-delay` learns P, R and S from a GR peer, is restarted with `request restart`, and meets an OSPF route for P and Q and a static route for R ranked ahead of eBGP before the peer's End-of-RIB. Reads the kernel table: P keeps its BGP route, Q and R are installed at once, no UPDATE for P, R or S leaves before End-of-RIB; then the peer re-announces R only: P moves to OSPF, S is removed. Red before the fix on P | new |
| `gr-restart-keeps-bgp-route-over-igp-forked` | `test/plugin/gr-restart-keeps-bgp-route-over-igp-forked.ci` | The same scenario with `bgp-rib` and `sysrib` forked, and `fib kernel sweep-delay 0` (AC-4 (d)): the kernel still holds P's BGP route until the peer's End-of-RIB | new |

Both follow `test/ldp/restart-keeps-bgp-route-at-push-slot.ci`: one `.ci` line driving a registered fixture, `option=needs-linux:caps=net-admin`, `option=storage:value=disk`. Unlike that fixture they restart through the real `request restart`, so the record is written by the path under test.

In both, a second BGP peer has no graceful restart, and the fixture reads the
kernel table while the daemon is down: the routes of both peers are there
(AC-16 (c), A-10). It then deletes one recorded route before it starts the
daemon again, and that prefix takes its OSPF route at once (AC-16 (b)).

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| Restart State bit after a planned restart | `gr-restart-state-bit-planned` | FRR and BIRD | D14: the peer reads R set in the OPEN of a restarted Ze whose Restart Time is zero, and sends its routes without waiting for Ze's End-of-RIB | new |
| Restart State bit after a crash | `gr-restart-state-bit-crash` | FRR and BIRD | D15: Ze is killed and started again. The peer reads R set and F clear, drops the routes it kept for Ze, and sends its own at once. Both sides converge. Then the same after `SIGTERM` and a start: R set, F clear, both sides converge | new |
| Default deferral | `gr-restart-default-deferral` | FRR and BIRD, one of each on one Ze | D13: neither peer receives a route from Ze before both sent their End-of-RIB, and both end with Ze's final choice | new |

D7 itself changes no byte on a BGP session: it is the Restarting Speaker's local
forwarding plane, proven against the Linux kernel in QEMU as
`ai/doors/forwarding.md` requires.

## Subsystems changed

- `internal/component/config/storage` - the restart record names a private retained-routes file by digest and length; prepare takes the bytes, consume returns them once with the grant, rebind keeps them, discard removes them
- `internal/component/bgp/config` - encodes the selected BGP paths at preparation; consumes the marker in the pre-tier hook, seeds the Loc-RIB, subscribes and arms the timer; the reactor takes the consumed grant
- `internal/component/bgp/plugin` - the BGP registration declares the pre-tier hook and receives the two completion events
- `internal/component/plugin/registry` - `Registration.BeforeStart`
- `internal/component/plugin/server` - calls the hook of each selected registration before the first plugin phase and runs its stop function at stop
- `internal/core/rib/locrib` - the stale mark on `Path`, the stale insert, the sweeps by source and family
- `internal/core/bgp/ribevents` - the per-family completion event
- `internal/component/bgp/plugins/rib` - releases report every family; the per-family event is emitted and declared
- `pkg/plugin/rpc` - `RouteViewPath.stale`
- `internal/component/sysrib` - carries the mark; declines an unprogrammed stale winner; stale to fresh is a change
- `internal/test/fixture` - the fixture behind the two `.ci` tests, and the two marker callers updated to the new prepare

D13, D14 and D15 add these, and widen the work in the storage, `bgp/config`,
`bgp/plugin` and `bgp/plugins/rib` subsystems above:

- `internal/component/bgp/yang` - the `max-delay` leaf loses its default and its text says what an unset value means
- `internal/component/bgp/reactor` - decides the bound when it arms the hold and publishes it; how long the Restart State bit is owed; makes the Loc-RIB refuse BGP's changes before a planned restart closes a session
- `internal/core/bgp/events` - the deferral-bound event

The rule that only held prefixes are recorded and seeded adds:

- `internal/component/plugin/registry` - `ForwardingStateHeld`, beside `ForwardingStatePreserved`
- `internal/plugins/fib/kernel` - the answer, from its listing of Ze's own routes
- `internal/core/rib/locrib` - the refusal of one source's changes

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
| 2 | Config syntax changed? | Yes | The meaning of an unset `max-delay` changes (D13), and rows 6 and 17 follow it: `docs/guide/configuration.md`, `docs/features/bgp-protocol.md` and `docs/architecture/behavior/peer-lifecycle.md` (see `### Documents departed from`) |
| 3 | CLI command added/changed? | Yes | `show bgp update-delay` reports a hold that runs on the default |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/process-protocol.md`: `RouteViewPath.stale` and the per-family completion event |
| 5 | Plugin added/changed? | No | No new plugin |
| 6 | Has a user guide page? | Yes | `docs/guide/graceful-restart.md`: forwarding retention during deferral, and when it does not apply; the default deferral after a restart, how to shorten it and how to turn it off (D13); when the Restart State bit is set (D14, D15) |
| 7 | Wire format changed? | No | No byte layout changes. The value of the Restart State bit and the moment of the first UPDATE do (D13 to D15), which row 6 documents and the interop scenarios prove |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md`, as row 4 |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc4724.md`: the new tests tagged on `RFC4724-4.1-1`, `4.1-2`, `4.1-4`, `4.1-5`, `4.1-8` and `4.2-6`, with their discrimination records |
| 10 | Test infrastructure changed? | No | Uses the existing fixture and QEMU `.ci` runner |
| 11 | Affects daemon comparison? | No | None |
| 12 | Internal architecture changed? | Yes | `docs/architecture/storage-backends.md` ("BGP graceful-restart permission"), `docs/architecture/rib/unified-locrib.md`, `docs/architecture/hub-architecture.md` (the pre-tier hook beside the boot effect), `docs/architecture/plugin/plugin-relationships.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | The per-family completion event in `ribevents`, the `bgp-rib` sends and the `bgp` receives; the deferral-bound event in `bgp/events`, the `bgp` sends and the `bgp-rib` receives; `Registration.BeforeStart`. Both events are described in `docs/architecture/api/process-protocol.md` |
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
| Reading ownership of the kernel's leftover routes from `rtm_protocol` or the metric | Ze writes every route as protocol 250, and the metric is the protocol's own, so the kernel cannot say which route was BGP's or at which distance |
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

### Documents departed from

None of these is a decision row. Each states today's behavior.

| Document | Section | Before | After | Rationale and doc update |
|----------|---------|--------|-------|--------------------------|
| `docs/architecture/behavior/peer-lifecycle.md` | The startup hold | "An absent `max-delay`, or `max-delay 0`, arms nothing" | Absent arms the default bound on a restarting start and nothing on a cold one; `0` arms nothing | D13, `RFC4724-4.1-5`. Updated in this spec |
| `docs/features/bgp-protocol.md` | Startup convergence hold (`update-delay`) | "An absent `max-delay`, or `max-delay 0`, is the default and holds nothing." | The same change | D13. Updated in this spec |
| `docs/guide/configuration.md` | Startup Convergence Hold (`update-delay`) | "0, the default, disables the hold" | `0` disables the hold and is not the default. The page's advice stays: keep `max-delay` below the time a neighbor keeps stale routes. Its sentence on a neighbor that runs Ze ("five seconds after the Restart Time, counted from the loss of the session, so there the restart and `max-delay` together must take less than that") stays true until the parent's D18 lands, which updates it | D13. Updated in this spec, with the same text in the schema |
| `docs/guide/graceful-restart.md` | The Two Bits Ze Sets at Connection Time | The Restart State bit follows the marker's window | The bit follows the restart, planned or not, until the session is back | D14 and D15. Updated in this spec |
| `docs/guide/graceful-restart.md` | The Two Bits Ze Sets at Connection Time | "If startup cannot read or durably consume the local marker, the Restart State and Forwarding State bits stay clear." | Both stay clear when the marker cannot be read. When it was read and only its consumption could not be saved, the Restart State bit is set and the Forwarding State bit stays clear | D15, AC-14 (i). Updated in this spec |
| `docs/architecture/storage-backends.md` | BGP graceful-restart permission | "At startup BGP can use an unexpired permission once, after the owner durably publishes a cold record. If the reservation is damaged, provisioning a fresh cold pair gives the next planned restart a clean starting point." | The start and the reservation publish a running record, which says that BGP ran with graceful restart on this database. The permission is still used once, after that publication | D15. Updated in this spec |

### Choices for Thomas

**C-1: how long a restarted Ze waits by default (D13).** After a restart, Ze
must wait until every peer has sent all its routes before it chooses and
advertises. The RFC asks for an upper limit on that wait and names no number,
except that it has to be "large enough, so as to provide all the peers of the
Restarting Speaker with enough time to send all the routes" (RFC 4724 Section
4.1). The number is Thomas's.

Example: Ze restarts, peer A is back at once, and peer B stays down. A receives
nothing new from Ze until the limit. After a planned restart that kept the
kernel routes, A keeps using Ze's old routes meanwhile. After any other stop, a
crash or `systemctl stop`, A has no route of Ze until the limit.

| Option | Who uses it | What it costs |
|--------|-------------|---------------|
| **120 seconds (recommended)** | FRR 10.7.1 | With a peer that stays down, the others wait 2 minutes |
| 240 seconds | BIRD 3.4.1 | The same wait is 4 minutes. A very large table has more time to arrive |
| Shorter, for example 60 seconds | Neither | Ze can choose before a large peer has sent its table, then change its mind |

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
- When the other router also runs Ze, it drops the old routes 125 seconds after
  the loss today, so the restart and the wait together can outlast it. The
  parent's D18 corrects that router's side.

The operator changes the number with `bgp { update-delay { max-delay 60; } }`,
which also holds a first start, and turns it off with `max-delay 0`.

## Implementation Steps

1. **Phase: wiring.** `Registration.BeforeStart` and its call before the first plugin phase; the stale mark on `Path` and `RouteViewPath`; the per-family event and its two bus declarations. Tests first: `TestBeforeStartRunsBeforeFirstPhase`, and the functional test written and red on P.
2. **Phase: Loc-RIB.** The stale insert and the sweeps. Tests: the three `TestLocRIB...`. Page: `docs/architecture/rib/unified-locrib.md`.
3. **Phase: storage.** The record names the file; prepare, consume, rebind, discard. Test: `TestRestartRoutesFollowMarker`. Page: `docs/architecture/storage-backends.md`.
4. **Phase: BGP stop and start.** The encoding with the boot identity; preparation; the pre-tier hook consuming, seeding, subscribing and arming the timer; the reactor taking the consumed grant and the record-valid fact. Tests: `TestRetainedRoutesCodecAndBootIdentity`, `TestPrepareWritesRetainedRoutes`, `TestPrepareWritesRecordWithNoRoutes`, `TestStartHookHandsRecordValidFact`, `TestRetainedStaleSweepOnEventsAndTimer`. Pages: `docs/architecture/hub-architecture.md`, `docs/architecture/plugin/plugin-relationships.md`.
5. **Phase: release.** `bgp-rib` reports every released family and emits the event. Test: `TestSelectionDeferralEmitsFamilyCompleteBeforeAllComplete`. Page: `docs/architecture/api/process-protocol.md`.
6. **Phase: `sysrib`.** The mark in `protocolRoute`; the declined stale winner at the five sites; stale to fresh as a change. Test: `TestSysRIBDeferralRetainsBGPWinnerOverIGP_LocalAndForked`.
7. **Phase: held routes.** It lands with phase 4, because seeding without it can block an IGP route: `ForwardingStateHeld` and its answer, the check at the stop and at the start, and the Loc-RIB's refusal of BGP's changes during a planned restart. Tests: `TestForwardingStateHeldNeedsEveryPreservingPlane`, `TestForwardingStateHeldListsZeRoutes`, `TestStartHookSeedsOnlyHeldPrefixes`, `TestLocRIBRefusesClosedSource`, `TestStopForRestartRefusesBGPBeforeFirstClose`. The hook's note of the deferral for `fib-kernel` lands here too, because seeded routes need it: `TestStartHookNotesDeferralForKernelSweep`.
8. **Phase: restarting starts (D14, D15).** The running mode of the marker record, published at the consumption and created at the reservation of a missing or damaged pair; the preparation that writes a planned record whatever the Restart Times, and nothing when no peer declares graceful restart; whether BGP ran before in the answer of the consumption; a later BGP start of the same run; R until first Established. Tests: `TestUnfinishedRunFactLifecycle`, `TestConsumeLeavesRecordRunning`, `TestReservationNeverReplacesIntactRecord`, `TestSecondBGPStartAsksTheStorageOwner`, `TestCutOffRunMakesARestartingStart`, `TestRestartStateBitOwedWithoutRestartTime`, `TestRestartStateBitEndsAtFirstEstablished`, and their two `.ci` tests.
9. **Phase: default deferral (D13).** After C-1 is settled: one bound, decided by the reactor when it arms its hold and published to `bgp-rib` as the deferral-bound event. Tests: `TestDeferralBoundFollowsRestartAndMaxDelay`, `TestReactorPublishesDeferralBoundBeforePeersStart`, `TestReloadArmsNoSelectionDeferral`, `TestSelectionDeferralArmsOnDefaultBound`, `TestSelectionDeferredCarriesReleaseMargin`, `TestUpdateDelayHoldArmsOnDefaultBound`, `gr-restart-defers-by-default.ci` and its forked twin. Pages: those of `### Documents departed from`.
10. **Phase: proof.** The three interop scenarios, the two kernel `.ci` tests green in QEMU, the `RFC4724-4.1-1`, `4.1-2`, `4.1-4`, `4.1-5`, `4.1-8` and `4.2-6` tags and their discrimination records, `docs/guide/graceful-restart.md`, and the owned journal rows marked fixed in the closing commit.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | AC-1 to AC-16 each proven; AC-1 to AC-3 and AC-16 (b) and (c) read from the kernel table |
| Marker writers | The three moments of the design are the only writers, no path writes cold, and none makes an intact planned or pending record running before a start used it |
| Feature completeness | Internal and forked `bgp-rib` and `sysrib` |
| Correctness | No store key holds the routes; the file is returned once, only with a grant of this tree; another boot seeds nothing; the hook runs before the first phase, and notes the deferral before it returns; `Reselect` keeps the mark; a route-less family emits its event; the timer and the stop function remove what is left and clear the note |
| Data flow | The Loc-RIB sweep never reads `ribevents.ActiveSelectionDeferral`: the hook sets and clears it, and `fib-kernel` alone reads it; the Loc-RIB, storage, `plugin/registry` and `plugin/server` import nothing from BGP |
| Rule: performance | The insert hot path allocates nothing more; `stale` is omitted from every ordinary routing view entry |
| Rule: rfc-compliance | The enforcing code quotes RFC 4724 Section 4.1; `TestRFC4724RestartingSpeakerForwardingState` is unedited |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Unit tests of each changed package pass | The scoped package tests, with `-tags ze_bgp` for the BGP packages |
| Kernel proof passes in QEMU | `./le test qemu ci test test/plugin/gr-restart-keeps-bgp-route-over-igp.ci`, and the forked twin |
| The existing `RFC4724-4.1-1` test is untouched | `git diff` of `internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go` is empty |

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

## Known Limitations

- A `bgp-rib` that is restarted alone while the hold runs gets no bound and selects at once (R-16). Ze still advertises nothing before the reactor's hold ends.
- A daemon that is killed writes no record of its routes. The next start is a restarting start (D15) but seeds nothing, so an IGP route can replace a BGP route the kernel still holds. RFC 4724 Section 4.1 asks for retention "if possible".
- After `SIGTERM` or `request shutdown` and a start, Ze's peers have none of its routes until the deferral ends (R-20). The operator shortens the wait with `max-delay`, or turns it off with `max-delay 0`.
- After `request reboot`, or a kernel that booted again, the Restart State bit is set and no route is retained. Until the parent's AC-11 lands, the Forwarding State bit of code 64 keeps today's rule while the grant is unexpired, the start's configuration alone, so it can still claim forwarding that the kernel lost. This spec delivers what AC-11 reads: the record-valid fact and the missing prefixes (AC-9), and a record at every forwarding-preserving stop that opens a retention window (AC-10).
- A route the kernel holds at the start and loses during deferral stays a stale candidate until its family is released.
- A record of another database tree is never used and never replaced by running, so on that router a crash is a cold start until the next planned restart writes a record of its own (AC-15).

## RFC Documentation (Scope: protocol)

The enforcing code quotes RFC 4724 Section 4.1 above the stale insert and the
sweeps, the preparation and the seeding, the release that emits the per-family
event, and each site where `sysrib` declines a stale winner.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4724 Section 4.1 (`RFC4724-4.1-1`, `RFC4724-4.1-2`, `RFC4724-4.1-3`, `RFC4724-4.1-6`) | With graceful restart enabled, `fib kernel` at its default `flush-on-stop` false and `bgp update-delay max-delay` unset, a planned restart keeps the BGP routes of the Loc-RIB in the kernel, marked stale in the Loc-RIB, against worse-ranked routes through deferral, and refreshes or removes them once selection has run | `flush-on-stop true` retains nothing; `max-delay 0` defers nothing and seeds nothing; `rib { distance }` ranking another protocol ahead of BGP installs that route during deferral | `test/plugin/gr-restart-keeps-bgp-route-over-igp.ci`, `TestLocRIBStaleCandidateCompetesAndIsSwept`, `TestStartHookSeedsOnlyHeldPrefixes`, `TestSysRIBDeferralRetainsBGPWinnerOverIGP_LocalAndForked` | `TestPrepareWritesRetainedRoutes`, prefix R of the `.ci` |
| RFC 4724 Section 4.1 (`RFC4724-4.1-5`, `RFC4724-4.1-8`, D13) | With graceful restart enabled and nothing else set, a restarting start defers route selection until every peer's End-of-RIB or the default bound | `max-delay 0` never defers; `max-delay N` bounds every start at N seconds; a cold start defers nothing by default | `test/plugin/gr-restart-defers-by-default.ci`, `TestSelectionDeferralArmsOnDefaultBound` | `TestDeferralBoundFollowsRestartAndMaxDelay` |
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
- [ ] AC-1..AC-16 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Scoped unit tests and the two QEMU `.ci` tests pass in the main checkout (run by the main thread; GitHub CI runs whole-tree verification on push)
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
