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
| Updated | 2026-12-08 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Split from `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects.md` (D7,
recorded 2026-11-24 from journal row
`reconciler-claims-state-another-owner-installed`). The parent owns D5a, D5b,
D8, D9, D10, D11, V1, I1, its own acceptance criteria and its journal rows.
This child owns D7, the acceptance criteria AC-1 to AC-10 below and the one
journal row in `## Owned journal rows`. AC-1 to AC-8 are the ones the parent's
Task names; AC-9 and AC-10 carry what the parent's D11 (its AC-11, the
Forwarding State bit) reads from this child: the record-valid fact the start
hook hands the reactor, and a record written at every stop that arms a marker
and preserves forwarding, even one whose Loc-RIB holds no BGP route.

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
  forwarding." (`RFC4724-4.1-1`, `RFC4724-4.1-3`)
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
   BGP paths the Loc-RIB has selected. The storage owner keeps them in a
   private host-local file beside the marker, next to `database.lock`, and the
   marker record names that file by digest and length. The record is written
   at every stop that arms a marker while the running configuration preserves
   forwarding state, even when the Loc-RIB holds no BGP route: it then holds
   its format version and the kernel boot identity alone, which is still the
   evidence that this stop left the forwarding plane in place on this boot.
   Nothing is written when the running configuration does not preserve
   forwarding state (`flush-on-stop` true), and nothing is written on a stop
   that arms no marker (`SIGTERM`, `request shutdown`, a zero restart time):
   the next start is then cold, as today.
2. **Consumed once, before any plugin starts.** At the next start BGP consumes
   the marker before the first plugin tier is started. The storage owner
   returns the retained routes only with an unexpired grant this router
   recorded for this database, and only once. Whenever bytes come back, BGP
   decodes them and compares their boot identity with the running kernel's,
   and hands the reactor, beside the consumed grant, the record-valid fact:
   the record came back, decoded whole, and carries the running kernel's boot
   identity. The fact does not depend on `bgp update-delay max-delay`; the
   parent's AC-11 reads it for the Forwarding State bit. BGP seeds the routes
   into the Loc-RIB as stale candidates when the record is valid, this start
   preserves forwarding state and sets `bgp update-delay max-delay`.
   Otherwise it seeds nothing and the start behaves as today.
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
   `fib-kernel` sweeps what nothing refreshed. A timer bounded by `max-delay`
   removes them if `bgp-rib` never completes.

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
  → Constraint: `RFC4724-4.1-1` (retain the forwarding state of Loc-RIB routes and mark it stale), `RFC4724-4.1-3` (no difference between stale and other state in forwarding), `RFC4724-4.1-6` (update forwarding state and remove the remaining stale state after route selection)
  → Constraint: `TestRFC4724RestartingSpeakerForwardingState` (`internal/plugins/fib/kernel/rfc4724_restarting_fib_test.go`) is not edited; D7's proofs are new tests

**Key insights:**
- The Loc-RIB is the one cross-protocol selection authority for internal and forked `sysrib`, so the retained BGP route has to be a candidate there. A candidate that wins there means `sysrib` sends no install for the losing IGP route, and `fib-kernel` is not asked to replace anything.
- The retained routes are host-local state of one planned restart. They ride the restart marker: same owner, same place, same single consumption. A store key would travel in a backup and seed another router's Loc-RIB.
- A kernel that booted again holds none of the routes the record describes. The record carries the kernel boot identity, and a start on another boot seeds nothing while the marker still sets the Restart State bit.
- `ribevents.ActiveSelectionDeferral` is a process-local value a forked `bgp-rib` cannot set in the daemon, so release is coordinated on the bus and bounded by a timer the daemon derives from its own `max-delay`.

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
- A cold start installs IGP and BGP routes at once, as today. A cold start is any start with no unexpired marker, no retained-routes record, `flush-on-stop` true or `max-delay` zero.
- During deferral, a prefix with no stale candidate takes an IGP or static route at once, and so does a prefix whose stale candidate loses on administrative distance.
- The marker's own behavior: reservation, the refusal of a restart whose marker cannot be persisted, single consumption, and the Restart State bit. The reactor's Forwarding State input keeps today's rule (`consumeGRMarker` sets it from `registry.ForwardingStatePreserved` over this start's configuration alone): this spec only hands the reactor the record-valid fact beside the grant, and the parent's AC-11 changes the input to that fact AND `ForwardingStatePreserved`.
- `fib-kernel`'s `startupSweep`, `waitAndSweepStale`, `staleTables` and `retained`, and `TestRFC4724RestartingSpeakerForwardingState`, are untouched.
- Internal and forked `sysrib`, and internal and forked `bgp-rib`, select and forward identically.

