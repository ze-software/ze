# Spec: bng-one-endpoint-down-others-serve

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | config |
| Priority | P2 |
| Subsystem | subscriber |
| Release reason | Post-release: L2TP and PPPoE are Experimental and must be enabled explicitly, and `plan/README.md` puts the known issues of such a capability in its post-release spec. No feature that the first release covers fails to work as advertised without this. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-22 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**When one L2TP listen address of several does not bind, or PPPoE cannot serve
one access interface of several, the whole subsystem stays down.** The other
addresses and interfaces could serve subscribers and do not.

Thomas ruled that where a service has several endpoints, only the endpoint that
cannot be served stays down and the others serve
(`docs/architecture/core-design.md`, "Design decisions", row of 2026-11-26). The
row of 2026-11-29 limits that rule to the additional services. L2TP and PPPoE
are not in its list of essential services. That the rule reaches an L2TP
listener and a PPPoE access interface is this spec's reading: the question put
to Thomas was about a looking glass
(`plan/records/ruling-ze-always-starts.md`).

Cause, confirmed by reading and not by a run, on the working tree of 2026-12-22:

1. **L2TP.** `Subsystem.Start` opens the listeners in a loop. The first failed
   bind closes every listener that is already open and returns an error.
2. **PPPoE.** `prepareAccessConfiguration` prepares every configured interface
   before discovery opens. The first interface that fails closes the leases of
   the others and returns an error.
3. **Engine.** The supervisor holds one availability per subsystem. A subsystem
   has no way to say that it runs with one endpoint down.

The intended result: each subsystem starts with the endpoints that it can serve,
and the log and `ze doctor` name each endpoint that is down, why, and the fix.
A reload stays all or nothing.

**In scope:** the start of both subsystems, the report of one endpoint that is
down, how such an endpoint comes back, and a reload or a rollback while one is
down.

**Out of scope:**

- An endpoint that fails after it started. Only a start and a reload are judged.
- The order of stop, move and start when an address moves. That is
  `plan/release/fixes/spec-every-binder-root-stops-and-starts-around-an-address-move.md`.
- A live change of the L2TP listeners. It needs a restart today and still does.
- The other L2TP and PPPoE doctor findings of
  `plan/post-release/features/spec-doctor-coverage-3-access-security.md`. Its
  AC-78 reports a PPPoE access interface that is not started. The two specs must
  agree on one finding for that condition: see "Choices for Thomas".

## Required Reading

- [ ] `ai/doors/system.md` - platform-wide contracts and boundaries
- [ ] `internal/component/l2tp/README.md`, `internal/component/engine/README.md` - local reading lists
- [ ] `docs/architecture/core-design.md` "Design decisions" - rows of 2026-11-26 and 2026-11-29
  → Decision: only the endpoint that cannot be served stays down; a reload that cannot be served is refused as a whole
- [ ] `docs/architecture/plugin/component-boundaries.md` - optional registration of a subsystem
  → Constraint: the engine names no protocol; what a down subsystem means to the operator is the hub's
- [ ] `docs/architecture/l2tp/bng-5-pppoe.md` - PPPoE startup and live reload
  → Constraint: it says that startup prepares every configured access before discovery opens, and that a failed preparation closes every unpublished lease; this spec changes that text
- [ ] `docs/architecture/doctor-and-health-checks.md` "The runtime phase" - the table of what a start leaves down
- [ ] `plan/records/ruling-ze-always-starts.md` - the question and the answer behind the rule

## Current Behavior

**Source files read:**

- [ ] `internal/component/l2tp/subsystem.go` - `Start` unwinds all on the first failed bind. Listeners, reactors, timers, kernel workers and PPP drivers are parallel lists, matched by position
- [ ] `internal/component/l2tp/subsystem_reload.go` - `Reload` pairs a running reactor with a configured listener name by position, so one skipped listener would shift every later pair. It accepts a listener change with a warning that names a restart
- [ ] `internal/component/l2tp/outgoing_call.go` - `reactorForRemoteLocked` chooses among the running reactors, so a dial already uses bound listeners only
- [ ] `internal/component/l2tp/pppoe/subsystem_access.go` - `prepareAccessConfiguration` refuses all on the first failure. It also refuses a second network namespace and two names for one Linux interface
- [ ] `internal/component/l2tp/pppoe/subsystem_reload.go` - `prepareAddedServers` takes a configured interface as a running one, and `swapServers` then expects its server. An interface that is configured but down would have none, and the reload would panic
- [ ] `internal/component/engine/engine.go` - optional registration, and one reload attempt that can be rolled back, with one availability per subsystem
- [ ] `cmd/ze/hub/bng_start_refused.go`, `cmd/ze/hub/service_not_started.go` - the report of a subsystem that did not start, recorded and cleared by service name
- [ ] `cmd/ze/hub/lg_transport.go` - the looking glass reports one address down while its others serve

