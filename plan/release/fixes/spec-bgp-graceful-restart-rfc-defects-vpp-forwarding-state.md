# Spec: bgp-graceful-restart-rfc-defects-vpp-forwarding-state

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P1 |
| Subsystem | forwarding |
| Release reason | VPP is a data plane of the first release. After a planned restart of Ze the neighbors of a router with VPP drop its routes, although VPP may still forward them. Until BGP has selected its routes again, a route of another protocol replaces the BGP route in VPP, which breaks RFC 4724 Section 4.1 |
| RFC gaps | RFC4724-4.1-1 |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-31 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Split on 2026-12-30 out of `spec-bgp-graceful-restart-rfc-defects` ("the parent"), whose
Known Limitations name it.

**Who meets it.** An operator of a router with VPP on a host with systemd, at
`ze request restart`.

**What happens today.**

1. Ze stops. It closes its connection to VPP and leaves the process alone, and `fib-vpp`
   flushes nothing. VPP goes on forwarding by the routes it has.
2. Ze starts again, connects to the same VPP and opens its BGP sessions. The Forwarding
   State bit of IPv4 and IPv6 unicast is clear in each OPEN.
3. RFC 4724 Section 4.2 makes each neighbor remove the routes of Ze at once. They come back
   when Ze has sent them again.
4. With `fib-vpp` as the only FIB writer, the stop records no BGP route and the start puts
   none back. Until BGP has selected its routes, a route of another protocol for the same
   prefix, such as OSPF or IS-IS, therefore replaces the BGP route in VPP.

**The bit alone.** That the bit is clear breaks no requirement. RFC 4724 Section 4.1 lets Ze
set it only "if the forwarding state has indeed been preserved", and Ze does not check what
VPP kept. The cost is traffic that leaves a path that still works.

**The routes in VPP.** Step 4 does break a requirement. RFC 4724 Section 4.1: "When the
Restarting Speaker restarts, it MUST retain, if possible, the forwarding state for the BGP
routes in the Loc-RIB". A VPP that keeps its routes while Ze restarts makes that possible, so
the MUST holds there. Child 1 fixed another breach of it on VPP: 30 seconds after the start Ze
removed every route not learned again, although BGP still deferred its selection.

**The kernel FIB alone has a gap of the same kind.** It needs no VPP. Read on 2026-12-31, not
run. The start asks the kernel once which recorded routes it holds (`Start.judge`,
`internal/component/bgp/retainedroutes/start.go`): for the default instance before any plugin
runs, so before the start applies its interfaces, and for the named instances after that. When
the kernel loses a route later, because an interface is set down or deleted, nothing in Ze
notices:

- The stale path stays the best one, and the system RIB programs nothing for it
  (`retainedByKernel`). `fib-kernel` repairs only the routes that it installed in this run.
- A worse OSPF, IS-IS or static route for the prefix stays hidden, and the BGP route does not
  come back with the interface. This lasts until BGP has selected, 120 seconds at most by
  default.
- A later OPEN can still set the bit of the family (`forwardingStateKept`), because the count
  of lost routes is final after the start. The VRF device of a named instance is checked for
  each OPEN, and its routes are not.

**The goal.** After a planned restart Ze asks VPP which of the recorded routes it still
holds. It keeps those in VPP against the routes of other protocols until BGP has selected, and
it sets the bit for a family when VPP kept all of them. A neighbor of a router with VPP then
sees what a neighbor of a router with the kernel FIB sees.

**What stays of `RFC4724-4.1-1`.** Its row in `standards/rfc/short/rfc4724.md` names more
cases, with every FIB writer, such as a start after a crash or SIGTERM. This spec does not
change them. The row stays partial while they stand, so the closure of this spec needs another
open spec that names the id. `plan/release/fixes/spec-bgp-graceful-restart-flowspec-rules.md`
is one.

**Contracts**

| Contract | Source |
|----------|--------|
| The bit is set for a family only when each FIB writer that runs and declares the family claims to keep it, and still holds every recorded route of it | The parent, "The rule for F" |
| A writer makes the claim with `PreservesForwardingState` and proves it with `HoldsForwardingState`, in its own registration. BGP names no writer | `internal/component/plugin/registry/registry.go` |
| The answer comes from VPP, and not from the memory of a running engine. The question changes nothing in VPP | The same |
| A question that VPP does not answer clears the bit. It never sets it | RFC 4724 Section 4.1 |
| After a planned restart beside a VPP that kept running, an OSPF, IS-IS or static route does not replace, before BGP has selected, a BGP route for the same prefix that VPP still holds. A route that is ranked better than BGP still wins at once, as with the kernel | RFC 4724 Section 4.1 (`RFC4724-4.1-1`): "it MUST retain, if possible, the forwarding state for the BGP routes in the Loc-RIB". The kernel model: `docs/guide/graceful-restart.md`, "The Routes Ze Keeps While It Restarts" |
| A VPP that Ze spawned as its child stops with Ze, so nothing is claimed for it | `stopAndCleanupActive`, `internal/component/vpp/lifecycle.go` |
| A VPP that was restarted or replaced since the stop holds nothing of the last run | The rule on the boot of the kernel, for a VPP process |
| The start of BGP waits for VPP for a limited time | To be decided |

**Open questions**