**Behavior to change:**
- After a planned restart that preserved forwarding state, the previous run's selected BGP paths are stale candidates in the Loc-RIB until BGP's deferred selection replaces or removes them.
- `sysrib` writes nothing to the FIB for a stale winner it has not programmed, and follows the Loc-RIB when the stale candidate is replaced or removed.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Restart marker owned by the storage owner | `internal/component/config/storage/restart_marker.go` `RestartMarkerStorage`; `internal/component/config/storage/restart_record.go` `restartMarkerRecord`; `docs/architecture/storage-backends.md`, "BGP graceful-restart permission" | Keeps one router's restart permission in a private file pair beside `database.lock`, bound to the database tree, consumed once | Extends: the record names one more private file, the retained routes, by digest and length; prepare takes the bytes and consume returns them with the grant. No second owner, place or lifecycle is added |
| Restart preparation seam | `internal/component/config/infra/bgp.go` `GRMarkerHooks`, `PrepareGRMarker`; `cmd/ze/hub/infra_setup.go` `SetCapabilityRestartLifecycle`; `internal/component/plugin/server/daemon_restart.go` `acceptStop` | Runs BGP's marker preparation before a restart, reboot or restore is accepted, and refuses the stop when it fails | Reuses unchanged: BGP's preparation, already called there, also records the routes. It reads the running configuration from the reactor BGP built (`GetConfigTree`), so the seam carries nothing new |
| Marker consumption at BGP start | `internal/component/bgp/config/loader.go` `readGRMarker`, `consumeGRMarker` | Consumes the marker while the BGP plugin builds its reactor, in the second startup tier | Replaces the call site: consumption moves before the first tier, and the reactor takes the grant already consumed. One consumption per start remains |
| Forwarding-state prediction | `internal/component/plugin/registry/registry.go` `ForwardingStatePreserved`, `Registration.PreservesForwardingState` | Answers from configuration whether a forwarding plugin keeps its routes after ze stops | Reuses unchanged, at stop (running configuration) and at start |
| Kernel boot identity | `internal/plugins/traffic/netlink/snapshot_linux.go` `currentBootID`; `docs/architecture/storage-backends.md`, Facts | Binds a saved qdisc snapshot to the kernel boot that it describes | Extends the same rule to the retained routes: the record carries the boot identity and is ignored on another boot. BGP reads the file itself, because a BGP package cannot import a traffic backend |
| Unified Loc-RIB selection | `internal/core/rib/locrib/manager.go` `RIB.Insert`, `Remove`; `internal/core/rib/locrib/entry.go` `selectBest`; `internal/core/rib/locrib/distance.go` `resolvedDistance`, `Reselect` | Selects across protocols by distance then metric for internal and forked `sysrib` | Extends: a stale mark on `Path`, an insert that sets it, and a removal of every stale path of one source, for one family or all. Selection itself is unchanged |
| Selected routing view | `pkg/plugin/rpc/route_view.go` `RouteViewPath`; `internal/component/sysrib/route_view_path.go` `routeViewCopyEntry`; `internal/component/sysrib/projection_path.go` `projectionPath` | Carries the selected path from the daemon's Loc-RIB to a forked `sysrib` | Extends: one optional `stale` field, written and read at those two sites |
| `sysrib` winners Ze does not program | `internal/component/sysrib/sysrib.go` `recordOSInstalledWinner`; `internal/component/sysrib/fibimport.go` `recordWithheldWinner`, `trackNextHopGroup`, `fibStateChange` | Records a best route without an install, and keeps it out of next-hop tracking, cascades and the permission sweep | Extends: an unprogrammed stale winner is a third such state, declined at the same five sites |
| Selection deferral and its bus events | `internal/component/bgp/plugins/rib/selection_deferral.go` `evaluateReleasesLocked`, `releaseAll`, `reselectDeferredFamily`, `emitSelectionComplete`; `internal/core/bgp/ribevents/ribevents.go` `SelectionComplete` | Holds selection per family, reselects dirty families on release and announces the end of deferral | Extends: every released family, dirty or route-less, is announced in a per-family event after its reselection |
| Boot effect of a registration | `internal/component/plugin/registry/registry.go` `Registration.BootEffect`; `cmd/ze/hub/main.go` `RunBootEffects` | Runs a plugin's own boot work once per daemon start, after the plugin server is started | Does not apply: it runs after the first tier started. A sibling field, `BeforeStart`, runs before the first tier and follows the same shape |
| Stale retention in `fib-kernel` | `internal/plugins/fib/kernel/fibkernel.go` `startupSweep`, `waitAndSweepStale`, `ownsSlotLocked` | Keeps the previous run's routes and sweeps the unrefreshed ones after `SelectionComplete` | Reuses untouched: with the stale candidate winning in the Loc-RIB, no install arrives for the losing IGP route |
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
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins" | agrees | Adds no command path and no selector word |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "A pipe operation works on the answer of the command before it" | agrees | Adds and replaces no pipe operation |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "renders its scalar key-value block above" | agrees | Changes no text or table layout |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "are declared command-owned pipe operations" | agrees | Adds no BGP peer view |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "no `request interface` command" | agrees | Adds no `request` command |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Adds, changes and removes no interface command, in the shell or in the CLI |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich, logically nested data tree" | agrees | Adds no operational subject, view or subcommand, and changes no answer: the before and after examples read the existing `show rib candidates prefix <prefix>`, whose path rows (`selected`, `hidden`, `distance`) show a seeded stale BGP path as the BGP path it was |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "`\| status` and `\| summary` are standard pipe commands across subjects" | agrees | Adds no pipe operation, no `status`, `summary`, `brief` or `detail` subcommand, and no single-key pipe name |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally" | agrees | Changes no renderer and no answer's shape in any format |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "Keep the raw IP address as the map key and inject `<key>-name` / `<key>-origin` inside each row object" | agrees | Changes no identity-keyed answer and no `\| resolve` or `\| origin` decoration |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "`peer` holds the configured peer name (for example `"edge1"`) and `address` holds the peer's IP address" | agrees | Changes none of the five `show bgp` peer-row commands |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "Nest `show bgp rib` path attributes under `attributes` to match `show bgp rib best` uniformly" | agrees | Changes no `show bgp rib` payload: the stale candidates live in the daemon's Loc-RIB, never in `bgp-rib`'s store that `show bgp rib` reads |
| `docs/architecture/meta/role.md` | Design decisions | decision of 2026-12-07 | "an OTC Attribute a route already carries is never rewritten or stripped" | agrees | Reads, writes and strips no OTC Attribute: the record holds Loc-RIB selection and forwarding fields only, and a stale candidate is never advertised to a peer (A-4) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "The settings a client gives feature X (the BFD timers or the BFD profile a BGP peer uses) are X's configuration" | agrees | Adds no YANG node: the design reads the existing `bgp update-delay max-delay` and, through `registry.ForwardingStatePreserved`, `fib kernel flush-on-stop`, each defined by its own feature's module |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "use/store the hash of the yang we pre-compiled" | agrees | Adds no YANG |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache" | agrees | Adds no generated file |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "follow shell key conventions" | agrees | Touches no interactive key handling |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "resolves next hops against directly connected networks" | agrees | Changes no dependency of the BGP RIB and names no plugin in engine code |
| `docs/architecture/rib/unified-locrib.md` | Owner requirement: internal and external system RIB | subsystem `internal/core/rib/locrib`, `internal/component/sysrib`; page this spec changes | "Both execution modes must preserve distances, next-hop resolution, ECMP, candidate inspection, configuration changes, FIB output, and recovery." | agrees | Selection stays in the daemon's Loc-RIB, and the stale mark crosses the routing view so both modes decline the same winners |
| `ai/doors/core.md` | Where it sits | door covering `internal/core/rib/locrib` | "It imports neither `internal/component/` nor" | agrees | The stale mark and its sweeps name a source id and add no upward import |
| `ai/doors/plugin-infra.md` | Who depends on it from outside | door covering `pkg/plugin/rpc` | "A field or method name in `rpc` is wire, not Go" | agrees | `stale` is one added optional field; no existing tag is renamed |
| `ai/doors/forwarding.md` | Boundaries | door covering `internal/component/sysrib` | "Protocols never write the kernel." | agrees | The retained route is a Loc-RIB candidate; `sysrib` and `fib-kernel` stay the only path to the kernel |
| `ai/doors/config-yang.md` | Where it sits | door covering `internal/component/config` | "It holds zero BGP imports" | agrees | The storage owner stores opaque bytes and learns nothing of BGP |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-11-22 | "use symmetric `short-lived` and `long-lived` containers inside `graceful-restart`" | agrees | Adds no leaf: the restart time is read from the accepted capability, as the marker preparation reads it today |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | Builds no UPDATE |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "A condition-flip rebuild of a direct row" | agrees | Touches no sent receipt and no replay; a stale candidate is never sent to a peer |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "answers a route refresh the way ExaBGP does" | agrees | Changes no route refresh answer |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Touches no ExaBGP answer format |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | Adds no endpoint kind; the pre-tier hook is a field of a compiled registration and runs for no script |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated ExaBGP script skip the RIB" | agrees | A route that skips the RIB is never selected in the Loc-RIB, so it is never recorded or seeded |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64`" | agrees | Touches no UPDATE delivery format |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "An operational command token position after a shared prefix" | agrees | Adds no command |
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
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "checks only the kernel capabilities it actually requires" | agrees | Adds no interop scenario; the two `.ci` tests declare `needs-linux` with `net-admin` and nothing wider |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison" | agrees | Touches no ExaBGP comparison |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4" | agrees | Touches no VPN helper |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support" | agrees | Suppresses no route on flap history: a stale candidate is held by the restart, for one bounded window |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | "runs the first flip immediately, then coalesces bursts behind a per-peer cooldown" | agrees | Changes no re-advertisement |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "is the candidate family toward the peer whose answer changed" | agrees | Changes no re-advertisement unit |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "A peer's link scope is published by the watch fan-out" | agrees | Publishes no link scope |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-11-28 | "A Ze release is named by calendar version with a two-digit year" | agrees | Names no release |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "is resolved by the VPP lifecycle rules" | agrees | Touches no PPPoE or VPP lifecycle; only a test fixture directory is shared |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "When Ze adopts the VPP, retained owners are read back by exact identity" | agrees | Touches no VPP adoption |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "Adoption happens only inside the single VPP loss timer: a reconnect" | agrees | Touches no VPP loss timer |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "resolves on the VPP lifecycle's two recovery forms" | agrees | Touches no VPP recovery |
| `docs/architecture/appliance/self-update.md` | Design decisions | decision of 2026-11-28 | "The automatic update is for Linux only." | agrees | Updates nothing |
| `docs/contributing/running-commands.md` | Design decisions | decision of 2026-12-07 | "keeps its temp dirs in one directory on the drive that holds the per-user cache" | agrees | The fixture sets no Go temp directory |
| `docs/contributing/running-commands.md` | Design decisions | decision of 2026-12-07 | "is 90 minutes. It replaces owner decision D-3's three hours" | agrees | Touches no cache trim |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- **Planned stop:** `request restart`, `request reboot` or an accepted full-store restore reaches `acceptStop` (`internal/component/plugin/server/daemon_restart.go`), which runs the restart preparation before it accepts the stop.
- **Start:** the plugin server's startup, before the first plugin phase is started.
- **During deferral:** IGP and static routes entering the Loc-RIB, and `sysrib` following its selection locally or over the routing view.
- **Release:** `bgp-rib` releasing a family, on End-of-RIB or on `Selection_Deferral_Timer` expiry.

