# Spec: bgp-graceful-restart-flowspec-rules

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P1 |
| Subsystem | forwarding |
| Release reason | FlowSpec filters are a feature of the first release. A planned restart of Ze removes them until BGP has selected the FlowSpec family again, so an attack that they drop passes meanwhile. That breaks RFC 4724 Section 4.1 |
| RFC gaps | RFC4724-4.1-1 |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-31 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Split on 2026-12-31 out of `spec-bgp-graceful-restart-rfc-defects` ("the parent").

**Who meets it.** An operator whose router drops an attack by FlowSpec rules, at
`ze request restart`. The attack passes until the rules are back.

**What happens today.**

1. Ze stops. `firewall { flush-on-shutdown }` is true by default, so the firewall engine
   removes every firewall table of Ze, the FlowSpec table `ze_flowspec` included.
2. Ze starts again. Before it asks for any rule, the FlowSpec bridge removes the FlowSpec
   table that the last run left. It does so at each start, also after a crash and with
   `flush-on-shutdown false`.
3. While the selection of a FlowSpec family is deferred, `bgp-rib` publishes no rule of it.
   The deferral ends when the peers have sent their End-of-RIB, or at its limit, which is 120
   seconds by default.
4. BGP selects the family, and the bridge installs the rules again.

The FIB writer changes nothing here: the kernel FIB and the VPP FIB write routes, and the
rules are in the firewall.

**The requirement.** RFC 4724 Section 4.1: "When the Restarting Speaker restarts, it MUST
retain, if possible, the forwarding state for the BGP routes in the Loc-RIB". A FlowSpec rule
is a BGP route, and its filter is the forwarding state of that route. The kernel keeps an
nftables table while Ze is down, so for the kernel firewall it is possible.

**The bit alone.** The Forwarding State bit of the FlowSpec families is clear today, so Ze
tells its peers nothing false (the parent, D11 and D16). A clear bit breaks no requirement.
The lost filters do.

**The goal.** The filters stay enforced over a planned restart until BGP has selected the
family again. A rule that nobody announced again then goes.

**What stays of `RFC4724-4.1-1`.** Its row in `standards/rfc/short/rfc4724.md` names more
cases than the FlowSpec rules at a planned restart, such as a start after a crash or SIGTERM.
This spec does not change them. The row stays partial while they stand, so the closure of this
spec needs another open spec that names the id.
`plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-vpp-forwarding-state.md` is one.

**Contracts**

| Contract | Source |
|----------|--------|
| After a planned restart, a rule that was enforced at the stop stays enforced, with no gap, until BGP has selected its family | RFC 4724 Section 4.1 (`RFC4724-4.1-1`) |
| When BGP has selected the family, a rule that nobody announced again goes. A rule that was announced again with another action has the new action alone | RFC 4724 Section 4.1: "any previously marked stale information MUST be removed". For the action: `handleSelected`, `internal/plugins/flowspec-firewall/selected.go` |
| A kept rule is never enforced longer than the bound of the stale routes, also when BGP never reports a selection | The parent. For routes: `docs/guide/graceful-restart.md`, "The Routes Ze Keeps While It Restarts" |
| The bit is set for a FlowSpec family only when Ze checked in the firewall that the rules of the family survived. A question that the firewall does not answer leaves it clear | RFC 4724 Section 4.1: "only if the forwarding state has indeed been preserved". The parent, "The rule for F" |
| BGP names no firewall plugin, and the firewall engine names no FlowSpec plugin. The owner of the rules answers through its registration | `ai/doors/system.md`, "The core knows nothing, and everything registers" |

**Open questions reconciled against HEAD on 2026-12-31**