**Behavior to preserve:**

- Ze starts when neither subsystem can serve anything, and says so once per subsystem.
- A failure that concerns the whole subsystem, such as a discovery socket that cannot open, keeps the whole subsystem down.
- A PPPoE reload that is refused in preparation changes nothing, and running sessions continue.
- A PPPoE subsystem that is down starts live on a commit or a reload. L2TP needs a restart.

**Behavior to change:**

- One endpoint that cannot be served no longer takes down the endpoints that can.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Optional registration of a subsystem | `internal/component/engine/engine.go` `RegisterOptionalSubsystem` | A subsystem may stay down without stopping the boot, and one callback tells the hub when that changes | Extends: the subsystem can also report that it runs with an endpoint down. The engine carries the report and does not interpret it |
| Report of a service that did not start | `cmd/ze/hub/service_not_started.go` `reportServiceNotStarted` | One record per service gives a log line, a terminal line and a `ze doctor` finding | Extends: one record per endpoint, cleared per endpoint. No second report path |
| Subsystem availability text | `cmd/ze/hub/bng_start_refused.go` `l2tpAvailability`, `pppoeAvailability` | Gives the block to correct, and says if a restart is needed | Extends: the same fix, for one named endpoint |
| One address down in the looking glass | `cmd/ze/hub/lg_transport.go` `reportLGServerDown` | Names the address that is down while the others serve | Extends the pattern: the same behavior for L2TP and PPPoE, on the record above |
| Reload of all subsystems, with its rollback | `internal/component/engine/engine.go` `Reload`, `RollbackReload` | Reloads each subsystem. When one refuses, the caller restores the configuration and asks for the rollback, which restores what was down and what was reported | Extends: a rollback also restores the reports of single endpoints |
| PPPoE live reload | `internal/component/l2tp/pppoe/subsystem_reload.go` `Reload` | Prepares each added interface before it changes anything | Extends: an interface that is configured but down is prepared as an added one |
| Stop and start around an address move | `plan/release/fixes/spec-every-binder-root-stops-and-starts-around-an-address-move.md` | Plans the order of steps in one commit | Does not apply: it orders the steps of a reload and does not say what a start does when one address fails. Both need a listener to be known by its configured name |

## Data Flow

### Entry Point

- `ze start` with an `environment l2tp server` list or a `pppoe interface` list, then a commit or `ze signal reload`.

### Transformation Path

1. The hub extracts the parameters and registers each subsystem as optional.
2. The engine starts the subsystem. The subsystem tries each endpoint and keeps those that it can serve.
3. With at least one endpoint up, the subsystem runs and names the endpoints that are down. With none, it refuses to start, as today.
4. The engine passes that answer to the hub. The hub records one finding per endpoint that is down.
5. A reload prepares everything first. It then applies everything, or refuses and changes nothing.

### Boundaries Crossed

| Boundary | How | Verified |
|----------|-----|----------|
| Subsystem -> engine | the start answer, which gains a partial form (shape open) | No |
| Engine -> hub | the availability callback of the optional registration | No |
| Hub -> operator | log, terminal and `ze doctor` under `doctor-service-not-started` | No |

### Integration Points