### Transformation Path
1. **Record at a planned stop.** BGP's preparation is called as today with the accepted capabilities, the store and the recovery identity. It reads the running configuration from the reactor BGP built. When the restart time is above zero (`grmarker.RestartWindow`; at zero `prepareGRMarker` arms no marker and writes nothing, as today) and `ForwardingStatePreserved` holds for that configuration, it walks the daemon's Loc-RIB and encodes every prefix whose selected path is a BGP path that is not itself stale: family, prefix, the distance inputs (eBGP or iBGP, distance override), metric, and the forwarding fields of the path and of its equal-cost members. The encoding opens with a format version and the kernel boot identity. It is written whether or not any prefix qualifies: a Loc-RIB with no BGP best gives a record of the header alone, so the next start can still learn that this stop preserved forwarding on this kernel boot. When the boot identity cannot be read, no record is written and the failure is reported under `doctor-bgp-gr-marker`, as a write failure is. BGP passes the encoding to the storage owner with the marker expiry.
2. **Publication by the storage owner.** The owner writes the bytes to a private staging file beside `database.lock`, syncs it, renames it to the retained-routes name and syncs the directory. Only then does it publish the marker record, as today, with the file's digest and length added. A record whose digest field is zero names no file. When the write of the file fails, the owner publishes the marker with a zero digest and returns the failure beside success of the marker; BGP reports it under `doctor-bgp-gr-marker` and the restart proceeds. When the marker publication fails, the stop is refused as today and the file, which no record names, is inert and removed at the next reservation, preparation or consumption. The in-memory store keeps the bytes in memory with its marker.
3. **Restore.** `replaceRestartTree` rebinds the record of an accepted restore to the new tree. The record keeps its digest and length, so the retained routes follow the marker; every path that discards the marker pair also removes the retained-routes file.
4. **Consumption before the first tier.** The plugin server calls `Registration.BeforeStart` of each registration in the selected startup set, in plugin-name order, before it starts the first plugin phase, with the lowered configuration of this start, the live store and the event bus, and registers the stop function each returns. BGP's hook consumes the marker. The storage owner publishes the cold record first, as today, then returns the expiry and, when the expiry is unexpired and the record names a file whose length and digest match, its bytes; it removes the file in every case. BGP's hook then decides the record-valid fact: true only when bytes came back, decode whole and carry a boot identity equal to the running kernel's, and false for every other case (no grant, an expired grant, a record that named no file, a length or digest mismatch, a truncated or altered encoding, another boot, a boot identity that cannot be read). The decision runs whenever bytes come back, before and independent of the seeding conditions of step 5, so `bgp update-delay max-delay` never changes it. BGP keeps the expiry and the fact for the reactor it builds later, which takes both in place of consuming the marker itself. In this spec the reactor stores the fact beside the grant and its Forwarding State input keeps today's rule; the parent's AC-11 makes that input the fact AND `ForwardingStatePreserved`.
5. **Seeding.** BGP seeds when all of these hold: the record-valid fact is true, `ForwardingStatePreserved` holds for this start's configuration, `bgp update-delay max-delay` is above zero, and the record holds at least one route. It inserts each path into the Loc-RIB as a stale candidate of source `bgp`. The Loc-RIB resolves its distance and applies import policy as for any insert. A reason not to seed is logged; a damaged record is also reported under `doctor-bgp-gr-marker`. When it seeded at least one path, the hook then subscribes to the two completion events and arms a timer of `max-delay` plus 30 seconds; a start that seeded nothing subscribes to nothing and arms no timer. Its stop function cancels the timer, unsubscribes, and removes the remaining stale candidates.
6. **Selection while deferred.** `selectBest` is unchanged and does not read the stale mark. For a prefix whose stale candidate wins, an arriving worse route is stored as a losing candidate and the Loc-RIB dispatches no change. `sysrib` carries the mark from the Loc-RIB path, or from `RouteViewPath.stale` when forked, into its `protocolRoute`. A stale winner for a prefix Ze has not programmed is recorded as best with no install, no next-hop tracking, no cascade and no permission-sweep install, as an `osInstalled` winner is. A stale winner for a prefix Ze has programmed in this run (a better route won it and then left) is programmed from the stale path's fields with an Update, so the prefix is not left without a route. A change from a stale winner to a fresh one is never a no-op: `sysrib` emits the Add that refreshes the kernel route even when every forwarding field is equal.
7. **Release.** `evaluateReleasesLocked` and `releaseAll` return every family they release, dirty or not. For each, `bgp-rib` runs `reselectDeferredFamily` when the family is dirty, which publishes its best changes before it returns, and then emits the per-family completion event. A fresh BGP insert replaces the stale path of the same `(source, instance)` key; `Equal` compares the mark, so the Loc-RIB dispatches the change. The daemon's subscriber removes the family's remaining stale candidates on the per-family event and all of them on `SelectionComplete`, after which it cancels the timer and unsubscribes. A prefix with a waiting candidate is promoted and programmed; a prefix with none is removed from the Loc-RIB, `sysrib` sends no Withdraw for an entry it never programmed, and `fib-kernel` sweeps the kernel route on `SelectionComplete`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| BGP ↔ storage owner | `RestartMarkerStorage` prepare and consume, carrying opaque bytes | No |
| Plugin server ↔ `ze_bgp`-gated BGP | `Registration.BeforeStart`; the existing `GRMarkerHooks` seam, unchanged | No |
| BGP start hook ↔ reactor | The consumed grant and the record-valid fact, kept in process by the hook and taken by the reactor when BGP builds it in the second tier; no plugin boundary is crossed | No |
| `bgp-rib` (internal or forked) ↔ daemon | EventBus per-family and final completion events; the existing `route-install` RPC for fresh paths | No |
| Daemon Loc-RIB ↔ `sysrib` (internal or forked) | `locrib.Path` directly, or `RouteViewPath.stale` over the `route-view` read | No |