- BGP asks a writer before any plugin has started. Can the question reach VPP then, and how
  long may it hold up the start?
- What says that VPP is the process of the last run? The record of the stop carries the boot
  identity of the kernel, which says nothing of VPP.
- Does VPP still forward during the restart and after it: do its interfaces, neighbors and
  tables stay when the new Ze applies its configuration? This was not read or run.
- How long does it take to list a full table, and can the answer be limited to the recorded
  routes?
- What does a route count for when `fib-vpp` steers it with SRv6 or pushes a label?
- With `fib { kernel { } vpp { } }` both writers declare the families. Is the claim of both
  the right rule there, or does the traffic of the neighbors enter VPP alone?
- The same configuration, where VPP stops with Ze (on the appliance, in a container), loses
  traffic today. The kernel still holds the recorded routes, so the start puts them back as
  stale candidates (`ForwardingStateHeld` asks `fib-kernel` alone). The system RIB programs
  none of them (`retainedByKernel`, `internal/component/sysrib/stale_winner.go`), and the
  OSPF, IS-IS or static route of the same prefix loses to them. The new VPP then has no route
  for the prefix until BGP has selected, 120 seconds at most by default. Found on 2026-12-31
  by the closing review of child 1 (d1-8), read and not run. Must a route count as held only
  when each writer that runs holds it, or must a stale winner be programmed in a plane that
  lost it? One repair could answer this and the gap of the kernel FIB alone (Task): ask the
  planes again while the wait runs, and act on each recorded route that one of them lost. What
  starts that question (an interface event, a route that the kernel reports as removed, a
  timer), and does a lost route give way to the other protocol or get installed again?
- A FIB plugin that is given both in a `fib` block and with `--plugin`, and that the start
  left off because it does not fit `interface { backend }`, still counts as a writer that the
  start loads (`FIBWritersThatWillRun`). After an edit of the backend between stop and start,
  the bit can then be 1 for the kernel routes of the last run. How does the start leave such a
  writer out of its answer? The parent hands this over (its Known Limitations).

`plan/release/fixes/spec-vpp-failure-lifecycle.md` covers a VPP that is lost while
Ze runs, and keeps the bit clear there. It does not cover a restart of Ze.

## Required Reading

- `ai/doors/system.md`, `internal/plugins/fib/README.md`, `internal/component/bgp/README.md`
- `docs/architecture/fib/README.md`, "The routes the kernel still holds"
- `docs/architecture/fib/fib-vpp-route-ownership.md`, "The sweep"
- `docs/guide/graceful-restart.md`, "The Two Bits Ze Sets at Connection Time"
- `docs/research/vpp-deployment-reference.md`, "Design decisions"
- `standards/rfc/short/rfc4724.md`, `standards/rfc/short/rfc9494.md`

## Current Behavior (MANDATORY)

Read on 2026-12-30, not run:

- [ ] `internal/plugins/fib/vpp/register.go` - the registration declares IPv4 and IPv6 unicast and has neither function. Each writer runs without a flush at the stop
- [ ] `internal/component/vpp/lifecycle.go` - `stopAndCleanupActive` kills a VPP only when Ze spawned it. `startSystemdVPPInstance` connects to a VPP that runs already
- [ ] `internal/component/plugin/registry/forwarding_held.go` - `PreservedFamilies`, `WritersLosingFamily`
- [ ] `internal/component/bgp/reactor/peer_gr_flags.go` - `forwardingStateKept`

## Existing Mechanisms (MANDATORY)

To be completed at design. Known today:

| Mechanism | Where | This spec |
|-----------|-------|-----------|
| The claim and the proof of a FIB writer | `PreservesForwardingState`, `HoldsForwardingState`, `internal/component/plugin/registry/registry.go` | Extends: `fib-vpp` gives both |
| The record of the stop and the put-back of the start, which hold a prefix against another protocol until BGP has selected | `Record`, `internal/component/bgp/retainedroutes/record.go`; `putBack`, `internal/component/bgp/retainedroutes/start.go` | To be decided: both already run when a writer claims to keep its routes |
| The listing of the routes under the source `ze-fib-vpp` | `markStale`, `internal/plugins/fib/vpp/routesource.go` | To be decided: it already reads what a previous run left |
| The listing of the kernel | `internal/plugins/fib/kernel/forwarding_held.go` | Does not apply: another plane. It is the model of the answer |
| The identity of the VPP process | `internal/component/vpp/process_identity.go` | To be decided |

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

- VPP kept every recorded route.
- VPP lost one.
- VPP was restarted or replaced.
- VPP does not answer.
- Ze spawned VPP.
- Both FIB writers run.
- After a planned restart beside a VPP that kept running, an OSPF, an IS-IS and a static
  route for the prefix of a BGP route that VPP still holds, each ranked below BGP, do not
  replace the BGP route in VPP before BGP has selected. A test tagged `RFC4724-4.1-1` offers
  the competing route during the deferral. For a recorded route that VPP lost, the competing
  route goes into VPP at once.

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

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `value-computed-once-never-refreshed.md` | 2026-12-31 | `Start.judge` asks the kernel once, so a route lost during the wait is not noticed |

## Checklist

- [ ] Tests written
- [ ] Tests FAIL before the change
- [ ] Tests PASS after the change
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path` on each package the design names, and its functional tests