- The hub's registration of both subsystems, and the runtime doctor check that reads its records.

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | The optional registration, its reports and its rollback are committed before this work starts | On 2026-12-22 they are uncommitted, and the engine changed twice while this spec was written | Read the engine and the hub again at design time | unvalidated |
| A-2 | L2TP works with fewer listeners than the configuration names | A dial chooses among running reactors. Not every reader of the configured listener list was read. The reload's check of dial targets counts every configured listener as bound | Census every reader of that list at design time | unvalidated |
| R-1 | A reload applies one listener's settings to another | Today the pair is made by position | Match by configured name; AC-3 | open |
| R-2 | A reload panics on a PPPoE interface that is configured but down | Read in `prepareAddedServers` and `swapServers`, not run | Keep the set of interfaces that are down; AC-6, AC-7 | open |
| R-3 | An operator does not see that a listener is missing, because the service looks healthy | A partly bound listener set reported as applied is a known class (`plan/journal/listener-set-partly-bound-reported-as-applied.md`) | AC-1 and AC-5 require the finding for each endpoint | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze start`, two L2TP servers, one address not on the host | → | L2TP start, engine, hub report | `l2tp-one-listener-down` |
| `ze start`, two PPPoE interfaces, one absent | → | PPPoE start, engine, hub report | `pppoe-one-interface-down` |
| `ze signal reload` after the interface appears | → | PPPoE reload, report cleared | `pppoe-down-interface-returns` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | `ze start` with two L2TP servers, and the address of one is not on this host | An L2TP peer sets up a tunnel through the other server. `show l2tp listeners` lists only the bound one. The log and `ze doctor` name the server entry that is down, its address, the cause, and the fix, which includes a restart |
| AC-2 | As AC-1, then a dial to a peer that only the down server could reach | The dial is refused with an error that names the peer and the listeners that are available. Dials that the bound server can reach work |
| AC-3 | As AC-1, then a commit that changes a live L2TP setting | The commit is accepted, each running listener gets the settings of its own entry, existing tunnels stay up, and the finding for the down server remains |
| AC-4 | `ze start` with L2TP servers of which none can bind | L2TP stays down as a whole. Ze and its other services run, as today |
| AC-5 | `ze start` with two PPPoE interfaces, one absent | A client on the other interface gets a session. The log and `ze doctor` name the interface that is down, the cause and the fix |
| AC-6 | As AC-5, the interface appears, then `ze signal reload` | PPPoE serves a client on that interface with no restart. Its finding is gone. The sessions on the other interface were not interrupted |
| AC-7 | As AC-5, then a commit that deletes the down interface | The commit is accepted, the finding is gone, and the sessions on the other interface were not interrupted |
| AC-8 | As AC-5, then a commit or reload whose PPPoE block still cannot be served | It is refused as a whole and names the interface and the fix. Every running interface keeps its previous settings and its sessions. The finding remains |
| AC-9 | As AC-5, the interface appears, then a commit that would start it, and a later step of that commit fails | The commit is undone. The other interface keeps its previous settings and its sessions. `ze doctor` reports the returned interface if and only if it does not serve (open point 7) |
| AC-10 | `ze start` with PPPoE interfaces of which none can be prepared, or a failure that concerns the whole subsystem | PPPoE stays down as a whole. Ze and its other services run, as today |
| AC-11 | Two endpoints of one subsystem are down, and one comes back | Only the finding of the endpoint that came back is cleared |
| AC-12 | As AC-1, then a commit that deletes the down L2TP server | The commit is accepted, the finding is gone with no restart, because nothing is left to start, and existing tunnels stay up |

## 🧪 TDD Test Plan

### Unit Tests

| Test | Validates | Status |
|------|-----------|--------|
| `TestL2TPStartKeepsBoundListenersWhenOneDoesNotBind` | AC-1. Red today: every listener is closed | |
| `TestL2TPDialSkipsListenerThatIsDown` | AC-2 | |
| `TestL2TPReloadMatchesListenersByName` | AC-3, R-1, with the first configured listener down | |
| `TestL2TPStartRefusedWhenNoListenerBinds` | AC-4 | |
| `TestL2TPReloadDeletesListenerThatWasDown` | AC-12 | |
| `TestPPPoEStartServesPreparedInterfacesWhenOneIsAbsent` | AC-5. Red today: every lease is closed | |
| `TestPPPoEReloadStartsInterfaceThatWasDown` | AC-6, R-2 | |
| `TestPPPoEReloadDeletesInterfaceThatWasDown` | AC-7, R-2 | |
| `TestPPPoEReloadRefusedLeavesRunningInterfacesUnchanged` | AC-8 | |
| `TestPPPoERollbackReportMatchesServedInterfaces` | AC-9 | |
| `TestPPPoEStartRefusedWhenNoInterfaceIsPrepared` | AC-10 | |
| `TestEngineReportsSubsystemRunningWithEndpointDown` | the engine passes the report on, with a subsystem that has no protocol | |
| `TestEndpointReportClearsOneEndpointOnly` | AC-11 | |

### Functional Tests

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `l2tp-one-listener-down` | `test/l2tp/` | AC-1 and AC-3: one address of the host and one RFC 5737 address; the peer connects, and `ze doctor` names the other | |
| `pppoe-one-interface-down` | `test/pppoe/` | AC-5 and AC-8: one interface present, one absent | |
| `pppoe-down-interface-returns` | `test/pppoe/` | AC-6 and AC-7 | |

No interop test is planned: no packet that Ze sends or accepts changes.

## Subsystems changed

- `internal/component/l2tp` - start with the listeners that bind, match a listener by its configured name, and report those that are down
- `internal/component/l2tp/pppoe` - start with the interfaces that can be prepared, and keep the set of those that are down for the next reload
- `internal/component/engine` - carry the report of an endpoint that is down, and restore it on a rollback
- `pkg/ze` - only if the chosen shape changes the subsystem contract
- `cmd/ze/hub` - one report per endpoint, on the existing record

### Integration Checklist

- [ ] YANG and CLI grammar: no new leaf or command is planned
- [ ] Doctor: the existing `doctor-service-not-started` finding, one per endpoint

### Documentation Update Checklist

- [ ] The pages of "Required Reading" that describe the start of L2TP and PPPoE
- [ ] `./le spec citation anchors spec <this spec>` for claims on the changed code

### Public Pages

| Surface | Page, or `none: <search run>` | What the fix makes wrong or missing |
|---------|-------------------------------|-------------------------------------|
| Feature declaration (`features/`) | none: searched `features/l2tpv2-bng.md` and `features/pppoe-access.md` for start, bind and down | |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/l2tp.md`, `docs/guide/pppoe.md` | Both say that the subsystem stays down as a whole when one endpoint fails |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | to search at design time | |
| Comparison (`docs/comparison.md`, `website/compare/`) | to search at design time | |
| Wiki, updated by the wiki sync | to search at design time | |