### Changed-Wire Census

**Search evidence:** searched `pkg/plugin/rpc`, `internal/component/sysrib`, `internal/core/bgp/ribevents`, `internal/component/bgp/plugins/rib`, `internal/plugins/fib/kernel` and `internal/component/config/storage` for `RouteViewPath`, `routeViewCopyEntry`, `projectionPath`, `EventSelectionComplete`, `SelectionComplete.Subscribe`, `restartMarkerRecord` and `ConsumeRestartMarker`, and the whole tree for `.OnChange(` and for `RestartMarkerFor`. Positive controls: `RouteViewPath.SRv6SID` is written in `routeViewCopyEntry` and read in `projectionPath`; `SelectionComplete` is emitted in `emitSelectionComplete` and subscribed in `waitAndSweepStale`; the marker record is written by `publishRestartFile` and read by `readRestartRecord`. No shell, Python or embedded script reads any of the three. Three wires change.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `route-view` read, `RouteViewPath.stale` | writer | `internal/component/sysrib/route_view_path.go` `routeViewCopyEntry` | Builds every wire path from the Loc-RIB best | Change: optional boolean, omitted when false, so every other entry is byte-identical |
| `route-view` read, `RouteViewPath.stale` | reader | `internal/component/sysrib/projection_path.go` `projectionPath` | The only decoder of a wire path into a `locrib.Path` | Change: reads the field; a third-party reader that ignores an unknown field sees an ordinary BGP path |
| EventBus `bgp-rib` per-family completion | writer | `internal/component/bgp/plugins/rib/selection_deferral.go`, beside `emitSelectionComplete`; declared in `ribBusSends` | Both release paths end in `runReleasedFamilies` | Change: new event carrying the family; `selection-deferred` and `selection-complete` are unchanged |
| EventBus `bgp-rib` per-family completion | reader | BGP's `BeforeStart` hook, declared in `bgpBusReceives` | No reader exists today; `fib-kernel` reads only `SelectionComplete` and is unchanged | Change: one new reader in the daemon |
| Restart marker record and retained-routes file | writer | `internal/component/config/storage/restart_record.go` `publishRestartFile`, `restartMarkerRecord.encode`; callers `prepareGRMarker` and the fixtures `internal/test/fixture/plugin_shell_extra_3.go`, `internal/test/fixture/ldp_label_ownership_linux.go` | The record's bytes after the recovery identity are unused today | Change: digest and length in that unused space; a record written before this change, and a caller that arms a marker with no routes, name no file |
| Restart marker record and retained-routes file | reader | `internal/component/config/storage/restart_record.go` `readRestartRecord`; `internal/component/config/storage/restart_marker.go` `ConsumeRestartMarker`; `internal/component/config/storage/restart_recovery.go` `replaceRestartTree`, `discardRestartFiles` | The only readers and removers of the pair | Change: consume returns the bytes; rebind keeps the fields; discard removes the file |