1. *Per-family selection boundary:* `selectionDeferral.settle` (`internal/component/bgp/plugins/rib/selection_deferral.go`) runs `onRelease` (`reselectDeferredFamily`) and synchronous `reconcileFlowSpecs` -> `drainFlowSpecEvents` (delivering every `ribevents.FlowSpecChanged` event) strictly BEFORE `onSettled` (`selectionCompletion.familyReleased` -> `ribevents.FamilySelectionComplete` and `ribevents.SelectionComplete`). `flowspec-firewall` currently subscribes only to `FlowSpecChanged`; subscribing to `FamilySelectionComplete`, `SelectionComplete`, and the `DeferralBound` deadline lets it stage incoming selected rules per family and atomically swap a family's kept stale rules only once that family completes (zero flash when the first selected rule arrives).
2. *Single `inet` table `ze_flowspec` vs per-family deferral:* `tableOf` (`internal/plugins/flowspec-firewall/state.go`) builds one `inet` table `ze_flowspec` holding both IPv4 and IPv6 FlowSpec rules. Under C-2(a), seeding `flowspec-firewall`'s `ruleMap` at start with per-family stale entries decoded from the restart record lets one family complete selection, remove its stale entries, and apply its selected entries into the same `ze_flowspec` table while the still-deferred family's stale entries remain enforced undisturbed (and preserves VPP's single-chain `refuseHiddenChains` contract).
3. *Source of kept rules:* `firewallnft.readTables` (`internal/plugins/firewall/nft/readback_linux.go`) reconstructs `Rule.UserData` term names (hashed via SHA-256 `termName`) and does NOT reverse-lower match/action expressions, and VPP ACLs hold flat 5-tuple binary ACEs. Kept rules MUST be recorded at planned stop inside the host-local restart marker beside `database.lock` (per-family canonical NLRI bytes, extended communities, IPv6 extended communities, and a canonical dataplane fingerprint of the enforced `ze_flowspec` state), then verified read-only against the live firewall at startup.
4. *Authorizing unicast route ordering (`RFC 8955` / `RFC 9117`):* `reconcileFlowSpecs` (`internal/component/bgp/plugins/rib/rib_flowspec_validation.go`) validates FlowSpec rules against current unicast/VPN routes in `r.bgpPeers` and skips deferred FlowSpec families. If `ipv4/flow` completes selection before `ipv4/unicast`, a peer rule whose authorizing unicast route has not arrived yet is not yet selected. Under C-4(a), `bgp-rib` keeps RFC 4724 per-family EOR release untouched (`RFC4724-4.1-5`) while `flowspec-firewall` holds a FlowSpec family's kept stale rules until BOTH that FlowSpec family AND its same-AFI authorizing unicast family (`ipv4/unicast` or `ipv6/unicast`) have finished selection (or the `DeferralBound` deadline expires), dropping any stale FlowSpec rule whose authorizing unicast route never returned.
5. *Rate limiters and counters (`expr.Counter` / `expr.Limit`):* `firewallnft` lowers counters to anonymous `&expr.Counter{}` and limiters to anonymous `&expr.Limit{}` inside `ze_flowspec`. While Ze is down and during deferral, `firewallnft.shouldDeleteTable` leaves `ze_flowspec` untouched (because `desired` and `b.applied` do not claim it), so counters and rate limiters run uninterrupted across restart. Once selection settles under C-2(a), seeding/adopting unchanged verified table state lets `prev.Equal(*dt)` in `firewallnft.Apply` skip delete+add when selected rules equal kept rules (preserving continuous counters/limiters); when rules change or are withdrawn, an atomic netlink batch swaps `ze_flowspec` with zero gap (resetting anonymous counters/limiters just like normal updates).
6. *VPP firewall backend:* `firewallvpp.Verify` (`internal/plugins/firewall/vpp/verify.go`) supports flat stateless FlowSpec `Drop`/`Accept` rules (`flowspec-fwd` + `flowspec-in` accepted as identical arriving chains by `refuseHiddenChains` when no conflicting operator arriving chain exists) and refuses `limit-rate` (`-match`/`-action` non-base chains), `continue`, `markDSCP`, `sample`, and `DSCP` match. Child VPP (`StartMethodExec`) stops with Ze and loses all ACLs (`F=0`). Systemd VPP (`ze-vpp@<release>.service`) retains `ze/ze_flowspec/*` ACLs across restart and can be verified read-only via `ACLDump` + `ACLInterfaceListDump` under `SO_PEERPIDFD` + `StartRecord` + `ManifestSHA256`, subject to Choice C-5 (protecting pre-existing `ze/ze_flowspec/*` ACLs from `firewallvpp`'s orphan sweep during Stage 1 startup until `flowspec-firewall` settles).
7. *`flush-on-shutdown` on planned restart:* `Server.acceptStop` (`internal/component/plugin/server/daemon_restart.go`) already distinguishes `stopRestart` / `stopRestore` from `stopShutdown` (`SIGTERM` / `request shutdown`), whereas `firewall.runEngine` only sees connection close and `flushOnStop` flushes all tables whenever `FlushOnShutdownEnabled()` is true. Furthermore `ze-firewall-conf.yang` and `docs/guide/firewall.md` ("Clean-shutdown teardown") state that `flush-on-shutdown` is unrelated to BGP graceful restart. Choice C-1 determines how planned restart skips flushing `ze_flowspec` (and both docs are corrected).
8. *Next start fails or never comes:* Linux `nf_tables` supports element timeouts, not table-level TTLs. If Ze never starts again, `ze_flowspec` stays in the kernel (identical to `fib-kernel` routes or `flush-on-shutdown false`) until Ze starts or the operator runs `nft delete table inet ze_flowspec`. If Ze starts and BGP never completes selection, the `DeferralBound` timer (`120 s` default + `SelectionReleaseMargin`) withdraws all kept stale rules.
9. *Next start omits `flowspec-firewall`:* Mirroring `internal/plugins/policyroute/left.go` (`registry.Registration.BootEffect`), `flowspec-firewall` registers a `BootEffect` (`removeLeftFlowSpecAtStart`) that runs once after startup configuration when `flowspec-firewall` is not loaded, deleting any leftover `ze_flowspec` table (or VPP `ze/ze_flowspec/*` ACLs) and logging/raising a doctor diagnostic if cleanup fails.
10. *Kernel reboot or out-of-band edit:* Kernel `boot_id` (`/proc/sys/kernel/random/boot_id`) rejects stale records after a host reboot (`errOtherBoot`), clearing `F=0` and letting Rule 4 clear any residual state. Recording a canonical SHA-256 fingerprint of non-volatile `ze_flowspec` structure (family, chains with hook/type/priority/policy, ordered rules with `UserData` and matches/actions, excluding live `expr.Counter` byte/packet values and `expr.Limit` token state; or VPP `ACLDump` + `ACLInterfaceListDump` ACLs + `Ze`-tagged interface bindings) detects any external deletion or modification -> `F=0` and Rule 4 replacement.
11. *Rule 4 compatibility (`clearStaleRules` vs planned restart):* `flowspec-firewall` `OnConfigure` skips `clearStaleRules()` ONLY when `BeforeStart` validated a single-consumption planned-restart FlowSpec grant (open restart window, valid `boot_id`, live fingerprint match, matching backend/writers). Any crash, `SIGTERM`, reboot, expired restart window, or tampered table leaves zero grant, so `clearStaleRules()` executes immediately per Rule 4.

**Not in this spec.** The same stop removes the tables of the other owners: `firewall`,
`control-plane-protection` and policy routing. Whether they stay over a planned restart is a
neighboring question.

## Required Reading

### Platform and Subsystem Doors
- [ ] `ai/doors/system.md` - registration, `ze_bgp`/`ze_vpp` compile-out boundaries, and host-local restart marker contract
  → Constraint: Core/shared packages (`plugin/registry`, `firewall`, `retainedroutes`) NEVER import each other across compile-tag gates or name specific plugins (`flowspec-firewall` answers strictly via `registry` / `firewall` interfaces).
- [ ] `internal/component/firewall/README.md` - firewall engine, `ApplyAll`, `FlushAllTables`, `MustReserveTableNames`, and backend boundaries
  → Constraint: `internal/component/firewall` owns backend dispatch, `flushOnStop`, and `LastApplied`; `flowspec-firewall` never imports `nft` or `vpp` dataplane packages directly.
- [ ] `internal/plugins/flowspec-firewall/README.md` - `flowspec-firewall` bridge lifecycle, `clearStaleRules`, `ruleMap`, and replay requests
  → Constraint: `flowspec-firewall` stays `RunsInProcessOnly` and acts only on validated `ribevents.FlowSpecChanged` / selection completion events.
- [ ] `internal/component/bgp/README.md` - `retainedroutes`, `bgp/config`, `bgp/reactor`, and `bgp/plugins/rib`
  → Constraint: Selection deferral (`selectionDeferral`) and FlowSpec authorization (`reconcileFlowSpecs`) stay dataplane-agnostic and behind `plugin/registry` + `ribevents`.
- [ ] `internal/component/plugin/README.md` - `registry`, `server`, `BeforeStart`, and shutdown ordering (`StopByTier`, `acceptStop`)
  → Constraint: Distinguishing planned restart from `SIGTERM` shutdown runs at `server.acceptStop` / plugin stop boundary without adding ad-hoc IPC channels.

### Architecture, Guide, and RFC Docs
- [ ] `docs/architecture/firewall/README.md` - component vs backend split, `ApplyAll` serialization, `Reconcile` queued reasons, and readback
  → Decision: All dataplane table queries and updates execute behind `firewall.Backend` / registered read-only probes bounded by `MaxBackendDeadline`.
- [ ] `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` (Rule 1a, Rule 2b, Rule 3, Rule 4, Facts) - `ze_flowspec` reservation, `FlushAllTables`, crash persistence, and startup stale sweep
  → Constraint: `ze_flowspec` keeps its Rule 2b reservation (`flowspec`), `clearStaleRules()` remains the unconditional Rule 4 fallback whenever no valid planned-restart FlowSpec grant exists, and planned restart vs `SIGTERM` shutdown behavior is settled by C-1.
- [ ] `docs/architecture/firewall/fw-6-firewall-vpp.md` - VPP ACL capabilities/refusals, `refuseHiddenChains`, `LinkHold`, and `acl_plugin` stats
  → Constraint: VPP ACL readback/verification applies only to systemd VPP with matched `SO_PEERPIDFD` + `ManifestSHA256` and cannot fabricate support for FlowSpec rate-limiters, mark, DSCP, or sampling (Choice C-5).
- [ ] `docs/guide/flowspec-protected-router.md` - operator behavior of `flowspec-firewall`, unicast validation requirement, and startup sweep
  → Decision: Document planned-restart rule retention, unicast-plus-FlowSpec deferral interaction, and non-FlowSpec action/restart limits.
- [ ] `docs/guide/firewall.md` ("Clean-shutdown teardown") and `internal/component/firewall/yang/ze-firewall-conf.yang` (`flush-on-shutdown`)
  → Constraint: Update both `docs/guide/firewall.md` and `ze-firewall-conf.yang` description lines that currently state `flush-on-shutdown` is unrelated to graceful restart.
- [ ] `docs/guide/graceful-restart.md` ("The Two Bits Ze Sets at Connection Time", "The Routes Ze Keeps While It Restarts")
  → Decision: Operator documentation explains FlowSpec Forwarding State bit semantics alongside unicast F-bit rules on kernel and VPP firewalls.
- [ ] `docs/architecture/storage-backends.md` ("Design decisions", "Facts") - host-local restart marker beside `database.lock` and `/proc/sys/kernel/random/boot_id`
  → Constraint: FlowSpec restart rules and live firewall fingerprint live inside the private host-local restart store (`RestartMarkerStorage`), never under restorable configuration keys.
- [ ] `docs/architecture/hub-architecture.md` - Stage 1..3 boot order, `BeforeStart`, and `plugin/server` startup/stop hooks
  → Constraint: Pre-plugin `BeforeStart` verification uses read-only probes so `flowspec-firewall` startup knows the exact grant state before Stage 3 emits `ReplayRequest`.
- [ ] `standards/rfc/short/rfc4724.md`, `standards/rfc/full/rfc4724.txt` (Section 4.1), `standards/rfc/short/rfc8955.md` (Sections 5.1, 6, 7), `standards/rfc/short/rfc8538.md`, `standards/rfc/short/rfc9494.md`, `standards/rfc/graph.tsv`
  → Constraint: RFC 4724 Section 4.1 requires retaining FlowSpec forwarding state when possible and forbids setting F=1 for FlowSpec unless kept rules are verified intact in the firewall; RFC 8955 Section 5.1 canonical ordering and Section 6 unicast validation remain enforced once selection finishes; `rfc8538` and `rfc9494` interactions stay consistent.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/firewall/engine.go`, `registry.go` - `runEngine` flushes all owners' tables (`FlushAllTables` -> `flushOnStop(false)`) at every daemon stop when `FlushOnShutdownEnabled()` is true (default `true`), making no distinction between `SIGTERM` (`stopShutdown`) and `ze request restart` (`stopRestart`). `firewallnft` cannot delete an unclaimed `ze_*` table on a subsequent start unless claimed in `desiredNames` or `b.applied`.
- [ ] `internal/component/plugin/server/daemon_restart.go`, `server.go`, `before_start.go`, `startup.go` - `Server.acceptStop` distinguishes `stopShutdown` from `stopRestart` / `stopRestore`, runs `s.restartPreparation` (`prepareGRMarker` -> `recordRunningRoutes`) BEFORE setting `SignalShutdownRequested()`, then stops plugins via `pm.StopByTier(shutdownPluginTiers(pm))` without passing restart intent to `firewall` or recording FlowSpec state.
- [ ] `internal/plugins/flowspec-firewall/engine.go`, `state.go`, `selected.go`, `apply.go`, `register.go`, `register_tables.go` - `runEngine`'s initial `OnConfigure` unconditionally calls `clearStaleRules()` (claiming empty `ze_flowspec` and withdrawing it, wiping any surviving table), then subscribes to `ribevents.FlowSpecChanged` and emits `ReplayRequest`. `handleSelected` calls `applyRules()` on every individual `FlowSpecChanged` event, and `tableOf` combines all rules into one `inet` table `ze_flowspec`. `flowspec-firewall` ignores `FamilySelectionComplete`, `SelectionComplete`, `DeferralBound`, `BootEffect`, and `PreservesForwardingState`.
- [ ] `internal/plugins/firewall/nft/backend_linux.go`, `readback_linux.go`, `lower_linux.go` - `readTables` reads `Rule.UserData` term names (hashed `termName`) and cannot decode match/action bodies; `Apply` skips delete+add if `prev.Equal(*dt)` holds in `b.appliedTables`, and emits anonymous `&expr.Counter{}` and `&expr.Limit{}`.
- [ ] `internal/plugins/firewall/vpp/verify.go`, `reconcile_linux.go`, `classify.go`, `backend_linux.go` - `Verify` accepts flat `Drop`/`Accept` FlowSpec ACLs on `flowspec-fwd` + `flowspec-in` (both arriving chains with identical effective terms) and rejects `limit-rate` (`-match`/`-action`), `continue`, `SetDSCP`, and `Log`; `removeReplaced` deletes any VPP `ze/*` ACL not in the current apply's `newACLIndexes` once `firewall` runs Stage 3 reconciliation.
- [ ] `internal/component/bgp/retainedroutes/record.go`, `start.go`, `wait.go`, `internal/component/bgp/reactor/peer_gr_flags.go` - `recordFamilies` lists only `IPv4Unicast` and `IPv6Unicast`; `ForwardingStateFamilies` is registered only by FIB writers (`fib-kernel`, `fib-vpp`), so `forwardingStateKept` always returns `false` (`"no FIB writer that runs says that it keeps routes of this address family over a restart"`) for `ipv4/flow` and `ipv6/flow`, clearing F=0 in code 64 and code 71 OPENs.
- [ ] `internal/component/bgp/plugins/rib/selection_deferral.go`, `rib_flowspec_validation.go`, `selection_completion.go` - `reselectDeferredFamily` emits all `FlowSpecChanged` events BEFORE `onSettled` emits `FamilySelectionComplete`; `reconcileFlowSpecs` skips any family still deferred and re-validates FlowSpec against current unicast routes on every unicast election or FlowSpec release.

**Behavior to preserve:**
- Rule 4 unconditional wipe (`clearStaleRules()`) after a crash, `SIGTERM`, kernel reboot (`errOtherBoot`), expired restart window, missing restart marker, or tampered dataplane table (`F=0`).
- `flush-on-shutdown` true/false contract for non-GR `SIGTERM` shutdowns and manual `request shutdown`.
- `reconcileFlowSpecs` RFC 8955 / RFC 9117 unicast authorization and `selectionDeferral` per-family EOR deferral (`RFC4724-4.1-5`).
- `ze_flowspec` Rule 2b reservation, half-splitting `settle()` refusal isolation, and non-blocking `QueuedRestore`/`QueuedNotConnected` retry loop.
- Compile-tag isolation when building with `-tags '!ze_vpp'` or `-tags '!ze_bgp'`.

**Behavior to change:**
- Preserve enforced FlowSpec rules across `ze request restart` (`flush-on-shutdown` per C-1, skipped `clearStaleRules()` on verified grant, stale seeding + per-family swap per C-2, VPP protection per C-5).
- Generalize forwarding-state preservation/verification in `plugin/registry` + `retainedroutes` (or a sibling plane/filter preservation hook) so FlowSpec families (`ipv4/flow`, `ipv6/flow`) participate in `record`, `BeforeStart`, `wait`, and `forwardingStateKept` F-bit decisions.
- Register `BootEffect` on `flowspec-firewall` to clear leftover `ze_flowspec` / `ze/ze_flowspec/*` when a new start omits `flowspec-firewall`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Shutdown flush gating | `flushOnStop`, `FlushAllTables`, `internal/component/firewall/engine.go`, `registry.go` | Flushes every owner's table whenever `FlushOnShutdownEnabled()` is true | Extends (per C-1): preserves `ze_flowspec` across `stopRestart` when a planned FlowSpec restart record is active (while flushing normally on `stopShutdown`) |
| Startup FlowSpec stale sweep | `clearStaleRules`, `internal/plugins/flowspec-firewall/engine.go` | Unconditionally claims and deletes `ze_flowspec` on first `OnConfigure` | Extends: runs `clearStaleRules()` normally unless `BeforeStart` verified a planned-restart FlowSpec grant |
| Single `inet ze_flowspec` builder & settler | `ruleMap`, `tableOf`, `settle`, `internal/plugins/flowspec-firewall/` | Combines IPv4 and IPv6 FlowSpec rules sorted by `flowspec.Compare` and applies on every rule | Extends (C-2): seeds per-family stale entries from the verified restart record and holds each family until both FlowSpec and authorizing unicast selection finish (C-4) |
| Restart marker and forwarding check | `PreservesForwardingState`, `HoldsForwardingState`, `retainedroutes.Record`, `BeforeStart`, `wait` | Covers unicast prefix+table routes (`IPv4Unicast`, `IPv6Unicast`) in FIB writers only | Extends: records FlowSpec routes + canonical live firewall fingerprint alongside host `boot_id`, verifies read-only at `BeforeStart`, and drives `forwardingStateKept` F-bit for FlowSpec |
| Selection completion & deferral bound | `selectionDeferral.settle`, `selectionCompletion.familyReleased`, `ribevents.FamilySelectionComplete`, `DeferralBound` | Emits selected changes before `FamilySelectionComplete` and enforces `DefaultMaxDelay` (`120 s`) | Extends consumers (keeps producer unchanged): `flowspec-firewall` subscribes to `FamilySelectionComplete`, `SelectionComplete`, and `DeferralBound` to settle each family cleanly |
| Missing-plugin startup cleanup | `BootEffect`, `internal/plugins/policyroute/left.go` | Removes leftover kernel state when a feature plugin is omitted from config | Reuses pattern: adds a `BootEffect` on `flowspec-firewall` to delete leftover `ze_flowspec` when `flowspec-firewall` is unconfigured |
| VPP firewall ACL reconciliation | `firewallvpp.Verify`, `removeReplaced`, `bindACLs`, `internal/plugins/firewall/vpp/` | Deletes any `ze/*` VPP ACL absent from `newACLIndexes` during startup apply | Extends (C-5): keeps verified `ze/ze_flowspec/*` ACLs bound under `applyPass` / `removeReplaced` during deferral until `flowspec-firewall` completes initial settle |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | covering door (`pkg cmd internal`) | "Always-on code MUST NOT import a gated package." | agrees | `internal/component/firewall` and `internal/component/plugin/registry` stay independent of `ze_bgp` and `ze_vpp`; FlowSpec preservation enters only through registrations and events |
| `ai/doors/system.md` | Shared machinery you use rather than rebuild | covering door (`pkg cmd internal`) | "Use the live database owner's restart-marker operations. Its private record stays beside `database.lock` when configuration or backups are copied" | agrees | FlowSpec restart rules and live firewall fingerprint are stored inside the host-local `RestartMarkerStorage` record |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Rule 3: teardown belongs to the firewall engine, gated by config | `internal/component/firewall` | "A planned restart (`ze request restart`) is an orderly stop too, so it removes the tables, and the next start programs them again." | agrees | Updates both runtime behavior under C-1 and the companion docs/YANG text so `flush-on-shutdown` honors the approved C-1 planned-restart rule explicitly |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Rule 4: an attack-response table is cleared at the next start | `internal/plugins/flowspec-firewall` | "The next engine start runs `clearStaleDropRule` at the beginning of ddos-local's `OnConfigure`, before responder creation and event subscription." | agrees | Preserves `clearStaleRules()` unconditionally whenever no verified planned-restart grant exists (crash, reboot, `SIGTERM`, expired window, or edited table) |
| `docs/architecture/storage-backends.md` | Facts | `internal/component/bgp/retainedroutes` | "Linux exposes `/proc/sys/kernel/random/boot_id`, a read-only random string the running kernel generates once, so a value that differs from a recorded one shows the kernel has booted again since the record was written." | agrees | Host reboot detection rejects the FlowSpec restart record as `errOtherBoot` and triggers Rule 4 cleanup with F=0 |
| `standards/rfc/short/rfc4724.md` | Compliance Checklist | `RFC4724-4.1-1` | "[RFC4724-4.1-1] [MUST] When the Restarting Speaker restarts, it MUST retain, if possible, the forwarding state for the BGP routes in the Loc-RIB (Section 4.1)" | agrees | Retains enforced FlowSpec rules across planned restart until BGP re-selection and sets FlowSpec F-bit only after live dataplane verification |
| `standards/rfc/short/rfc8538.md` | Compliance Checklist | `standards/rfc/short/rfc8538.md` | "[RFC8538-4.1-1] [MUST] If the "N" bit has not been exchanged with the peer, then to deal with possible consecutive restarts, a route (from the peer) previously marked as stale MUST be deleted. (Section 4.1)" | agrees | Preserves existing consecutive-restart stale deletion; planned-restart FlowSpec retention does not weaken RFC 8538 N-bit handling |
| `standards/rfc/short/rfc8538.md` | Compliance Checklist | `standards/rfc/short/rfc8538.md` | "[RFC8538-4.1-2] [MUST] To put an upper bound on the amount of time a router retains the stale routes, an implementation MUST support a (configurable) timer, called the "stale timer", that imposes this upper bound. A suggested default value for the stale timer is 180 seconds. (Section 4.1)" | agrees | Preserves existing `end-of-rib-wait` configurable stale timer untouched while FlowSpec rules remain bound by `DeferralBound` |
| `standards/rfc/short/rfc8955.md` | Compliance Checklist | `standards/rfc/short/rfc8955.md` | "[RFC8955-6-3] [MUST] Therefore, a revalidation of the Flow Specification NLRI MUST be performed whenever unicast routes change. (§6)" | agrees | Holds FlowSpec stale rules across restart until both the FlowSpec family and its authorizing same-AFI unicast family finish selection under C-4(a) |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | docs/architecture/plugin/plugin-system.md (2026-12-01) | "With no daemon running, a command that parses a config starts each decla" | agrees | Preserves single-process multi-VRF routing plugins and non-daemon query-mode startup checks |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | docs/architecture/plugin/plugin-system.md (2026-12-25) | "Every Ze routing plugin (`bgp`, `bgp-rib`, `bgp-rpki`, `bgp-adj-rib-in`," | agrees | Preserves single-process multi-VRF routing plugins and non-daemon query-mode startup checks |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-23) | "A commit fails when it configures a feature that programs only the Linux" | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-23) | "A configuration that holds such a mismatch is refused at daemon start as" | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-23) | "The VPP firewall verifier, not a YANG annotation, decide" | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-23) | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-23) | "BGP egress next-hop rewriting belongs exclusively in the export filter c" | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-12-04) | "<ip>; } action ... } } }` for matched/conditional rules, and built-in chain references `nex" | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-23) | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are" | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-23) | "Within an export chain, explicit next-hop sets (`self`," | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-12-04) | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4 (attr 3) and IPv6/MP_REACH (through `NextHopProfile` and `ValidatePeerGlobalNextHop`) on both export and import chains. Egress-only next-hop modes (`self`, `unchanged`, `auto`), whether written as built-in `next-hop:*` refs or inside `policy { statement }`, are refused on import chains at config load. Selected by Thomas on 2026-11-23 and moved from retired `policy { modify }` into `policy { statement }` on 2026-12-04 (Choice C-3(a))." | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-23) | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-23) | "displays every extra chain member alongside the operator's written filt" | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-26) | "Ze always starts. The configuration of one service never" | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-26) | "The rule of 2026-11-23 above, that a configuration which holds a feature" | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-29) | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-30) | "Each plugin registers its own implied entry" | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-30) | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps o" | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-12-14) | "Keep existing plugin failure handling. This supersedes both plugin propo" | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-30) | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the pe" | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-12-18) | "The two reactor commands that write to a peer's session under the reacto" | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-12-01) | "An incomplete BGP peer definition, an undecodable peer family or a dynam" | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-12-01) | "An accepted configuration commit retries every BGP neighbour whose effec" | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-12-04) | "A firewall term's `source-address` and `destination-address` are leaf-li" | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-28) | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hy" | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-12-09) | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-12-11) | "A BGP prefix-list entry may name an address" | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-12-22) | "Ze accepts by default a second BGP session whose neighbor presents a rou" | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-12-23) | "Ze never starts with a policy route (`policy route`) left out because it" | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-12-24) | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-conf" | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-12-27) | "By default a long-lived stale route is to be withheld from every BGP nei" | agrees | Preserves Ze core architectural invariants across data-plane selectors, boot isolation, filter chains, RIB/FIB layering, and config validation |
| `docs/architecture/testing/interop.md` | Design decisions | docs/architecture/testing/interop.md (2026-11-23) | "Each Docker interop suite and scenario checks only the kernel capabiliti" | agrees | Follows scoped kernel capability rules for Linux interop/deployment tests without affecting unrelated suites |
| `docs/architecture/testing/interop.md` | Design decisions | docs/architecture/testing/interop.md (2026-11-30) | "End the historical 4.2 api-flow comparison when the first route has been" | agrees | Follows scoped kernel capability rules for Linux interop/deployment tests without affecting unrelated suites |
| `docs/architecture/testing/interop.md` | Design decisions | docs/architecture/testing/interop.md (2026-11-30) | "Repair the scoped VPN helper startup race in spec #4. Thomas chose “Fix" | agrees | Follows scoped kernel capability rules for Linux interop/deployment tests without affecting unrelated suites |
| `docs/architecture/address-group-owner.md` | Design decisions | docs/architecture/address-group-owner.md (2026-12-11) | "Replace `firewall domain-group` with an address group: a list fed by DNS" | agrees | Leaves policy address-group ownership and state-store boundaries untouched |
| `docs/architecture/address-group-owner.md` | Design decisions | docs/architecture/address-group-owner.md (2026-12-14) | "Move the bounded change log for sourced address groups f" | agrees | Leaves policy address-group ownership and state-store boundaries untouched |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-08-21) | "The pipe wins: a command path names the subject and stops; scope, presen" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-11-30) | "A pipe operation works on the answer of the command before it. It may na" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-01) | "When BGP graceful restart is enabled, reserve storage for its restart ma" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-06) | "table` output, a record holding scalar keys beside a nested list renders its scalar key-value block above and each nested list full-width below under its key heading, and a list holding a single object renders vertically as key-value rows instead of horizontal columns; structured formats (`" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-08) | "get statistics`), while `RegisterChildBoundary` continues to confine `s" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-06) | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-08) | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay: they" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-07) | "Each operational subject owns one rich, logically nested data tree. Its" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-07) | "limit <key> <value>`. Generic row filtering and shaping follow a simpler Nushell-inspired set: `" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-07) | "table`) fits the terminal horizontally. Ze uses horizontal columns when they fit and switches to transposed layout (items across the top, fields down the left) or stacked vertical blocks when columns overflow. Explicit `" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-08) | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze. Ev" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-11-24) | "`peer` vs `address` field names across all five `show bgp` peer-row comm" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-17) | "best` included, is one row (the `" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-09) | "limit` key types). The plugin declares it where it registers its pipe filters. One word typed after the command is the value of that selector, and the dispatcher rewrites the line into the pipe form in one place (`show interface eth0` runs as `show interface" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-09) | "). The pipe stays the canonical spelling in help and documentation. This" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-09) | "A word left over after a command's declared grammar, and after the view-" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-10) | "keys, the type of the key's value, and has its default key: a word type" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-10) | "limit family ipv4`, which today answers no rows, is refused the same way. The short forms `" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-13) | "is refused with a problem, a why and a fix) as it judges the word the d" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-10) | "A command may not register a view (a pipe operation or a pipe alias of t" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-11) | "limit peer rib` reaches it, because `show b" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-12) | "kept as the key listing every covering prefix, the prefix form an exact" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-12) | "limit family ipv4/unicast .. the status output would be passed to limit" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-14) | "peers` view, redundant on a subject that is the peer list, goes. `show" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-14) | "peer` key keeps its name, because it is a selector, not a field. Bare `" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-14) | "summary` answers the BGP summary as the summary command of the other NOSes does (`show bgp" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-14) | "summary` gains one count, `routes" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-15) | ". The reading taken, the main session's and not his words: the row carri" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-17) | ", and offline CLI tables) print those exact keys rather than renaming or" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-19) | "limit name Check`. The key still accepts peer selectors, including addresses such as `127.0" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-19) | "Thomas said (voice-transcribed) “we also want to be able to filter per t" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-19) | "limit name as65001` and `show bgp peer as65001` select the peer named `" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-19) | "On `show bgp peer`, `name` selects a configured name only. A remote addr" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-21) | "A named commit holds announcements through its own actio" | agrees | Adds no new CLI commands or pipe syntax and keeps `restart` marker storage, `show firewall ruleset`, and `show bgp` contracts intact |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | docs/architecture/diagnostics/production-diagnostics.md (2026-12-31) | "Proactive dataplane drift sweep interval is configured b" | agrees | Preserves existing firewall and BGP drift reporting untouched |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | docs/architecture/diagnostics/production-diagnostics.md (2026-12-31) | "`fib-kernel` `AF_MPLS` and `fib-vpp` (IP + MPLS) drift c" | agrees | Preserves existing firewall and BGP drift reporting untouched |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | docs/architecture/diagnostics/production-diagnostics.md (2026-12-31) | "Dataplane drift checks use one subsystem name per datapl" | agrees | Preserves existing firewall and BGP drift reporting untouched |
| `docs/architecture/api/process-protocol.md` | Design decisions | docs/architecture/api/process-protocol.md (2026-11-23) | "Every engine operation names the message it carries or `none` with a rea" | agrees | Introduces zero new IPC wire profiles or event drop risks; `flowspec-firewall` and `firewall` backends keep existing process boundaries |
| `docs/architecture/api/process-protocol.md` | Design decisions | docs/architecture/api/process-protocol.md (2026-11-25) | "Engine-to-plugin event delivery never drops events on queue overflow; en" | agrees | Introduces zero new IPC wire profiles or event drop risks; `flowspec-firewall` and `firewall` backends keep existing process boundaries |
| `docs/architecture/api/process-protocol.md` | Design decisions | docs/architecture/api/process-protocol.md (2026-11-28) | "At boot, a plugin that only an optional dependency edge loads (one the c" | agrees | Introduces zero new IPC wire profiles or event drop risks; `flowspec-firewall` and `firewall` backends keep existing process boundaries |
| `docs/architecture/api/process-protocol.md` | Design decisions | docs/architecture/api/process-protocol.md (2026-12-06) | "Narrow exception to the 2026-11-23 bus-filter profile ru" | agrees | Introduces zero new IPC wire profiles or event drop risks; `flowspec-firewall` and `firewall` backends keep existing process boundaries |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | docs/architecture/cli/command-namespacing.md (2026-12-08) | "The token-position rule for operational commands stays unchanged. BGP fa" | agrees | Introduces no CLI command path or family token changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | docs/architecture/cli/command-namespacing.md (2026-12-01) | "The BGP Egress Peer Engineering and link-state exporter configuration pa" | agrees | Introduces no CLI command path or family token changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-01) | "we should use/store the hash of the yang we pre-compiled and check again" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-01) | "A fresh download generates the built-in YANG cache on its first build. G" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-02) | "The interactive CLI and config editor follow shell key conventions: Ctrl" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-10-12) | "The settings a client gives feature X (the BFD timers or the BFD profile" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-11-24) | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them together" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-11-24) | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes: Standar" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-08) | "A session editor (SSH, attached console) offers adoption when it opens:" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-08) | "The adoption offer is by identity (account and origin). It does not chec" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-08) | "Adopting requires the `config set` permission, the one typing the same c" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-08) | "Only the sessions of the same user and the same origin are offered for a" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-09) | "The config editor's session verbs are verb first: `show sessions` lists" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-11) | "The allow and deny source lists of a service are checked by the service" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-11) | "WireGuard, whose socket the kernel holds, offers the same allow and deny" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-11) | "`policy { address-group <name> }` is Ze's one named list of addresses an" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-11) | "Refuse the commit: a deny, drop or reject rule that names an empty addre" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-11) | "One keyword, `none`, may stand alone in any address list and means nobod" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-11) | "A deny, drop or reject rule whose own address list is th" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-11) | "is superseded where it refuses a blocking rule naming a group that hold" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | "Every named definition a config references by `@name` li" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | "An address group names each source of its members by the form of its ent" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | "A list may name a defined empty group alongside other me" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`, `mark-group` wit" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | "A nonempty group with no address of the table’s family is refused even b" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | "The longest matching prefix wins across serv" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | "Equal-length matches on both service lists deny access. This applies to" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | "A management access change that would lock out the committing session re" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | "Investigate chained set lookups and XFRM marks before setting any expans" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | "An address group has at most one membership source among `cidr`, `dns`," | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | "An address group `url` accepts HTTP and HTTPS without a scheme warning." | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | "Use the group-level `invert yes` modifier for the complement of membersh" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`. R" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-14) | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit:" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-18) | "host>; } } }` beside `address-group`, `port-group`, `interface-group`, `" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-18) | "false; size <n>; timeout <sec>; }`) on `policy address-group` and `polic" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-20) | "The two 2026-12-18 rows above are superseded where they" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-21) | "When the same YANG structure or type is needed in two places, factor it" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-21) | "Use `tcp-mss` for the fixed MSS in firewall and policy routing rules, an" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-22) | "Every service that contacts a configured server states the source addres" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-22) | "The source address of the row above is set on each server, not once for" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-22) | "Ze has no built-in server. It contacts no outside service, a DNS or whoi" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-22) | "An IPsec peer that Ze connects to follows the source address rule of a s" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-22) | "Completion lists the well-known public DNS servers (Google, Cloudflare a" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-24) | "On a service that binds its own listeners (`service dns-resolver`, `environment mcp`, `l2tp auth radius`), outbo" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-24) | "The 2026-12-12 `policy` root protection row above stands with the earlie" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-27) | "The shared draft of the session editor keeps the full text of every save" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-27) | "Pending changes carry no numbers: a change is new when its line is not i" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-27) | "When Ze cannot tell what the operator meant, or a commit would override" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-27) | "An entry renamed, saved, and renamed again shows as two pending changes." | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-27) | "When you delete an entry in which a colleague had saved an edit, their e" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-27) | "`discard saved all` clears a shared draft that Ze cannot read. It names" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-27) | "`discard force <path>` confirms a discard that Ze stopped. Thomas answer" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-27) | "Resuming a session that clashes with the current one saves the deletes a" | agrees | Changes no config syntax structure or validation semantics beyond updating the `flush-on-shutdown` description text under C-1(a) |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | docs/architecture/policyroute/policy-routing.md (2026-12-27) | "Every `policy route` rule must declare an explicit disposition (`accept`" | agrees | Reuses the `BootEffect` cleanup pattern (`left.go`) for leftover `ze_flowspec` when `flowspec-firewall` is unconfigured |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | docs/architecture/policyroute/policy-routing.md (2026-12-27) | "then remove order from policy route once ins" | agrees | Reuses the `BootEffect` cleanup pattern (`left.go`) for leftover `ze_flowspec` when `flowspec-firewall` is unconfigured |
| `docs/architecture/hub-architecture.md` | Design decisions | docs/architecture/hub-architecture.md (2026-12-13) | "Start interfaces first, then configured SSH independently of BGP, then r" | agrees | Respects Stage 1..3 startup ordering and `BeforeStart` verification before Stage 3 FlowSpec replay |
| `docs/architecture/hub-architecture.md` | Design decisions | docs/architecture/hub-architecture.md (2026-12-13) | "Start eligible routing protocols in ascending order of c" | agrees | Respects Stage 1..3 startup ordering and `BeforeStart` verification before Stage 3 FlowSpec replay |
| `docs/architecture/hub-architecture.md` | Design decisions | docs/architecture/hub-architecture.md (2026-12-13) | "Start configured SSH without waiting for VPP firewall programming. Enfor" | agrees | Respects Stage 1..3 startup ordering and `BeforeStart` verification before Stage 3 FlowSpec replay |
| `docs/architecture/hub-architecture.md` | Design decisions | docs/architecture/hub-architecture.md (2026-12-13) | "Stagger eligible routing protocol starts by one second, starting the fir" | agrees | Respects Stage 1..3 startup ordering and `BeforeStart` verification before Stage 3 FlowSpec replay |
| `docs/architecture/hub-architecture.md` | Design decisions | docs/architecture/hub-architecture.md (2026-12-14) | "The three ordering decisions of 2026-12-13 govern configuration apply or" | agrees | Respects Stage 1..3 startup ordering and `BeforeStart` verification before Stage 3 FlowSpec replay |
| `docs/architecture/hub-architecture.md` | Design decisions | docs/architecture/hub-architecture.md (2026-12-14) | "Order BGP in the routing configuration apply sequence by" | agrees | Respects Stage 1..3 startup ordering and `BeforeStart` verification before Stage 3 FlowSpec replay |
| `docs/architecture/behavior/peer-lifecycle.md` | Design decisions | docs/architecture/behavior/peer-lifecycle.md (2026-09-18) | "we should treat process creating routes like peers when looking at the E" | agrees | Preserves EoR deferral bounds (`DeferralBound`) across peers so FlowSpec kept rules expire cleanly when no peer returns |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | docs/architecture/rib/unified-locrib.md (2026-12-16) | "The RIB code the reactor code are based on the same commit compile and t" | agrees | Conforms without conflict; unchanged by this design |
| `docs/architecture/update-building.md` | Design decisions | docs/architecture/update-building.md (2026-11-23) | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an" | agrees | Leaves FlowSpec redirect-next-hop opt-in, UPDATE encoding, and `LLGR_STALE`/`NO_EXPORT` handling untouched |
| `docs/architecture/update-building.md` | Design decisions | docs/architecture/update-building.md (2026-11-30) | "A condition-flip rebuild of a direct row (`refeed-local`) is a same-sess" | agrees | Leaves FlowSpec redirect-next-hop opt-in, UPDATE encoding, and `LLGR_STALE`/`NO_EXPORT` handling untouched |
| `docs/architecture/update-building.md` | Design decisions | docs/architecture/update-building.md (2026-10-14) | "Preserve LLGR_STALE on every further advertisement of a route whose rece" | agrees | Leaves FlowSpec redirect-next-hop opt-in, UPDATE encoding, and `LLGR_STALE`/`NO_EXPORT` handling untouched |
| `docs/architecture/update-building.md` | Design decisions | docs/architecture/update-building.md (2026-10-14) | "Toward an IBGP neighbour without LLGR whose `send-community` suppresses" | agrees | Leaves FlowSpec redirect-next-hop opt-in, UPDATE encoding, and `LLGR_STALE`/`NO_EXPORT` handling untouched |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | docs/architecture/bgp/structural-forwarding.md (2026-12-01) | "Record the exact count, latest reason and time for each peer and route r" | agrees | Leaves BGP refusal accounting and RFC 8950 next-hop encoding untouched |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | docs/architecture/bgp/structural-forwarding.md (2026-12-29) | "When next-hop self resolves to an IPv6 address for an IPv4 nlri add rout" | agrees | Leaves BGP refusal accounting and RFC 8950 next-hop encoding untouched |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | docs/architecture/plugin/rib-storage-design.md (2026-12-04) | "The RIB owes no order between different prefixes it sends together: sele" | agrees | Respects asynchronous selection completion ordering (`FlowSpecChanged` before `FamilySelectionComplete`) without adding artificial election batching |
| `docs/architecture/route-selection.md` | Design decisions | docs/architecture/route-selection.md (2026-11-28) | "The BGP RIB resolves next hops against directly connected networks witho" | agrees | Leaves BGP Loc-RIB connected next-hop resolution untouched |
| `docs/architecture/api/architecture.md` | Design decisions | docs/architecture/api/architecture.md (2026-11-23) | "implied` modifies an existing config line (such as inserting automatic members into a `filt" | agrees | Changes zero REST/gRPC/gNMI/MCP or bus routing rules while passing FlowSpec selection events cleanly over the existing EventBus |
| `docs/architecture/api/architecture.md` | Design decisions | docs/architecture/api/architecture.md (2026-11-23) | "Everything on the bus is a participant named by its configuration path." | agrees | Changes zero REST/gRPC/gNMI/MCP or bus routing rules while passing FlowSpec selection events cleanly over the existing EventBus |
| `docs/architecture/api/architecture.md` | Design decisions | docs/architecture/api/architecture.md (2026-11-23) | "A `send > to` list written on a participant replaces the destinations it" | agrees | Changes zero REST/gRPC/gNMI/MCP or bus routing rules while passing FlowSpec selection events cleanly over the existing EventBus |
| `docs/architecture/api/architecture.md` | Design decisions | docs/architecture/api/architecture.md (2026-11-23) | "A `receive > from` list limits who may address a participant. Absent mea" | agrees | Changes zero REST/gRPC/gNMI/MCP or bus routing rules while passing FlowSpec selection events cleanly over the existing EventBus |
| `docs/architecture/api/architecture.md` | Design decisions | docs/architecture/api/architecture.md (2026-11-23) | "A send and a receive allow-list of message n" | agrees | Changes zero REST/gRPC/gNMI/MCP or bus routing rules while passing FlowSpec selection events cleanly over the existing EventBus |
| `docs/architecture/api/architecture.md` | Design decisions | docs/architecture/api/architecture.md (2026-11-23) | "What is written on the participant and what is written in the `bus` sect" | agrees | Changes zero REST/gRPC/gNMI/MCP or bus routing rules while passing FlowSpec selection events cleanly over the existing EventBus |
| `docs/architecture/api/architecture.md` | Design decisions | docs/architecture/api/architecture.md (2026-11-23) | "The bus does not arbitrate between participants: no exclusive-role rule," | agrees | Changes zero REST/gRPC/gNMI/MCP or bus routing rules while passing FlowSpec selection events cleanly over the existing EventBus |
| `docs/architecture/api/architecture.md` | Design decisions | docs/architecture/api/architecture.md (2026-11-23) | "One display shows every registered default beside what the operator wrot" | agrees | Changes zero REST/gRPC/gNMI/MCP or bus routing rules while passing FlowSpec selection events cleanly over the existing EventBus |
| `docs/architecture/api/architecture.md` | Design decisions | docs/architecture/api/architecture.md (2026-11-24) | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::" | agrees | Changes zero REST/gRPC/gNMI/MCP or bus routing rules while passing FlowSpec selection events cleanly over the existing EventBus |
| `docs/architecture/api/architecture.md` | Design decisions | docs/architecture/api/architecture.md (2026-12-22) | "REST, gRPC and gNMI give no access to a caller that did not log in, on l" | agrees | Changes zero REST/gRPC/gNMI/MCP or bus routing rules while passing FlowSpec selection events cleanly over the existing EventBus |
| `docs/architecture/api/architecture.md` | Design decisions | docs/architecture/api/architecture.md (2026-12-04) | "Route distribution that is not normal BGP distribution is controlled on" | agrees | Changes zero REST/gRPC/gNMI/MCP or bus routing rules while passing FlowSpec selection events cleanly over the existing EventBus |
| `docs/architecture/api/architecture.md` | Design decisions | docs/architecture/api/architecture.md (2026-12-08) | "An origin NLRI that carries an explicit `path-information` (Path Identif" | agrees | Changes zero REST/gRPC/gNMI/MCP or bus routing rules while passing FlowSpec selection events cleanly over the existing EventBus |
| `docs/architecture/api/architecture.md` | Design decisions | docs/architecture/api/architecture.md (2026-12-08) | "The dissemination role graph is compiled once per input generation (the" | agrees | Changes zero REST/gRPC/gNMI/MCP or bus routing rules while passing FlowSpec selection events cleanly over the existing EventBus |
| `docs/architecture/api/architecture.md` | Design decisions | docs/architecture/api/architecture.md (2026-12-14) | "An API config session (REST, gRPC, gNMI) commits its recorded changes (d" | agrees | Changes zero REST/gRPC/gNMI/MCP or bus routing rules while passing FlowSpec selection events cleanly over the existing EventBus |
| `docs/architecture/config/syntax.md` | Design decisions | docs/architecture/config/syntax.md (2026-12-04) | "compare`, the editor's change view and every saved or file form (a commit, a backup, an archive, `ze config mig" | agrees | Leaves YANG config printing, editor checks, MD5 config, and watchdog config rules untouched |
| `docs/architecture/config/syntax.md` | Design decisions | docs/architecture/config/syntax.md (2026-12-04) | "compare`, the editor's change view and every saved or file form print the group in its block, `next { interface" | agrees | Leaves YANG config printing, editor checks, MD5 config, and watchdog config rules untouched |
| `docs/architecture/config/syntax.md` | Design decisions | docs/architecture/config/syntax.md (2026-12-05) | "A validation hint whose line is the line that opens a co" | agrees | Leaves YANG config printing, editor checks, MD5 config, and watchdog config rules untouched |
| `docs/architecture/config/syntax.md` | Design decisions | docs/architecture/config/syntax.md (2026-12-05) | "A deactivated list entry never shares its key with another entry of the" | agrees | Leaves YANG config printing, editor checks, MD5 config, and watchdog config rules untouched |
| `docs/architecture/config/syntax.md` | Design decisions | docs/architecture/config/syntax.md (2026-12-08) | "`ze config edit -f` refuses a config name the folder's store holds as a" | agrees | Leaves YANG config printing, editor checks, MD5 config, and watchdog config rules untouched |
| `docs/architecture/config/syntax.md` | Design decisions | docs/architecture/config/syntax.md (2026-12-18) | "`connection md5` of a BGP peer, a group and a dynamic gr" | agrees | Leaves YANG config printing, editor checks, MD5 config, and watchdog config rules untouched |
| `docs/architecture/config/syntax.md` | Design decisions | docs/architecture/config/syntax.md (2026-12-23) | "A BGP configuration where the address of a single peer i" | agrees | Leaves YANG config printing, editor checks, MD5 config, and watchdog config rules untouched |
| `docs/architecture/config/syntax.md` | Design decisions | docs/architecture/config/syntax.md (2026-12-25) | "A duplicate watchdog route, or a watchdog route of an address family Ze" | agrees | Leaves YANG config printing, editor checks, MD5 config, and watchdog config rules untouched |
| `docs/architecture/meta/role.md` | Design decisions | docs/architecture/meta/role.md (2026-12-07) | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge:" | agrees | Leaves BGP Role / OTC edge filtering untouched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | docs/architecture/exabgp-bridge.md (2026-12-04) | "A peer with `rib from disable` answers a route refresh the way ExaBGP do" | agrees | Preserves ExaBGP bus endpoint and wire behavior untouched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | docs/architecture/exabgp-bridge.md (2026-12-03) | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Preserves ExaBGP bus endpoint and wire behavior untouched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | docs/architecture/exabgp-bridge.md (2026-11-23) | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper; the" | agrees | Preserves ExaBGP bus endpoint and wire behavior untouched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | docs/architecture/exabgp-bridge.md (2026-12-05) | "The routes of a migrated ExaBGP script skip the RIB, and the switch is o" | agrees | Preserves ExaBGP bus endpoint and wire behavior untouched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | docs/architecture/exabgp-bridge.md (2026-11-27) | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE" | agrees | Preserves ExaBGP bus endpoint and wire behavior untouched |
| `docs/guide/graceful-restart.md` | Design decisions | docs/guide/graceful-restart.md (2026-11-22) | "Graceful Restart and Long-Lived Graceful Restart use sym" | agrees | Keeps symmetric `short-lived`/`long-lived` GR configuration intact while adding FlowSpec F-bit and rule preservation |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | docs/architecture/bgp/filter-irr.md (2026-12-22) | "A peer filtered by IRR does not start until its list is downloaded. On a" | agrees | Leaves IRR filter download and startup gating untouched |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | docs/architecture/bgp/filter-irr.md (2026-12-22) | "Lists refresh at the configured interval. A refresh that fails keeps the" | agrees | Leaves IRR filter download and startup gating untouched |
| `docs/architecture/aaa-tacacs.md` | Design decisions | docs/architecture/aaa-tacacs.md (2026-12-22) | "A RADIUS or TACACS+ server that stops answering is handled as Nokia SR O" | agrees | Leaves AAA/RADIUS/TACACS+ server failure and accounting rules untouched |
| `docs/architecture/aaa-tacacs.md` | Design decisions | docs/architecture/aaa-tacacs.md (2026-12-31) | "Nothing goes to a TACACS+ server for a command that no operator gave: ne" | agrees | Leaves AAA/RADIUS/TACACS+ server failure and accounting rules untouched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | docs/architecture/bgp/interface-event-reactions.md (2026-12-02) | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in suppor" | agrees | Leaves interface-change re-advertisement and dormant-peer handling untouched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | docs/architecture/bgp/interface-event-reactions.md (2026-11-22) | "Interface and neighbor change re-advertisement runs the first flip immed" | agrees | Leaves interface-change re-advertisement and dormant-peer handling untouched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | docs/architecture/bgp/interface-event-reactions.md (2026-11-30) | "The unit of an interface or neighbor change re-advertisement is the cand" | agrees | Leaves interface-change re-advertisement and dormant-peer handling untouched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | docs/architecture/bgp/interface-event-reactions.md (2026-11-30) | "A peer's link scope is published by the watch fan-out, the configuration" | agrees | Leaves interface-change re-advertisement and dormant-peer handling untouched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | docs/architecture/bgp/interface-event-reactions.md (2026-12-24) | "A commit that removes an address BGP uses is refused. When the address g" | agrees | Leaves interface-change re-advertisement and dormant-peer handling untouched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | docs/architecture/bgp/interface-event-reactions.md (2026-12-24) | "The loss of its local address does not stop an established session. When" | agrees | Leaves interface-change re-advertisement and dormant-peer handling untouched |
| `docs/architecture/config/environment.md` | Design decisions | docs/architecture/config/environment.md (2026-12-24) | "updated from the initial env-first order by the third 2" | agrees | Adds no environment keys or logging subsystem changes |
| `docs/architecture/config/environment.md` | Design decisions | docs/architecture/config/environment.md (2026-12-24) | "Configuration settings remain in their own configuration blocks rather t" | agrees | Adds no environment keys or logging subsystem changes |
| `docs/architecture/config/environment.md` | Design decisions | docs/architecture/config/environment.md (2026-12-24) | "The precedence order in the first 2026-12-24 row above is superseded: pr" | agrees | Adds no environment keys or logging subsystem changes |
| `docs/architecture/config/environment.md` | Design decisions | docs/architecture/config/environment.md (2026-12-24) | "An environment-only bootstrap variable (with its automatic matching comm" | agrees | Adds no environment keys or logging subsystem changes |
| `docs/architecture/config/environment.md` | Design decisions | docs/architecture/config/environment.md (2026-12-24) | "Syslog accepts hostnames as well as addresses (resolving them through Ze" | agrees | Adds no environment keys or logging subsystem changes |
| `docs/architecture/config/environment.md` | Design decisions | docs/architecture/config/environment.md (2026-12-24) | "Logging configuration lives under `system { log { ... } }` (outside `environment { ... }`)," | agrees | Adds no environment keys or logging subsystem changes |
| `docs/architecture/config/environment.md` | Design decisions | docs/architecture/config/environment.md (2026-12-24) | "`system { log { syslog { ... } } }` supports multiple syslog hosts (each" | agrees | Adds no environment keys or logging subsystem changes |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | docs/architecture/plugin/feature-gates.md (2026-12-19) | "`ze_exabgp` is a dependent gate of `ze_bgp`: the ExaBGP" | agrees | Preserves `ze_bgp`, `ze_vpp`, and dependent feature gate independence (`!ze_vpp` and `!ze_bgp` build cleanly) |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | docs/architecture/plugin/feature-gates.md (2026-12-21) | "Every shipped optional feature is default-on and compile-out-able: it li" | agrees | Preserves `ze_bgp`, `ze_vpp`, and dependent feature gate independence (`!ze_vpp` and `!ze_bgp` build cleanly) |
| `docs/architecture/appliance/device-config.md` | Design decisions | docs/architecture/appliance/device-config.md (2026-12-31) | "A valid pushed file runs once and is removed, so a later commit on the d" | agrees | Leaves appliance one-shot pushed config removal untouched |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | docs/architecture/ike/ipsec-7-ikev2-engine.md (2026-12-18) | "The IPsec engine (the `ike` plugin) runs inside the daemon only, for now" | agrees | Leaves in-process IPsec engine architecture untouched |
| `docs/architecture/cli/command-completion.md` | Design decisions | docs/architecture/cli/command-completion.md (2026-12-10) | "limit family ipv4<TAB>` offers the registered `ipv4/*` families). The BGP address family, the type of the `fami" | agrees | Adds no CLI completion rules or limit keys |
| `docs/architecture/plugin/component-boundaries.md` | Design decisions | docs/architecture/plugin/component-boundaries.md (2026-10-21) | "the code should only import subsystem/plugin which are u" | agrees | Keeps BGP, `firewall`, and `flowspec-firewall` separated behind `registry` and EventBus boundaries |
| `docs/architecture/fleet-config.md` | Design decisions | docs/architecture/fleet-config.md (2026-11-23) | "A reload that changes the certificate a serving hub's managed listener p" | agrees | Leaves fleet TLS listener reload and web config provisioning untouched |
| `docs/architecture/fleet-config.md` | Design decisions | docs/architecture/fleet-config.md (2026-11-25) | "Thomas chose “Allow first provisioning and later edits from the device’s" | agrees | Leaves fleet TLS listener reload and web config provisioning untouched |
| `docs/architecture/resolve.md` | Design decisions | docs/architecture/resolve.md (2026-12-14) | "Ze itself never reads or uses `resolv.conf` at runtime on any platform:" | agrees | Leaves Ze DNS resolver configuration and `resolv.conf` isolation untouched |
| `docs/architecture/resolve.md` | Design decisions | docs/architecture/resolve.md (2026-12-24) | "Ze CLI commands obtain their DNS servers from the local Ze configuration" | agrees | Leaves Ze DNS resolver configuration and `resolv.conf` isolation untouched |
| `docs/architecture/resolve.md` | Design decisions | docs/architecture/resolve.md (2026-12-24) | "Local CLI DNS configuration lives in the sta" | agrees | Leaves Ze DNS resolver configuration and `resolv.conf` isolation untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | docs/architecture/firewall/table-ownership-and-shutdown-flush.md (2026-12-12) | "Static policy groups hold values without per-entry expiry. This applies" | agrees | Leaves dynamic/external policy group ownership intact while keeping `ze_flowspec` out of dynamic-set paths |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | docs/architecture/firewall/table-ownership-and-shutdown-flush.md (2026-12-13) | "All firewall tables referencing a dynamic policy group share its learned" | agrees | Leaves dynamic/external policy group ownership intact while keeping `ze_flowspec` out of dynamic-set paths |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | docs/architecture/firewall/table-ownership-and-shutdown-flush.md (2026-12-13) | "Refresh the shared expiry of a learned address on each successful insert" | agrees | Leaves dynamic/external policy group ownership intact while keeping `ze_flowspec` out of dynamic-set paths |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | docs/architecture/firewall/table-ownership-and-shutdown-flush.md (2026-12-14) | "The 2026-12-13 cross-table row above is narrowed under t" | agrees | Leaves dynamic/external policy group ownership intact while keeping `ze_flowspec` out of dynamic-set paths |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | docs/architecture/firewall/table-ownership-and-shutdown-flush.md (2026-12-14) | "Preserve learned `dynamic` group entries and remaining timeouts across u" | agrees | Leaves dynamic/external policy group ownership intact while keeping `ze_flowspec` out of dynamic-set paths |
| `docs/architecture/storage-backends.md` | Design decisions | docs/architecture/storage-backends.md (2026-12-01) | "Configuration restore uses the active saved filter records in an existin" | agrees | Keeps FlowSpec restart state and dataplane fingerprint inside host-local `RestartMarkerStorage` beside `database.lock`, never under restorable keys |
| `docs/architecture/storage-backends.md` | Design decisions | docs/architecture/storage-backends.md (2026-12-01) | "During a live configuration restore, stage the selected configuration wi" | agrees | Keeps FlowSpec restart state and dataplane fingerprint inside host-local `RestartMarkerStorage` beside `database.lock`, never under restorable keys |
| `docs/architecture/storage-backends.md` | Design decisions | docs/architecture/storage-backends.md (2026-12-01) | "Keep the BGP graceful-restart marker beside the database: a private host" | agrees | Keeps FlowSpec restart state and dataplane fingerprint inside host-local `RestartMarkerStorage` beside `database.lock`, never under restorable keys |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `ze request restart` (or `stopRestore` recovery): `Server.acceptStop` runs `prepareGRMarker` -> `recordRunningRoutes` while plugins and the firewall backend still hold enforced state.
- Daemon startup after restart: `Server.runBeforeStart` invokes registered pre-plugin `BeforeStart` hooks -> `flowspec-firewall` `OnConfigure` -> Stage 3 `bgp-rib` `FlowSpecChanged` / `FamilySelectionComplete` / `SelectionComplete` -> `Reactor.restartFlagsFor` writing code 64 and code 71 F-bits for `ipv4/flow` and `ipv6/flow`.

### Transformation Path
1. **Planned Stop (`Server.acceptStop` -> `retainedroutes.Record` + `firewall.PreparePlannedRestart`):** Records kernel `boot_id`, FlowSpec family rules currently confirmed in `flowspec-firewall` (per-family NLRI bytes, extended communities, IPv6 extended communities), and the canonical SHA-256 fingerprint of the live dataplane `ze_flowspec` / `ze/ze_flowspec/*` state inside the host-local restart marker. Marks `firewall` shutdown mode (per C-1) so daemon teardown keeps `ze_flowspec` enforced when stopping for planned restart (while still flushing all tables on `SIGTERM` / `request shutdown`).
2. **Pre-plugin Start (`BeforeStart`):** Consumes the host-local restart record once, checks `boot_id`, restart window deadline, and active backend/writers, and queries the live firewall (`nftables` `ze_flowspec` or systemd VPP `ACLDump` + `ACLInterfaceListDump` under pidfd+manifest check) read-only to verify the canonical structural fingerprint matches cleanly (excluding counter/rate-limiter runtime counters). Produces a single-use verified FlowSpec grant (per family kept vs lost, and adopted table snapshot) and registers `DeferralBound` deadline cleanup.
3. **Firewall Stage 1 & FlowSpec Stage 3 (`firewall` -> `flowspec-firewall`):** If `firewall` runs on VPP (C-5), preserves verified `ze/ze_flowspec/*` ACLs across Stage 1 reconciliation until `flowspec-firewall` finishes initial settle. When `flowspec-firewall` enters `OnConfigure`:
   - If NO valid planned-restart FlowSpec grant exists: executes `clearStaleRules()` unconditionally (Rule 4), subscribes to `FlowSpecChanged`, and emits `ReplayRequest`.
   - If a valid planned-restart FlowSpec grant exists: skips `clearStaleRules()`, seeds `ruleMap` with per-family stale entries (`stale: true`, confirmed in `b.appliedTables` / `aclIndexes` when unchanged), subscribes to `FlowSpecChanged`, `FamilySelectionComplete`, `SelectionComplete`, and `DeferralBound` events, and emits `ReplayRequest` (which stays empty for deferred families).
   - While a family is awaiting selection (BOTH the FlowSpec family AND its same-AFI unicast family per C-4(a)), `flowspec-firewall` stages any incremental `FlowSpecChanged` events for that family without dropping kept stale entries.
   - As soon as both families finish (or `DeferralBound` expires), `flowspec-firewall` removes unannounced stale entries of that family, applies newly selected entries of that family, and executes one atomic `firewall.ApplyTables("flowspec", ...)` update (leaving other still-deferred families' stale rules intact; skipping netlink replace via `prev.Equal(*dt)` when nothing changed so counters/limiters do not reset).
4. **Omitted `flowspec-firewall` (`BootEffect`):** If a restart configuration removes `flowspec-firewall`, its registered `BootEffect` detects any leftover `ze_flowspec` / `ze/ze_flowspec/*` state and deletes it cleanly.
5. **OPEN Capability Encoding (`Reactor.restartFlagsFor`):** Checks verified per-family FlowSpec grant (`FamilyPreserved(fam)`, `Lost(instance, fam)`, live table integrity, active `flowspec-firewall` writer, open deferral wait) and sets the F-bit in RFC 4724 code 64 and RFC 9494 code 71 identically.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `plugin/server` ↔ `firewall` / `retainedroutes` | Planned-restart preparation mark (`stopRestart` / `stopRestore` vs `stopShutdown`) and `BeforeStart` effective plugins | Design |
| `retainedroutes` ↔ host-local restart store | `RestartMarkerStorage` carrying FlowSpec stale rules and canonical dataplane fingerprint beside `database.lock` | Existing / Design |
| `retainedroutes` / `registry` ↔ `firewall` backends (`nft`, `vpp`) | Read-only structural verification hook (`PreservesFlowSpec` / `VerifyFlowSpecState` or generalized preservation interface) | Design |
| `bgp-rib` ↔ `flowspec-firewall` | `ribevents.FlowSpecChanged`, `ribevents.FamilySelectionComplete`, `ribevents.SelectionComplete`, `bgpevents.DeferralBound` | Existing / Design |
| `flowspec-firewall` ↔ `firewall.Backend` | Single `firewall.ApplyTables("flowspec", ...)` / `BootEffect` cleanup (`ze_flowspec`) | Design |

### Changed-Wire Census

**Search evidence:** Searched `FlowSpecChange`, `recordMagic`, `encodeRecord`, `FlushAllTables`, `PreservesForwardingState`, and `MustReserveTableNames` across `internal/` and `pkg/`. No external-plugin wire RPC (`pkg/plugin/rpc`) or BGP wire message schema changes; `flowspec-firewall`, `firewall`, `firewall/nft`, and `firewall/vpp` are `RunsInProcessOnly` or internal daemon packages.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Host-local restart record | writer / reader | `internal/component/bgp/retainedroutes/codec.go` (`encodeRecord`, `decodeRecord`) | Private host-local blob in `RestartMarkerStorage` | Bump record schema to carry FlowSpec stale rules and canonical firewall fingerprint (`ZRR2` / C-3) |
| Internal EventBus (`bgp-rib` -> `flowspec-firewall`) | reader | `internal/core/bgp/ribevents` (`FamilySelectionComplete`, `SelectionComplete`), `bgpevents.DeferralBound` | Events already emitted by `bgp-rib` and `reactor` | Reuse existing EventBus payloads without changing wire JSON fields |
| BGP OPEN GR/LLGR caps (code 64 / 71) | writer / reader | `internal/component/bgp/grmarker`, `reactor/peer_gr_flags.go` | RFC 4724 / 9494 tuple layout | Preserve wire format; F-bit becomes 1 for verified FlowSpec families |
| Linux nftables netlink / GoVPP ACL API | reader / writer | `internal/plugins/firewall/nft` (`readTables`, `Apply`), `internal/plugins/firewall/vpp` (`ACLDump`, `ACLInterfaceListDump`) | Existing netlink / GoVPP binapi | Preserve kernel and VPP wire APIs; add read-only verification / canonical fingerprint readback |

### Integration Points
- `internal/plugins/firewall/nft` and `internal/plugins/firewall/vpp` - canonical read-only structural fingerprint & `ze_flowspec` preservation hooks.
- `internal/component/firewall/engine.go` & `registry.go` - planned-restart `flushOnStop` exception (C-1) and VPP pre-settle FlowSpec ACL preservation (C-5).
- `internal/plugins/flowspec-firewall` (`engine.go`, `state.go`, `selected.go`, `register.go`) - planned-restart stale seeding, per-family settlement barrier (C-2, C-4), and omitted-plugin `BootEffect`.
- `internal/component/bgp/retainedroutes` & `internal/component/bgp/reactor/peer_gr_flags.go` - FlowSpec record capture, pre-start live verification, `DeferralBound` safety withdrawal, and F-bit gate.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Stop -> `retainedroutes` + `firewall` snapshot -> `RestartMarkerStorage` -> `BeforeStart` verification -> `flowspec-firewall` stale seed -> `ApplyTables` -> `FamilySelectionComplete` atomic settle |
| No unintended coupling (components stay isolated) | Yes | BGP never imports `firewall` or `flowspec-firewall`; `firewall` never imports `flowspec-firewall` or `bgp`; interactions flow through `registry` seams and `ribevents` |
| No duplicated functionality (extends existing, does not recreate) | Yes | Extends `RestartMarkerStorage`, `retainedroutes`, `firewall.ApplyTables`, and `selectionCompletion` events rather than building parallel restart storage or timers |
| Zero-copy preserved where applicable (refs, not copies) | Yes | BGP UPDATE forwarding path (`wireu`, `attrpool`) is untouched |
| Registration over hardcoding, outbound (`ai/rules/plugins.md`) | Yes | Preservation capability, `BootEffect`, and startup hooks register on `flowspec-firewall` and firewall backends |
| Registration over hardcoding, inbound (`ai/rules/principles.md`) | Yes | Searched `FlushAllTables`, `clearStaleRules`, `PreservesForwardingState`, `BootEffect`; no core switch on `"flowspec"` added |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | On Linux kernel `nftables`, leaving `ze_flowspec` un-flushed at `ze request restart` preserves all rules, anonymous `&expr.Counter{}` counters, and `&expr.Limit{}` limiters while Ze restarts | `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` Rule 3 + Facts | Attack traffic passes while Ze restarts | Live Linux netns deployment test (`RFC4724-4.1-1`) sending traffic during daemon restart | unvalidated |
| A-2 | In `firewallnft.Apply`, adopting the pre-existing `ze_flowspec` state lets `prev.Equal(*dt)` leave an unchanged table untouched, keeping live `&expr.Counter{}` and `&expr.Limit{}` state unbroken when selection confirms the same rules | `internal/plugins/firewall/nft/backend_linux.go` (`Apply`) | Rate limiters and counters reset on planned restart even when rules did not change | Linux netns unit/integration test checking counter/limiter continuity across restart | unvalidated |
| A-3 | `selectionDeferral.settle` emits all `ribevents.FlowSpecChanged` best changes BEFORE `FamilySelectionComplete` is published | `internal/component/bgp/plugins/rib/selection_deferral.go` + `selection_completion.go` | `flowspec-firewall` swaps out stale rules before receiving all new selected rules | Unit test driving `selectionDeferral` -> `FamilySelectionComplete` into `flowspec-firewall` | validated |
| A-4 | On systemd VPP, flat stateless FlowSpec ACLs (`Drop`/`Accept`) survive Ze restart in `ze-vpp@<release>.service` and can be authenticated via `SO_PEERPIDFD` + `StartRecord` + `ManifestSHA256` and verified via `ACLDump` + `ACLInterfaceListDump` | `internal/plugins/firewall/vpp/verify.go` + `internal/component/vpp/process_identity.go` | VPP ACLs cannot be preserved across Ze restart | Live systemd VPP test with FlowSpec `drop` rule across `ze request restart` | unvalidated |
| A-5 | Canonical structural fingerprinting of `ze_flowspec` ignoring `expr.Counter` byte/packet counts and `expr.Limit` token state produces an identical digest at stop and start when no rule changed | `internal/plugins/firewall/nft/backend_linux.go` (`readTables`) | False mismatch clears F-bit and wipes kept table on clean restart | Unit + Linux netns test hashing `ze_flowspec` before restart and verifying at startup under active traffic | unvalidated |
| A-6 | A `BootEffect` registered on `flowspec-firewall` runs when `flowspec-firewall` is unconfigured in a new config and removes any leftover `ze_flowspec` table | `internal/plugins/policyroute/left.go` pattern | Leftover FlowSpec rules stay enforced forever after operator removes `flowspec-firewall` | Unit + Linux netns test starting without `flowspec-firewall` after a restart record | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | An incremental `FlowSpecChanged` arrives during mixed-family or unicast-first selection and prematurely overwrites still-deferred kept rules | Packet loss/leak for a still-deferred FlowSpec family when one peer/family settles early | Buffer per-family selected updates in `ruleMap` and invoke `applyTables` only once BOTH the FlowSpec family and its same-AFI unicast family finish (C-4(a)) |
| R-2 | Out-of-band edit (`nft delete rule` / VPP ACL change) or kernel reboot leaves modified table treated as valid | False `F=1` sent to BGP neighbors | Validate both `boot_id` and canonical non-volatile `ze_flowspec` / VPP ACL fingerprint in `BeforeStart`; any mismatch or timeout clears `F=0` and triggers Rule 4 `clearStaleRules()` |
| R-3 | Next start has `flush-on-shutdown` conflict or operator expects `SIGTERM` / `request shutdown` to still tear down `ze_flowspec` | Unexpected surviving `ze_flowspec` table after `systemctl stop ze` | Only `stopRestart` / `stopRestore` preserves per C-1; `SIGTERM`, `stopShutdown`, and crash/reboot never preserve stale `flush-on-shutdown` skips |
| R-4 | No peer reconnects or `bgp-rib` never sends `FamilySelectionComplete` | Kept stale FlowSpec rules stay enforced past GR window | Tie `DeferralBound` fallback timer inside `flowspec-firewall` directly to `Start` / `bgpevents.DeferralBound` (`120 s` default + margin) so stale rules always flush at bound |
| R-5 | VPP Stage 1 firewall apply strips `ze/ze_flowspec/*` before `flowspec-firewall` starts in Stage 3 | Traffic leak between Stage 1 interface bind and Stage 3 FlowSpec replay | Under C-5, firewall engine preserves verified FlowSpec ACLs across Stage 1 reconciliation until `flowspec-firewall` completes initial settle |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Keeping a stale/tampered `ze_flowspec` table with `F=1` causes peers to retain routes while wrong filters stay; premature `clearStaleRules()` drops DDoS protection during GR deferral; forgetting `BootEffect` or `DeferralBound` leaks stale drop rules permanently |
| How is it reverted? | Reverting restores unconditional `clearStaleRules()`, normal `flushOnStop`, and `F=0` for `ipv4/flow` and `ipv6/flow` (zero lingering kernel state after next restart) |
| Who else touches this path? | `internal/component/firewall`, `internal/plugins/firewall/{nft,vpp}`, `internal/plugins/flowspec-firewall`, and `spec-bgp-graceful-restart-rfc-defects-vpp-forwarding-state.md` (sharing `retainedroutes` `ZRR2` extension) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `Server.acceptStop` (`stopRestart`) -> `retainedroutes.Record` | → | FlowSpec rules + live `ze_flowspec` fingerprint written to `RestartMarkerStorage`; `flushOnStop` preserves `ze_flowspec` per C-1 | `TestPlannedRestartRecordsFlowSpecAndSkipsFlush` |
| `BeforeStart` -> live firewall fingerprint verifier | → | Validates `boot_id` + structural fingerprint and creates single-use FlowSpec grant + `F=1` | `TestBeforeStartVerifiesFlowSpecTableAndDrivesFBit` |
| `flowspec-firewall` `OnConfigure` -> `FamilySelectionComplete` | → | Skips `clearStaleRules()` on valid grant, keeps stale entries until FlowSpec + same-AFI unicast complete, then swaps atomically | `TestFlowSpecBridgeHoldsKeptRulesUntilFamilyAndUnicastComplete` |
| `DeferralBound` fallback timer -> `flowspec-firewall` | → | Drops kept stale entries when no peer reconnects or selection never finishes | `TestFlowSpecKeptRulesExpireAtDeferralBound` |
| `flowspec-firewall` `BootEffect` (`removeLeftFlowSpecAtStart`) | → | Deletes leftover `ze_flowspec` when next start omits `flowspec-firewall` | `TestFlowSpecBootEffectRemovesLeftoverTableWhenUnconfigured` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Planned restart (`ze request restart`) with kernel firewall (`flush-on-shutdown true` default or `false`, per C-1) holding active `ipv4/flow` / `ipv6/flow` drop rules while attack traffic runs continuously | `ze_flowspec` stays enforced with zero packet leak from before stop through restart and BGP deferral; F=1 is sent for verified FlowSpec families in code 64 and code 71 OPENs; test tagged `RFC4724-4.1-1` proves uninterrupted attack drop during deferral | None on `stopShutdown` (`SIGTERM`): ordinary shutdown still flushes `ze_flowspec` when `flush-on-shutdown` is `true` |
| AC-2 | Planned restart where peer does not re-announce a kept FlowSpec rule before family selection completes | Unannounced kept rule is removed atomically once both the FlowSpec family and its same-AFI unicast family complete selection; previously blocked traffic passes afterwards | Rules re-announced by peers remain enforced seamlessly |
| AC-3 | Planned restart where peer re-announces a previously dropping rule with a different action (e.g. lower byte rate or different DSCP/sample) | Old action remains enforced during deferral and is atomically replaced by the new action when selection finishes | Old action does not linger alongside new action |
| AC-4 | Planned restart where no peer reconnects or peers never finish End-of-RIB | Kept stale rules are withdrawn automatically at `DeferralBound` (`120 s` default + margin); F-bit is cleared on later OPENs | Configured `bgp update-delay max-delay` overrides `120 s` bound (and `0` disables preservation) |
| AC-5 | Planned restart with both `ipv4/flow` and `ipv6/flow` kept, where `ipv4/flow` + `ipv4/unicast` complete before `ipv6/flow` + `ipv6/unicast` | Selected IPv4 rules replace kept IPv4 rules in `ze_flowspec` while kept IPv6 rules stay continuously enforced in the same `inet` table until `ipv6/flow` + `ipv6/unicast` finish | None |
| AC-6 | Planned restart where a FlowSpec rule's authorizing unicast route does NOT return (or returns after `ipv4/flow` EOR before `ipv4/unicast` EOR) | Kept rule stays enforced while `ipv4/unicast` is still deferred; if the authorizing unicast route returns during deferral, rule stays enforced uninterrupted; if `ipv4/unicast` completes without it, the unauthorized stale rule is removed | None |
| AC-7 | Planned restart where kept rule carries `traffic-rate-bytes`/`packets` limiter and counter | Continuous counter/limiter state survives across restart while Ze is down; under C-2(a), unchanged selected rules skip table recreate so counters/limiters keep counting without reset | If selected rules changed in that family, atomic replace resets anonymous counters/limiters identically to normal live updates |
| AC-8 | Out-of-band modification/deletion of `ze_flowspec`, kernel reboot (`boot_id` changed), crash (`SIGKILL`), `SIGTERM`, or firewall probe error/timeout at start | `BeforeStart` rejects grant cleanly; F=0 is sent in OPEN; `clearStaleRules()` executes Rule 4 sweep before replaying selected routes | Explicitly configured `forwarding-state-always` follows existing GR operator override semantics |
| AC-9 | Planned restart followed by startup configuration that omits `flowspec-firewall` | Registered `BootEffect` detects and deletes leftover `ze_flowspec` table (or VPP `ze/ze_flowspec/*` ACLs) at startup and logs cleanup / diagnostic failure if unprivileged | None |
| AC-10 | Planned restart with VPP firewall backend (`firewall backend vpp`): (a) exec VPP, (b) systemd VPP holding flat stateless FlowSpec ACLs, (c) rules rejected by VPP | (a) Exec VPP clears F=0 and retains nothing; (b) under C-5, systemd VPP matching pidfd+manifest verifies `ze/ze_flowspec/*` ACLs, keeps them enforced over restart, and sets F=1; (c) unrepresented rules (rate-limit/mark) stay unkept (`F=0`) | Rules VPP already refuses at verify are never claimed as kept |
| AC-11 | `go test -tags '!ze_vpp'` and `go test -tags '!ze_bgp'` builds across shared packages (`firewall`, `plugin/registry`, `plugin/server`) | Compiles and passes tests cleanly with zero cross-tag imports | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Runs `ze request restart` while `flowspec-firewall` drops flood traffic on Linux `nftables` | `acceptStop` (`stopRestart`) -> snapshot + skip flush -> restart `BeforeStart` verify -> stale seed -> uninterrupted drop -> `FamilySelectionComplete` atomic reconcile | `bgp-gr-flowspec-restart-kernel` (`RFC4724-4.1-1`) |
| 2 | Stops Ze with `SIGTERM` / `systemctl stop ze` (with `flush-on-shutdown true`) or simulates crash + reboot | Non-restart exit flushes (`SIGTERM`) or reboot changes `boot_id` -> next start sees no valid grant -> `clearStaleRules()` sweeps cleanly, `F=0` | `TestCrashOrRebootTriggersRule4SweepAndClearsFBit` |
| 3 | Restarts Ze after replacing `flowspec` config without `flowspec-firewall` | `BootEffect` runs after startup config load and removes leftover `ze_flowspec` | `TestFlowSpecBootEffectRemovesLeftoverTableWhenUnconfigured` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestPlannedRestartRecordsFlowSpecAndSkipsFlush` (`internal/component/firewall`, `internal/component/bgp/retainedroutes`) | `stopRestart` skips flushing `ze_flowspec` under C-1 while `stopShutdown` (`SIGTERM`) still flushes when `flush-on-shutdown true`; encodes FlowSpec routes + fingerprint | |
| `TestBeforeStartVerifiesFlowSpecTableAndDrivesFBit` (`internal/component/bgp/retainedroutes`, `reactor`) | Verifies live `ze_flowspec` fingerprint + `boot_id` -> `F=1`; mismatch, missing table, backend timeout, or reboot -> `F=0` | |
| `TestFlowSpecBridgeHoldsKeptRulesUntilFamilyAndUnicastComplete` (`internal/plugins/flowspec-firewall`) | Keeps stale rules across `ReplayRequest` and incremental `FlowSpecChanged`; swaps only after FlowSpec + same-AFI unicast complete; keeps unaffected family intact | |
| `TestFlowSpecKeptRulesExpireAtDeferralBound` (`internal/plugins/flowspec-firewall`) | `DeferralBound` timer drops stale rules when BGP peers never finish selection | |
| `TestFlowSpecBootEffectRemovesLeftoverTableWhenUnconfigured` (`internal/plugins/flowspec-firewall`) | Removes leftover `ze_flowspec` when next start does not enable `flowspec-firewall` | |
| `TestFlowSpecNFTFingerprintCanonicalAndUnchangedPreserve` (`internal/plugins/firewall/nft`) | Canonical fingerprint ignores `expr.Counter` counts and `expr.Limit` tokens; unchanged adopted table leaves netlink batch untouched (`prev.Equal(*dt)`) | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| FlowSpec restart record count / rule bytes | `0..maxRulesDefault` (`1000`) | `1000` rules | `<0` / truncated NLRI | `>maxRulesDefault` rejected on decode |
| Verification probe timeout | `1s..MaxBackendDeadline` (`60s`) | `10s` | `0s` (fails closed `F=0`) | clamped to `MaxBackendDeadline` |
| `bgp update-delay max-delay` fallback timer | `0..3600s` (default `120s`) | `3600s` | `<0` | `>3600s` rejected by schema |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `bgp-gr-flowspec-restart-kernel` (`RFC4724-4.1-1`) | `internal/plugins/flowspec-firewall/` Linux integration / `test/firewall/` | Live netns router enforcing FlowSpec drop + rate-limit under continuous flood across `ze request restart`: zero packet leak during restart/deferral, continuous counters/limiters when re-announced, immediate drop of withdrawn rule after EOR, cleanup on reboot/crash/`BootEffect` | |
| Systemd VPP FlowSpec restart proof | `internal/plugins/firewall/vpp/` + deployment test | Systemd VPP enforcing flat FlowSpec ACLs across `ze request restart` with F=1 when intact and F=0 when VPP restarts | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| FlowSpec GR F-bit coordination over planned restart (`RFC4724-4.1-1`) | `test/` / integration suite | FRR / Go BGP helper | Helper peer retains FlowSpec routes on `F=1` when `ze_flowspec` held cleanly and drops on `F=0` if table tampered or VPP restarted | |

## Subsystems changed
- `internal/plugins/flowspec-firewall` - planned-restart stale rule seeding, per-family + unicast settlement barrier, `DeferralBound` fallback removal, `BootEffect` orphan cleanup.
- `internal/component/firewall` - planned-restart `flushOnStop` handling (C-1), `ze-firewall-conf.yang` leaf description update, VPP pre-settle FlowSpec ACL preservation (C-5), read-only verification seam.
- `internal/plugins/firewall/nft` - read-only canonical structural readback/fingerprint for `ze_flowspec` (ignoring live counter/limiter runtime counts) and pre-seeded table equality adoption for C-2(a).
- `internal/plugins/firewall/vpp` - read-only VPP `ze/ze_flowspec/*` ACL fingerprint check under pidfd+manifest identity and Stage 1 preservation during deferral (C-5).
- `internal/component/bgp/retainedroutes` - record FlowSpec rules and live firewall fingerprint (`ZRR2` / C-3), verify at `BeforeStart`, expose verified FlowSpec grant and `Lost` tracking.
- `internal/component/bgp/reactor` - evaluate verified FlowSpec grant in `forwardingStateKept` for `ipv4/flow` and `ipv6/flow` code 64 and code 71 F-bits.
- `internal/component/plugin/registry` - dataplane-agnostic forwarding/firewall preservation verification seam (keeping core free of `ze_bgp`/`ze_vpp`).
- `internal/component/plugin/server` - pass planned-restart intent (`stopRestart` / `stopRestore` vs `stopShutdown`) cleanly through graceful shutdown so `firewall` knows why it stops (C-1).

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | Update `description` on existing `flush-on-shutdown` leaf in `internal/component/firewall/yang/ze-firewall-conf.yang` (per C-1; no new nodes) |
| YANG validation constraints | No | Existing types and constraints unchanged |
| YANG custom validators | No | Existing validators unchanged |
| CLI commands/flags | No | `show firewall ruleset`, `show bgp`, `ze show doctor` unchanged |
| CLI grammar (keyword before value) | N-A | No new CLI syntax |
| Editor autocomplete | N-A | No new config leaves |
| Functional test for new RPC/API | Yes | Live netns FlowSpec restart functional test tagged `RFC4724-4.1-1` |
| Pipe completeness | N-A | No new command outputs |
| Env var registration | N-A | No new `ze.*` env vars |
| Doctor check for runtime dependencies | Yes | Verification / `BootEffect` failures report through existing `retainedroutes.ReportRoutesFailure` (`doctorcode.GRMarker`) and `flowspec-firewall` diagnostic codes (`doctor-flowspec-rules-pending`) |
| Doctor code per problem class | Yes | Timeout / unreadable firewall table at `BeforeStart` reports via `retainedroutes.reportNotKept` / `ReportRoutesFailure` |
| Prometheus counters/metrics | No | Existing `ze_flowspec_*`, `ze_firewall_*`, and `ze_bgp_*` metrics suffice |
| BGP family surface (new SAFI / capability / attribute) | N-A | Reuses `ipv4/flow` and `ipv6/flow` capabilities |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `docs/guide/flowspec-protected-router.md`, `docs/guide/firewall.md`, `docs/guide/graceful-restart.md` |
| 2 | Config syntax changed? | Yes | Clarify existing `flush-on-shutdown` YANG description in `internal/component/firewall/yang/ze-firewall-conf.yang` |
| 3 | CLI command added/changed? | No | Unchanged |
| 4 | API/RPC added/changed? | No | `pkg/plugin/rpc` unchanged |
| 5 | Plugin added/changed? | Yes | `flowspec-firewall` behavior in `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` and `docs/guide/flowspec-protected-router.md` |
| 6 | Has a user guide page? | Yes | `docs/guide/flowspec-protected-router.md`, `docs/guide/firewall.md`, `docs/guide/graceful-restart.md` |
| 7 | Wire format changed? | No | BGP wire and GoVPP wire unchanged |
| 8 | Plugin SDK/protocol changed? | No | Internal `runsInProcess` boundaries only |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc4724.md` (`RFC4724-4.1-1` FlowSpec sub-case resolved) |
| 10 | Test infrastructure changed? | No | Reuses existing netns and deployment harnesses |
| 11 | Adds, completes or removes something a comparison with other router software lists? | Yes | Check `docs/comparison.md`, `website/compare/bgp.md` if any FlowSpec/GR note exists |
| 12 | Internal architecture changed? | Yes | `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` (Rule 3 & Rule 4), `docs/architecture/firewall/README.md`, `docs/architecture/firewall/fw-6-firewall-vpp.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | Reuses existing events; run `./le repo update` if registrations shift |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Update `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, `docs/architecture/firewall/README.md`, `docs/guide/flowspec-protected-router.md`, `docs/guide/firewall.md`, `docs/guide/graceful-restart.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Check `docs/guide/flowspec-protected-router.md` and `docs/guide/firewall.md` |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/bgp-protocol.md` | Verify GR note covers FlowSpec planned-restart retention | Docs & RFC Phase |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/flowspec-protected-router.md`, `docs/guide/firewall.md`, `docs/guide/graceful-restart.md` | Currently state planned restart clears `ze_flowspec`, `flush-on-shutdown` is unrelated to GR, and FlowSpec F-bit is always 0 | Docs & RFC Phase |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/guides/index.md` | Verify if FlowSpec GR behavior is summarized | Docs & RFC Phase |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`) | `docs/comparison.md`, `website/compare/bgp.md` | Check GR parity rows | Docs & RFC Phase |
| Wiki | `../wiki/flowspec.md`, `../wiki/graceful-restart.md` | Sync after guide updates | wiki sync |

## Design presentation

### What changes

On a planned restart (`ze request restart`), Ze records enforced FlowSpec rules (NLRI + actions per family) and a canonical structural hash of the live `ze_flowspec` table (or VPP `ze/ze_flowspec/*` ACLs) in its host-local restart marker, and preserves `ze_flowspec` across restart teardown (C-1) while continuing to flush everything on `SIGTERM` / `request shutdown` or wipe after crash/reboot/tamper (Rule 4). At startup, `BeforeStart` verifies the live firewall table read-only, grants stale preservation per family, seeds `flowspec-firewall`'s `ruleMap` with stale entries instead of running `clearStaleRules()`, holds each FlowSpec family until both FlowSpec and its same-AFI unicast family complete selection (C-2, C-4), swaps atomically per family without resetting unchanged counters/limiters, sets code 64 / code 71 F-bits only when verified intact, and deletes any orphan `ze_flowspec` via a `BootEffect` if the new config omits `flowspec-firewall`.

### Before and after

1. **Planned restart (`ze request restart`) with active FlowSpec drop/rate-limit rules:**
   - Before: Shutdown flushes `ze_flowspec`, startup `clearStaleRules()` wipes any survivor, and attack traffic flows unblocked for up to 120 s with `F=0`.
   - After: `ze_flowspec` stays enforced continuously from before stop until selection completes, peers receive `F=1` when verified intact, unannounced rules are removed at completion, and changed actions replace atomically.
2. **Authorizing unicast route ordering & mixed IPv4/IPv6 selection completion:**
   - Before: N/A (all rules were wiped on start).
   - After: Holding each FlowSpec family until BOTH that FlowSpec family and its same-AFI unicast family complete selection ensures rules re-authorized by late-arriving unicast routes survive, while missing-unicast rules are dropped cleanly and independent IPv4 vs IPv6 families settle without disrupting the other.
3. **Crash, kernel reboot, external tamper, or omitted `flowspec-firewall`:**
   - Before: `clearStaleRules()` ran only if `flowspec-firewall` started; omitting `flowspec-firewall` after `flush-on-shutdown false` left `ze_flowspec`.
   - After: Any missing/unverified grant runs Rule 4 `clearStaleRules()` with `F=0`, and `BootEffect` removes `ze_flowspec` when `flowspec-firewall` is unconfigured.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Reverse-lower netlink `nftables` / VPP ACL expressions back into FlowSpec NLRIs without saving a stop record | `nftables` readback stores only hashed `Rule.UserData` term names (`readTables`) and VPP ACLs erase FlowSpec communities; cannot reconstruct canonical NLRI keys or extended communities reliably |
| Split `ze_flowspec` into separate `ze_flowspec4` (`ip`) and `ze_flowspec6` (`ip6`) kernel tables | Doubles table management complexity and violates single `inet` table design without solving VPP's single-chain `refuseHiddenChains` rule |
| Delay releasing `ipv4/flow` in `bgp-rib` `selectionDeferral` until `ipv4/unicast` finishes | Alters BGP protocol EOR deferral timers (`RFC4724-4.1-5`) and delays remote FlowSpec route propagation needlessly; holding locally inside `flowspec-firewall` achieves the exact filter safety cleanly |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Interaction of `firewall { flush-on-shutdown }` with `ze request restart` (`stopRestart`) | `(a) (Recommended)` Treat `ze request restart` (`stopRestart`) as a restart that skips flushing `ze_flowspec` even when `flush-on-shutdown` is `true` (default), while `SIGTERM` / `request shutdown` (`stopShutdown`) still honors `flush-on-shutdown` (`true` flushes all tables, `false` leaves all tables); update `ze-firewall-conf.yang` and `docs/guide/firewall.md` to match; `(b)` strictly honor `flush-on-shutdown true` on `ze request restart` too (making FlowSpec GR work only when operators manually configure `flush-on-shutdown false` or via opt-in); `(c)` preserve ALL firewall owners (`firewall`, `copp`, `policy-routes`) across `stopRestart` | pending Thomas |
| C-2 | Swapping kept stale FlowSpec rules vs incoming selected rules across IPv4 and IPv6 in `ze_flowspec` | `(a) (Recommended)` Keep one `inet ze_flowspec` table; pre-seed `ruleMap` per family with verified stale entries (`stale: true`), stage incoming selected events while deferred, and upon family+unicast completion atomically replace only that family's stale entries in `ruleMap` and call `ApplyTables` once (adopting unchanged table state in `firewallnft` so `prev.Equal(*dt)` preserves live counters and rate limiters); `(b)` keep `ze_flowspec` untouched in kernel as an immutable legacy table until ALL FlowSpec families finish, then swap whole table at once | pending Thomas |
| C-3 | Restart record carrier for FlowSpec rules and firewall fingerprint | `(a) (Recommended)` Extend `retainedroutes` host-local `ZRR2` record beside `database.lock` (shared with `spec-bgp-graceful-restart-rfc-defects-vpp-forwarding-state.md`) with optional FlowSpec section + canonical firewall fingerprint; `(b)` store a separate parallel host-local restart marker file solely for `flowspec-firewall` | pending Thomas |
| C-4 | Handling `ipv4/flow` EOR completing before `ipv4/unicast` EOR (authorizing unicast route arrival order) | `(a) (Recommended)` Keep `bgp-rib` RFC 4724 per-family EOR release unchanged and wait in `flowspec-firewall` until BOTH `{ipv4/flow, ipv4/unicast}` (respectively `{ipv6/flow, ipv6/unicast}`) complete selection before dropping kept stale FlowSpec rules; `(b)` block `ipv4/flow` release inside `bgp-rib` `selectionDeferral` until `ipv4/unicast` releases too | pending Thomas |
| C-5 | Scope of VPP firewall backend (`firewall backend vpp`) in this spec | `(a) (Recommended)` Include systemd VPP read-only verification (`SO_PEERPIDFD` + `StartRecord` + `ManifestSHA256` + `ACLDump` / `ACLInterfaceListDump` fingerprint) and protect verified `ze/ze_flowspec/*` ACLs across Stage 1 `firewallvpp` reconciliation until `flowspec-firewall` finishes initial settle (`F=1` when intact, `F=0` on exec VPP or mismatch); `(b)` kernel firewall (`nftables`) only in this spec, leaving VPP `F=0` for a follow-up spec | pending Thomas |

## Implementation Steps

1. **Phase: Planned-Restart Stop Signal, Preservation Registration & `BootEffect` Wiring (MANDATORY FIRST)**
   - Wire `stopRestart` / `stopRestore` flag into `firewall` teardown (per C-1), define dataplane-agnostic FlowSpec verification hook, and register `flowspec-firewall` `BootEffect` stub.
   - Tests: `TestPlannedRestartRecordsFlowSpecAndSkipsFlush`, `TestFlowSpecBootEffectRemovesLeftoverTableWhenUnconfigured` (failing before implementation).
   - Verify: Builds cleanly with default, `!ze_vpp`, and `!ze_bgp` build tags.
2. **Phase: Host-Local Record, Canonical Fingerprint & `BeforeStart` Verification (`nft` + `vpp`)**
   - Implement FlowSpec stale rule + canonical non-volatile `ze_flowspec` fingerprint capture/verification in `retainedroutes`, `firewallnft` (ignoring counter counts / limiter tokens and supporting unchanged table equality adoption), and (per C-5) `firewallvpp`.
   - Connect verified grant / lost state into `reactor` `forwardingStateKept` for `ipv4/flow` and `ipv6/flow`.
   - Tests: `TestFlowSpecNFTFingerprintCanonicalAndUnchangedPreserve`, `TestBeforeStartVerifiesFlowSpecTableAndDrivesFBit`.
3. **Phase: `flowspec-firewall` Per-Family Stale Retention, Dual-Family / Unicast Barrier & `DeferralBound`**
   - Implement stale seeding in `flowspec-firewall`, conditional `clearStaleRules()` bypass only on valid grant, per-family + same-AFI unicast settlement gate (C-2, C-4), and `DeferralBound` fallback expiry.
   - Implement Stage 1 `ze/ze_flowspec/*` preservation in `firewallvpp` (per C-5).
   - Tests: `TestFlowSpecBridgeHoldsKeptRulesUntilFamilyAndUnicastComplete`, `TestFlowSpecKeptRulesExpireAtDeferralBound`.
4. **Phase: End-to-End Linux Netns & Systemd VPP Functional/Interop Tests (`RFC4724-4.1-1`) & Docs**
   - Prove continuous traffic drop + counter/limiter continuity + per-family settlement + Rule 4 fallback + `BootEffect` in real Linux netns and systemd VPP tests tagged `RFC4724-4.1-1`.
   - Update `ze-firewall-conf.yang`, `docs/guide/firewall.md`, `docs/guide/flowspec-protected-router.md`, `docs/guide/graceful-restart.md`, `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, and `standards/rfc/short/rfc4724.md`; run `./le doc check` and `./le rfc check`.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | All AC-1..AC-11 covered with passing tests |
| Rule 4 safety | Crash, reboot (`boot_id`), `SIGTERM`, tampered `ze_flowspec`, and expired grant all run `clearStaleRules()` with F=0 |
| Counter & limiter preservation | Canonical hash excludes runtime counter/limiter state; unchanged rules skip recreate via `prev.Equal(*dt)` |
| Bounded hold | `DeferralBound` guarantees kept stale rules expire even when no BGP peer reconnects |
| Cross-tag compilation | `!ze_vpp` and `!ze_bgp` pass across `firewall`, `plugin/registry`, and `plugin/server` |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| `flowspec-firewall`, `firewall`, `nft`, `vpp` changes | `./le test unit pkg path ./internal/plugins/flowspec-firewall path ./internal/component/firewall path ./internal/plugins/firewall/nft path ./internal/plugins/firewall/vpp` |
| `retainedroutes`, `reactor`, `registry`, `server` changes | `./le test unit pkg path ./internal/component/bgp/retainedroutes path ./internal/component/bgp/reactor path ./internal/component/plugin/registry path ./internal/component/plugin/server` |
| Live netns & VPP `RFC4724-4.1-1` proof | Linux integration / deployment tests run on Rex Claude (non-skipped) |
| Documentation & RFC sync | `./le doc check links`, `./le doc check retired-commands`, `./le rfc check` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| No residual unauthorized drops | `DeferralBound` + `BootEffect` + same-AFI unicast barrier ensure unauthorized or orphan drop rules always clear |
| Fail-closed F-bit | F=0 on any tampered `ze_flowspec`, changed VPP pidfd/manifest, `boot_id` change, timeout, or partial loss |
| `SIGTERM` honor | `request shutdown` / `systemctl stop ze` still clears `ze_flowspec` under `flush-on-shutdown true` (C-1(a)) |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Cross-tag import error under `!ze_vpp` / `!ze_bgp` | Move seam behind `plugin/registry` / `firewall` interface |
| `prev.Equal(*dt)` fails to skip nft recreate | Inspect `indexAppliedTablesByKey` / `Table.Equal` field normalization |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- Separating planned-restart teardown from `SIGTERM` at `Server.acceptStop` avoids conflating operator firewall shutdown intent with BGP graceful restart while keeping Rule 4 wipe active after any unexpected stop or out-of-band edit.
- Holding per-family settlement inside `flowspec-firewall` until both FlowSpec and same-AFI unicast complete solves RFC 9117 arrival-order gaps cleanly without modifying RFC 4724 EOR release in `bgp-rib`.

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| **Simplicity**: Seed `flowspec-firewall` `ruleMap` per family and use `ApplyTables` + `FamilySelectionComplete` | Run separate IPv4/IPv6 tables or decode raw nft rules | Keeps single `inet ze_flowspec` model across kernel and VPP and swaps atomically |
| **Uniformity**: Feed FlowSpec restart preservation through `retainedroutes` and `reactor.forwardingStateKept` | Separate FlowSpec-only restart database or F-bit logic | Single code 64 / code 71 `forwardingStateKept` verdict and shared `RestartMarkerStorage` |
| **Safety**: Verify canonical structural hash + `boot_id` + `BootEffect` + `DeferralBound` | Trust restart flag unconditionally | Fail-closed F-bit and guaranteed cleanup on tampering, reboot, timeout, or plugin removal |

## Known Limitations
- Crash (`SIGKILL`), `SIGTERM`, host reboot, and `bgp update-delay max-delay 0` continue to clear FlowSpec tables (`F=0`) per `RFC4724-4.1-1`.
- Non-FlowSpec firewall owners (`firewall`, `copp`, `policy-routes`) remain outside this spec and continue to follow their own stop rules.
- VPP FlowSpec rules using `limit-rate`, `DSCP`, `sample`, or `continue` remain refused by `firewallvpp.Verify` and are unaffected.

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4724 Section 4.1 | Retains enforced FlowSpec rules across `ze request restart` until both FlowSpec and same-AFI unicast finish selection (or `DeferralBound`), removing unannounced rules and setting F=1 only when verified intact in the firewall | `bgp update-delay max-delay`, `forwarding-state-always`, `firewall flush-on-shutdown` | `bgp-gr-flowspec-restart-kernel` (`RFC4724-4.1-1`) | Explicit `flush-on-shutdown false`, custom `max-delay` tests |
| RFC 8955 Sections 5.1, 6, 7 | Canonical NLRI ordering, unicast validation (RFC 9117), and rate-limit/sample/mark semantics remain unchanged across restart and re-selection | Existing traffic-rate, marking, terminal-action, and opt-in `flowspec-redirect-next-hop` | `TestFlowSpecBridgeHoldsKeptRulesUntilFamilyAndUnicastComplete` | Rate-limiter/counter continuity tests |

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
- [ ] AC-1..AC-11 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit, and the full verification is Thomas's release check. A red CI reports gets a fix commit
- [ ] Feature code integrated (`internal/*`), not library-only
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
- [ ] Interop tests for protocol features

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/release/fixes/spec-bgp-graceful-restart-flowspec-rules.md` only, in the same `./le commit create` script (commit A preserves the spec in history)