## Design presentation

The design is open. This is an outline for the design phase, not a decision.

### What changes

- A start tries every endpoint and keeps those that work. It refuses only when none works or when the failure concerns the whole subsystem.
- L2TP knows each listener by its configured name. PPPoE remembers which configured interfaces are down.
- The subsystem gives the engine the endpoints that are down. The engine passes them to the hub, which reports each on the existing record.
- A reload prepares each PPPoE interface that is down together with the added ones. If one cannot be served, the reload is refused and nothing changes.
- A down L2TP listener comes back at a restart, because L2TP listeners change only at a restart today.

### Before and after

- **Before:** two L2TP servers, one with an address that is not on the host: no L2TP at all.
- **After:** the server with a good address serves, and `ze doctor` names the other.

### Alternatives set aside

- Refuse the start of the subsystem as a whole, as today: under the reading above, the ruling forbids it.
- One engine subsystem per listener or interface: PPPoE shares one discovery socket and L2TP shares its observer and kernel backend, so the endpoints are not independent subsystems.

### Documents departed from

To be judged in the design phase. `docs/architecture/l2tp/bng-5-pppoe.md` says that a failed preparation closes every unpublished lease, and this work changes that.

### Choices for Thomas

None is put to him yet. The design phase must close these open points, and ask him only what the ruling does not answer:

1. **The shape of the partial answer.** A new form of the start answer in the public subsystem contract, or a separate report beside it.
2. **Which failure belongs to one endpoint.** A failed bind and an absent interface do. For L2TP, the steps after the bind (kernel worker, PPP driver, reactor) are per listener in the code, but their cause can concern the whole host.
3. **Two PPPoE interfaces that conflict.** When they are in different network namespaces, or are two names of one Linux interface, which one stays down. The choice must not depend on the order in which Ze reads them.
4. **An unrelated commit while a PPPoE interface is still down.** Under the ruling it is refused, because the PPPoE block still cannot be served (AC-8). The operator must then delete the interface or bring it back before any other commit. That is today's rule for a PPPoE that is down as a whole.
5. **L2TP on reload.** L2TP accepts a commit with a warning when a listener needs a restart. Decide if that stays for one down listener, as AC-3 assumes, given that the ruling refuses a reload that cannot be served.
6. **One finding for a PPPoE interface that is down.** This spec uses `doctor-service-not-started`. AC-78 of the access-security doctor spec plans `doctor-pppoe-interface-not-started`.
7. **An interface that came back in a commit that is then undone.** The restored configuration still names it, and it can now be served. Decide if it stays up, or goes down as the engine does today for a whole subsystem.

## Implementation Steps

1. **Phase: Design** -- close the open points, write `## Design documents`, and present the design.
2. **Phase: Report** -- the engine and the hub carry one report per endpoint.
3. **Phase: L2TP** -- failing tests first, then start, dial and reload with a listener down.
4. **Phase: PPPoE** -- failing tests first, then start, reload and rollback with an interface down.
5. **Phase: Documents** -- the guides and the architecture pages.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `plan/journal/one-members-bad-input-fails-every-member.md` | 2026-12-22 | L2TP listeners and PPPoE interfaces at start |

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by the main thread for each subsystem changed: `./le test unit pkg path <dir>/`, `./le go lint run scope "<dir>"`, and the `l2tp` and `pppoe` suites with `./le test functional <suite>`
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete the `/ze-review` gate, land Commit A + Commit B