Loc-RIB change subscribers other than `sysrib` (the AIGP, forward-observer and forward-tracker subscribers of `bgp-rib`, the reactor's AIGP re-advertisement and OSPF's default-route watch) read no new field. They are preserved: a stale best is a BGP best to them, as the route was before the restart (A-4).

### Integration Points
- `RestartMarkerStorage` prepare and consume gain the retained-routes bytes; every caller is updated, the two test fixtures included.
- `Registration.BeforeStart`, called by the plugin server before the first phase.
- The reactor takes the consumed grant and the record-valid fact from BGP's start hook in place of `readGRMarker`; the parent's AC-11 reads the fact (its Integration Points, D11).
- `locrib.Path` stale mark, the stale insert and the two sweeps.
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

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | An IGP or `sysrib` starts before the stale candidates are seeded and replaces a retained route | `TestBeforeStartRunsBeforeFirstPhase` | Seeding runs before the first plugin phase is started |
| R-2 | `bgp-rib` fails, is absent or completes before the subscription exists, and stale candidates block IGP routes | `TestRetainedStaleSweepOnEventsAndTimer` | The subscription exists before any plugin starts; the timer and the hook's stop function remove what is left |
| R-3 | The kernel booted again between stop and start and holds none of the recorded routes, so a stale winner would keep a prefix unprogrammed | `TestRetainedRoutesCodecAndBootIdentity` | The record carries the boot identity; another boot seeds nothing |
| R-4 | A backup, a copied database or a separately restored backup carries the routes to another router or another tree | `TestRestartRoutesFollowMarker` | The file is outside the database and is returned only with a grant of this tree |
| R-5 | A better route wins a stale prefix during deferral and leaves before release, or a fresh BGP path equals the stale one field for field | `TestSysRIBDeferralRetainsBGPWinnerOverIGP_LocalAndForked` | A stale winner over a programmed prefix is programmed; stale to fresh is never a no-op |
| R-6 | The record cannot be written (disk full) at a planned restart | `TestPrepareWritesRetainedRoutes`, write-failure case | The marker is still published, the failure is reported, and the next start behaves as today |
| R-7 | A full table makes the record large and slow to write inside the preparation | Time of the preparation in the `.ci` | The encoding is binary and streamed to the staging file; the request's own context bounds it, and a preparation that exceeds it publishes the marker without the routes |
| R-8 | On release, `fib-kernel`'s own sweep and the promoted IGP install race for a prefix BGP did not re-learn | The `.ci` reads the final kernel route | Both orders end with the IGP route installed; the per-family event promotes before `SelectionComplete` in the usual case |
| R-9 | The record-valid fact is decided only when seeding would run, so a start with `max-delay` unset or `flush-on-stop` true hands the reactor false for a valid record | `TestStartHookHandsRecordValidFact`, `max-delay` unset case | The fact is decided in step 4, before and apart from the seeding conditions of step 5 |
| R-10 | A stop whose Loc-RIB holds no BGP best (no peer up yet, every route withdrawn) writes no record, so the next start can never hand the reactor a valid record after it | `TestPrepareWritesRecordWithNoRoutes` | The record is written whether or not a prefix qualifies; a record of the header alone is valid |
| R-11 | Between stop and start, on the same kernel boot, a third party removes Ze's protocol-250 routes, and the record still reads valid | None in this spec: the record proves what the stop left and on which boot, not what happened to the table since | The fact states exactly that, and the parent's AC-11 decides the Forwarding State bit from it; `fib-kernel`'s `startupSweep` still sweeps what nothing refreshes |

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
| AC-1 | The previous run selected an eBGP route for prefix P and left it in the kernel; `ze` came back from `request restart` with `flush-on-stop` false and `max-delay` set; an OSPF route for P, ranked behind eBGP, enters the Loc-RIB before P's family is released | The Loc-RIB's best for P is the stale eBGP candidate and the OSPF route is a losing candidate; the routing view entry for P carries `stale`; `sysrib`, internal and forked, emits no FIB change for P; the kernel holds the previous run's route for P, same next hop and priority, for the whole window | The OSPF candidate stays stored, ready for promotion. Prefixes with no stale candidate are untouched |
| AC-2 | The same restart; P's family is released: (a) BGP re-learns P, with the same or another next hop; (b) BGP does not re-learn P, including a family for which the peer sent only End-of-RIB while another family is still deferred | (a) the fresh path replaces the stale one, `sysrib` emits an Add or Update, and `fib-kernel` refreshes P so the final sweep keeps it. (b) the per-family event removes the stale candidate at once, the OSPF route is promoted and installed, and the BGP route is gone from the kernel | A prefix with neither a re-learned BGP path nor another candidate leaves the Loc-RIB, and `fib-kernel` removes its kernel route on `SelectionComplete` |
| AC-3 | The same restart; prefix Q has no retained BGP route; prefix R has one, and a static route for R ranked ahead of eBGP arrives | Q and R are selected and installed in the kernel at once, during deferral | R's stale candidate stays a losing candidate until release removes it |
| AC-4 | After seeding, `bgp-rib` never emits `SelectionComplete`; or it completes before BGP itself has started | An early completion removes the stale candidates at once. With no completion, the timer removes them `max-delay` plus 30 seconds after the hook ran and the waiting routes are installed | Routes inserted by live protocols are untouched |
| AC-5 | A stop that owes no record: `flush-on-stop` true in the running configuration, including after a reload changed it; a restart time of zero; `SIGTERM` or `request shutdown`. A start that must not seed: `max-delay` unset, `flush-on-stop` true, an expired grant, a truncated or altered record | No record is written by such a stop, and one left by an earlier stop is not reused. Such a start seeds nothing, removes the record, and installs IGP and BGP routes as a cold start does. A damaged record is reported under `doctor-bgp-gr-marker` with its fix, and `ze` starts. A start that seeds nothing still hands the reactor its record-valid fact (AC-9) | Non-BGP routes and the ordinary BGP start are unchanged. After `SIGTERM` the peers were told the session ended, so the start is not a Restarting Speaker's and today's behavior is the correct one |
| AC-6 | AC-1 to AC-3 with `bgp-rib` and `sysrib` each internal and forked | The Loc-RIB selection, the absence of FIB writes during deferral and the state after release are the same in every placement; `TestRFC4724RestartingSpeakerForwardingState` is unedited and green | The routing view's snapshot, delta and reset guarantees are unchanged |
| AC-7 | The retained routes of router A: its database is backed up, copied, inspected, or restored on router B or into another database directory; A is started twice; A's kernel boots again between stop and start | Only A's first start after the planned restart, on the same kernel boot and database tree, seeds stale candidates. B seeds none. A's second start seeds none. After a kernel boot A seeds none, while the marker still sets the Restart State bit | The marker's own grant is unchanged in each case |
| AC-8 | (a) A full-store restore is accepted with its restart, on a router that preserves forwarding state. (b) A restore is rejected. (c) The retained-routes file cannot be written at `request restart` | (a) the routes follow the marker to the restored tree and are seeded at the next start. (b) no retained-routes file remains. (c) the restart is accepted with its marker, the failure is reported under `doctor-bgp-gr-marker`, and the next start seeds nothing | In (c) the retained BGP routes can be displaced during deferral, as today: RFC 4724 asks for retention "if possible", and refusing the restart would undo the marker's reservation for a full disk |
| AC-9 | The start after a planned restart, on a store fake with an injected kernel boot identity: (a) a valid record of the same boot, with `bgp update-delay max-delay` set; (b) the same with `max-delay` unset; (c) the same with `flush-on-stop` true in this start's configuration; (d) a record of another boot; (e) a truncated, altered or length-mismatched record; (f) a marker with no record (the stop flushed, or the write failed); (g) an expired grant; (h) no marker | The reactor BGP builds holds the consumed grant and the record-valid fact the hook decided: true in (a), (b) and (c), false in (d) to (g); in (h) it holds no grant and the fact is false. Only (a) seeds stale candidates. In every case the reactor's Forwarding State input is today's `ForwardingStatePreserved` over this start's configuration | The Restart State bit follows the grant as today. The parent's AC-11 makes the Forwarding State input the fact AND `ForwardingStatePreserved`; until it lands, the fact is stored and read by no bit, so no advertised bit changes in this spec |
| AC-10 | `request restart` with GR, `flush-on-stop` false and the Loc-RIB holding no BGP best (no GR peer has come up, or every BGP route was withdrawn) | The storage owner holds a retained-routes file the marker record names, holding the format version and the boot identity and no route; the next start on the same boot hands the reactor a true record-valid fact, seeds no stale candidate, subscribes to no completion event and arms no timer, and installs IGP and static routes at once | The ordinary BGP start and every non-BGP route are unchanged: with nothing seeded, the start selects as a cold start does |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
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
| `TestPrepareWritesRetainedRoutes` (`internal/component/bgp/config`) | AC-5, AC-8: records the selected BGP paths when the running configuration preserves forwarding; writes none for `flush-on-stop` true, also after a reload set it, or a zero restart time; a storage write failure leaves the marker prepared and raises the report | new |
| `TestStartHookHandsRecordValidFact` (`internal/component/bgp/config`) | AC-9: cases (a) to (h) drive the hook with a store fake and an injected boot identity, then build the reactor and read the grant and the fact it holds; only (a) seeds; the Forwarding State input equals `ForwardingStatePreserved` of the start's configuration in every case | new |
| `TestPrepareWritesRecordWithNoRoutes` (`internal/component/bgp/config`) | AC-10: preparation over a Loc-RIB with no BGP best writes a header-only record the marker names; consuming it on the same boot gives a true fact, no stale candidate, no subscription and no timer | new |
| `TestBeforeStartRunsBeforeFirstPhase` (`internal/component/plugin/server`) | AC-4: the hook of a selected registration runs before any plugin process is started, an unselected one's does not, and its stop function runs at server stop | new |
| `TestRetainedStaleSweepOnEventsAndTimer` (`internal/component/bgp/config`) | AC-4: the per-family event sweeps one family, the final event sweeps all and cancels the timer, and the timer sweeps when neither arrives | new |
| `TestSelectionDeferralEmitsFamilyCompleteBeforeAllComplete` (`internal/component/bgp/plugins/rib`) | AC-2: a dirty family's event follows its reselection; a route-less family's event is emitted on its End-of-RIB while another family is deferred; the timer path emits one per family | new |
| `TestSysRIBDeferralRetainsBGPWinnerOverIGP_LocalAndForked` (`internal/component/sysrib`) | AC-1, AC-2, AC-3, AC-6: in both modes an unprogrammed stale winner emits nothing and is not tracked, cascaded or installed by the permission sweep; Q and R are installed; stale to fresh emits an Add with equal fields; a stale winner over a programmed prefix emits an Update | new |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Retained-routes length in the marker record | 0 (no file) or the exact file length | the file's length | a file shorter than the record says: none returned, file removed | a file longer than the record says: none returned, file removed |
| `bgp update-delay max-delay` | `0..3600` seconds, existing parser | `3600`; `0` seeds nothing | refused by the existing parser | refused by the existing parser |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `gr-restart-keeps-bgp-route-over-igp` | `test/plugin/gr-restart-keeps-bgp-route-over-igp.ci` | Linux, in QEMU, with network namespaces: `ze` with `fib kernel`, GR and `max-delay` learns P, R and S from a GR peer, is restarted with `request restart`, and meets an OSPF route for P and Q and a static route for R ranked ahead of eBGP before the peer's End-of-RIB. Reads the kernel table: P keeps its BGP route, Q and R are installed at once, no UPDATE for P, R or S leaves before End-of-RIB; then the peer re-announces R only: P moves to OSPF, S is removed. Red before the fix on P | new |
| `gr-restart-keeps-bgp-route-over-igp-forked` | `test/plugin/gr-restart-keeps-bgp-route-over-igp-forked.ci` | The same scenario with `bgp-rib` and `sysrib` forked | new |

