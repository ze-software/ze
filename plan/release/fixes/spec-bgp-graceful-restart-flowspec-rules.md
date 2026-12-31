# Spec: bgp-graceful-restart-flowspec-rules

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P1 |
| Subsystem | forwarding |
| Release reason | FlowSpec filters are a feature of the first release. A planned restart of Ze removes them until BGP has selected the FlowSpec family again, so an attack that they drop passes meanwhile. That breaks RFC 4724 Section 4.1 |
| RFC gaps | RFC4724-4.1-1 |
| Depends | `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects.md`, for the rule that sets the Forwarding State bit and for the record that a stop writes |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-31 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Split on 2026-12-31 out of `spec-bgp-graceful-restart-rfc-defects` ("the parent").

**Who meets it.** An operator whose router drops an attack by FlowSpec rules, at
`ze request restart`. The attack passes until the rules are back.

**What happens today.** Read in the code, never run:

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

**Open questions**

- The bridge applies the table again after each rule that it gets. The first selected rule
  would then replace the whole kept table. What tells the bridge that BGP has passed on every
  selected rule of a family?
- One table holds the IPv4 and the IPv6 rules, and the deferral of the two families can end at
  different times. How do the kept rules of one family stay while the other is replaced?
- What do the kept rules come from: the table in the firewall, or a record that the stop
  writes? The record of the parent holds IPv4 and IPv6 unicast routes alone.
- A unicast route authorizes a FlowSpec rule. What happens to a kept rule when that route is
  gone after the restart, or when it comes back later than the rule?
- What happens to a rule with a rate limiter or a counter? Does it go on with its state, and
  can the selected rule take the place of the kept one without a reset?
- What does the VPP firewall backend keep, when VPP runs on and when Ze spawned it? Which
  FlowSpec rules does it hold, and can Ze read them back?
- `flush-on-shutdown true` says that an orderly stop leaves no table behind, and a planned
  restart is an orderly stop. Does the wish of the operator hold at a planned restart too?
  The firewall engine does not tell the two stops apart today. The YANG description of the
  leaf and `docs/guide/firewall.md`, "Clean-shutdown teardown", say that it is unrelated to
  graceful restart. Both texts need a correction with the design.
- The next start can fail or never come after a planned stop. Who removes the kept rules then?
- The next start can have a configuration without the FlowSpec bridge. Who removes the kept
  rules then?
- The kernel boots again between the stop and the start, or another program changed the table.
  How does Ze see it?
- `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, Rule 4, gives the
  FlowSpec bridge a sweep at each start. How does a start after a planned restart keep the
  table, while the sweep still ends an old rule after a crash?

**Not in this spec.** The same stop removes the tables of the other owners: `firewall`,
`control-plane-protection` and policy routing. Whether they stay over a planned restart is a
neighboring question.

## Required Reading

- `ai/doors/system.md`, `internal/component/firewall/README.md`, `internal/plugins/flowspec-firewall/README.md`, `internal/component/bgp/README.md`
- `docs/architecture/firewall/README.md`
- `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, Rule 3 and Rule 4
- `docs/architecture/firewall/fw-6-firewall-vpp.md`
- `docs/guide/flowspec-protected-router.md`
- `docs/guide/graceful-restart.md`, "The Two Bits Ze Sets at Connection Time" and "The Routes Ze Keeps While It Restarts"
- `standards/rfc/short/rfc4724.md`, `standards/rfc/short/rfc8955.md`

## Current Behavior (MANDATORY)

Read on 2026-12-31, not run:

- [ ] `internal/component/firewall/engine.go` - `runEngine` calls `flushOnStop` after an orderly stop when `FlushOnShutdownEnabled` says yes. When the daemon stops, `flushOnStop` calls `FlushAllTables`, which takes the tables of every owner. `extractFlushOnShutdown` answers true when the leaf is absent
- [ ] `internal/plugins/flowspec-firewall/engine.go` - `runEngine` calls `clearStaleRules` in its first `OnConfigure`, before it subscribes to the rules. The function claims the table `ze_flowspec` with an empty one and then withdraws it
- [ ] `internal/plugins/flowspec-firewall/state.go` - `tableOf` builds one `inet` table from the rules of both families
- [ ] `internal/plugins/flowspec-firewall/selected.go` - `handleSelected` applies the table after each rule
- [ ] `internal/component/bgp/plugins/rib/rib_flowspec_validation.go` - `reconcileFlowSpecs` skips each family whose selection is deferred, so a rule of it has no verdict and is not published
- [ ] `internal/component/bgp/retainedroutes/record.go` - `recordFamilies` holds IPv4 and IPv6 unicast alone

## Existing Mechanisms (MANDATORY)

To be completed at design. Known today:

| Mechanism | Where | This spec |
|-----------|-------|-----------|
| The flush of the tables at an orderly stop | `flushOnStop`, `internal/component/firewall/engine.go` | To be decided: it takes the FlowSpec table too |
| The removal of the table of the last run | `clearStaleRules`, `internal/plugins/flowspec-firewall/engine.go` | To be decided: it runs at each start |
| The claim and the proof of a FIB writer | `PreservesForwardingState`, `HoldsForwardingState`, `internal/component/plugin/registry/registry.go` | To be decided: the question names a route by prefix and table, which names no FlowSpec rule |
| The record of the stop and the put-back of the start | `Record`, `internal/component/bgp/retainedroutes/record.go`; `putBack`, `internal/component/bgp/retainedroutes/start.go` | To be decided |
| The deferral of the selection of each family, and its limit | `isDeferred`, `internal/component/bgp/plugins/rib/selection_deferral.go`; `DeferralBound`, `internal/component/bgp/reactor/deferral_bound.go` | To be decided: its end is when the kept rules give way |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
`ze request restart`, and the start that follows it.

### Transformation Path
To be written at design.

### Boundaries Crossed
To be written at design.

### Integration Points
To be written at design.

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| To be designed | → | To be designed | To be designed |

## Acceptance Criteria

To be written at design. At least:

- Traffic that a FlowSpec rule drops is dropped without a gap from before
  `ze request restart` until after the selection of the family. A test tagged
  `RFC4724-4.1-1` sends that traffic during the deferral.
- A rule that nobody announced again goes when the family is selected.
- A rule comes back with another action.
- No peer comes back: the kept rules go at the bound.
- One FlowSpec family is selected before the other.
- The unicast route that authorizes a rule does not come back.
- The table is gone or changed at the start: the bit is clear.
- The firewall does not answer: the bit is clear.
- The next start has no FlowSpec bridge.
- `flush-on-shutdown` true and false.
- The VPP firewall backend.

## Risks & Assumptions

To be written at design.

## 🧪 TDD Test Plan

### Unit Tests

| Test | Validates | Status |
|------|-----------|--------|
| To be designed | To be designed | |

### Functional Tests

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| To be designed | To be designed | To be designed | |

## Subsystems changed

To be decided at design.

## Implementation Steps

To be decided at design.

## Checklist

- [ ] Tests written
- [ ] Tests FAIL before the change
- [ ] Tests PASS after the change
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path` on each package the design names, and its functional tests