Both follow `test/ldp/restart-keeps-bgp-route-at-push-slot.ci`: one `.ci` line driving a registered fixture, `option=needs-linux:caps=net-admin`, `option=storage:value=disk`. Unlike that fixture they restart through the real `request restart`, so the record is written by the path under test.

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| N-A | - | - | D7 changes no byte on a BGP session: it is the Restarting Speaker's local forwarding plane, proven against the Linux kernel in QEMU as `ai/doors/forwarding.md` requires. The parent spec owns the GR interop scenarios | N-A |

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

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | Uses the existing `bgp update-delay max-delay` and `fib kernel flush-on-stop` leaves |
| YANG validation constraints | N-A | No new leaf |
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
| 2 | Config syntax changed? | No | None |
| 3 | CLI command added/changed? | No | None |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/process-protocol.md`: `RouteViewPath.stale` and the per-family completion event |
| 5 | Plugin added/changed? | No | No new plugin |
| 6 | Has a user guide page? | Yes | `docs/guide/graceful-restart.md`: forwarding retention during deferral, and when it does not apply |
| 7 | Wire format changed? | No | No BGP wire change |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md`, as row 4 |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc4724.md`: the new tests tagged on `RFC4724-4.1-1`, with their discrimination records |
| 10 | Test infrastructure changed? | No | Uses the existing fixture and QEMU `.ci` runner |
| 11 | Affects daemon comparison? | No | None |
| 12 | Internal architecture changed? | Yes | `docs/architecture/storage-backends.md` ("BGP graceful-restart permission"), `docs/architecture/rib/unified-locrib.md`, `docs/architecture/hub-architecture.md` (the pre-tier hook beside the boot effect), `docs/architecture/plugin/plugin-relationships.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | The per-family completion event in `ribevents`, the `bgp-rib` sends and the `bgp` receives; `Registration.BeforeStart` |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Each phase updates the anchors of the pages in rows 4 and 12 that name a file it changes |
| 17 | Existing docs show config/CLI/API examples for this area? | No | No syntax change |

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
   - After: the kernel route keeps the BGP next hop throughout. `show rib candidates prefix 198.51.100.0/24` lists the BGP path `selected` and the OSPF path standing by.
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
   - After: a record holding no route is written beside the marker. The next start seeds nothing and selects as a cold start does, and hands the reactor a valid record, which the parent's AC-11 reads for the Forwarding State bit.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| A store key holding the retained routes | The restorable key space is copied by a backup, so a restore would seed another router: what the marker decision of 2026-12-01 forbids for the marker |
| A record written on every clean stop, `SIGTERM` included | A stop with no marker is not a Restarting Speaker's: peers were told the session ended. It also needs a second writer, a drain handler and a once-per-stop latch beside the marker's lifecycle |
| Refusing the restart when the retained routes cannot be written | The marker is reserved in advance so a restart works on a full disk; RFC 4724 asks for retention "if possible" |
| Telling a host reboot from a restart by the command that stopped the daemon | It misses a kernel that boots again after `request restart`; the boot identity covers both |
| Passing the running configuration through the hub's preparation seam | BGP's own reactor already holds the running map a reload replaces, so the hub and `config/infra` stay unchanged |
| Reading ownership of the kernel's leftover routes from `rtm_protocol` or the metric | Ze writes every route as protocol 250, and the metric is the protocol's own, so the kernel cannot say which route was BGP's or at which distance |
| Holding every IGP install during deferral | Breaks AC-3 and moves cross-protocol selection out of the Loc-RIB |
| Seeding inside BGP's own start, or in a boot effect | BGP starts beside the IGPs and after `bgp-rib`; a boot effect runs after the plugin server started |
| Ordering `ospf`, `isis`, `rib` and `bgp-rib` after `bgp` | Every present and future route producer would need the edge |

### Documents departed from

none

### Choices for Thomas

none

## Implementation Steps

1. **Phase: wiring.** `Registration.BeforeStart` and its call before the first plugin phase; the stale mark on `Path` and `RouteViewPath`; the per-family event and its two bus declarations. Tests first: `TestBeforeStartRunsBeforeFirstPhase`, and the functional test written and red on P.
2. **Phase: Loc-RIB.** The stale insert and the sweeps. Tests: the three `TestLocRIB...`. Page: `docs/architecture/rib/unified-locrib.md`.
3. **Phase: storage.** The record names the file; prepare, consume, rebind, discard. Test: `TestRestartRoutesFollowMarker`. Page: `docs/architecture/storage-backends.md`.
4. **Phase: BGP stop and start.** The encoding with the boot identity; preparation; the pre-tier hook consuming, seeding, subscribing and arming the timer; the reactor taking the consumed grant and the record-valid fact. Tests: `TestRetainedRoutesCodecAndBootIdentity`, `TestPrepareWritesRetainedRoutes`, `TestPrepareWritesRecordWithNoRoutes`, `TestStartHookHandsRecordValidFact`, `TestRetainedStaleSweepOnEventsAndTimer`. Pages: `docs/architecture/hub-architecture.md`, `docs/architecture/plugin/plugin-relationships.md`.
5. **Phase: release.** `bgp-rib` reports every released family and emits the event. Test: `TestSelectionDeferralEmitsFamilyCompleteBeforeAllComplete`. Page: `docs/architecture/api/process-protocol.md`.
6. **Phase: `sysrib`.** The mark in `protocolRoute`; the declined stale winner at the five sites; stale to fresh as a change. Test: `TestSysRIBDeferralRetainsBGPWinnerOverIGP_LocalAndForked`.
7. **Phase: proof.** The two `.ci` tests green in QEMU, the `RFC4724-4.1-1` tags and their discrimination records, `docs/guide/graceful-restart.md`, and the journal row marked fixed in the closing commit.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | AC-1 to AC-10 each proven; AC-1 to AC-3 read from the kernel table |
| Feature completeness | Internal and forked `bgp-rib` and `sysrib` |
| Correctness | No store key holds the routes; the file is returned once, only with a grant of this tree; another boot seeds nothing; the hook runs before the first phase; `Reselect` keeps the mark; a route-less family emits its event; the timer and the stop function remove what is left |
| Data flow | No read of `ribevents.ActiveSelectionDeferral` in the sweep; the Loc-RIB, storage, `plugin/registry` and `plugin/server` import nothing from BGP |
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

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The retained routes are a private file the marker record names, written and consumed with the marker | A store key; a second record with its own lifecycle | The marker decision of 2026-12-01 (`docs/architecture/storage-backends.md`): a backup never arms another router. One record gives one owner, one tree binding and one consumption |
| A record only for a stop that arms a marker | Every clean stop | RFC 4724 Section 4.1 binds a Restarting Speaker; without the marker the next OPEN carries no Restart State bit and the peers have dropped the routes |
| A failed write of the routes does not refuse the restart | Refuse, as for the marker | The marker is reserved so a restart works on a full disk; the RFC says "if possible"; the failure is reported |
| The record is bound to the kernel boot | A flag from the reboot command | The kernel's table is what the record describes; any boot empties it |
| Seeding before the first plugin tier through a generic registration hook | BGP's own start; a boot effect; tier edges | It is the only point before every route producer and before `bgp-rib` can complete; a registration field keeps the plugin server free of BGP |
| An unprogrammed stale winner is recorded and not programmed | Emit an Add for it | The RFC forbids updating forwarding state before selection, and an Add would mark the kernel route refreshed in `fib-kernel` before BGP chose it |
| Per-family and final completion on the bus, with a timer | The process-local deferral value | A forked `bgp-rib` cannot set it; the timer bounds a `bgp-rib` that never completes |

## Known Limitations

- A daemon that is killed, or stopped by `SIGTERM` or `request shutdown`, writes no record: it arms no marker either, and the next start is cold. RFC 4724 Section 4.1 asks for retention "if possible".
- After a kernel boot the marker still sets the Restart State bit while no route is retained. The Forwarding State bit is the parent spec's AC-11 (D11): it is set only when this spec's record came back valid for this start (returned with an unexpired grant, decoded whole, boot identity equal to the running kernel's) and this start's configuration preserves forwarding state. This spec delivers the two inputs that AC-11 reads, the record-valid fact (AC-9) and a record at every forwarding-preserving stop that arms a marker (AC-10); until AC-11 lands, the bit keeps today's rule, read from this start's configuration alone.

## RFC Documentation (Scope: protocol)

The enforcing code quotes RFC 4724 Section 4.1 above the stale insert and the
sweeps, the preparation and the seeding, the release that emits the per-family
event, and each site where `sysrib` declines a stale winner.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4724 Section 4.1 (`RFC4724-4.1-1`, `RFC4724-4.1-3`, `RFC4724-4.1-6`) | With graceful restart enabled, `fib kernel` at its default `flush-on-stop` false and `bgp update-delay max-delay` set, a planned restart keeps the BGP routes of the Loc-RIB in the kernel against worse-ranked routes through deferral, and refreshes or removes them once selection has run | `flush-on-stop true` retains nothing; `max-delay` unset defers nothing and seeds nothing; `rib { distance }` ranking another protocol ahead of BGP installs that route during deferral | `test/plugin/gr-restart-keeps-bgp-route-over-igp.ci`, `TestLocRIBStaleCandidateCompetesAndIsSwept`, `TestSysRIBDeferralRetainsBGPWinnerOverIGP_LocalAndForked` | `TestPrepareWritesRetainedRoutes`, prefix R of the `.ci` |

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
- [ ] AC-1..AC-10 all demonstrated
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
