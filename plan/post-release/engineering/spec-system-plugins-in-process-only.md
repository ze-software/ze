# Spec: system-plugins-in-process-only

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | daemon |
| Release reason | Thomas ruled on 2026-11-30 (voice-transcribed: "make this a post release fix") that choice C-1 of `plan/post-release/features/spec-doctor-coverage-14-system-plugins.md`, the 18 system plugins that work only in the daemon's process, leaves the first release; its acceptance criterion (AC-1 there), its two `departs` rows, its "Documents departed from" entries and the choice moved here whole |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-18 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Eighteen system plugins work only when they run inside the daemon's process,
and know it only in their own code: anomaly-detect, anomaly-observe,
anomaly-shape, ddos-detect, ddos-observe, ddos-flowspec, ddos-local,
ddos-flowtriq, as112, dhcpserver, cos, connected, flow-export,
flowspec-firewall, kernel, mrt, vrrp and traffic-usage (the list of A-6 of
`spec-doctor-coverage-14-system-plugins`). Each reaches daemon state by a
same-process Go call (the interface plugin's registries, the trafficstat
tracker, the event bus only an in-process spawn configures), which reaches a
disconnected copy when the plugin is forked (`ai/doors/system.md`, "A plugin
can run in another process").

Spec 14 summarised them as eight that refuse to run forked through
`IsInternal()` and four that run inert. Re-read at the producer on 2026-11-30,
the `IsInternal()` branches of the eight plugins spec 14 named behave as
follows:

| Plugin | What it does when forked | Producer |
|--------|--------------------------|----------|
| as112, dhcpserver, flow-export, traffic-usage, vrrp | logs an Error line and exits 1, refusing to start | the `!p.IsInternal()` branch of each run function in its `register.go` |
| cos | Warns and runs; dynamic per-interface QoS map updates never apply | `warnIfExternal`, `internal/plugins/cos/register.go` |
| ddos-detect | Warns under `doctor-ddos-detect-blind` and runs; the detector never receives a rate signal | `warnIfExternal`, `internal/plugins/ddos/detect/register.go` |
| static | Warns and runs; interface next-hops fail | `warnIfExternal`, `internal/plugins/static/register.go`; static is not one of the 18, and spec 14 A-6 counts it forkable |

Of the rest of the 18, ddos-flowspec falls back to a process-local event bus
when forked (`loadBus`, `internal/plugins/ddos/flowspec/register.go`), and
connected, kernel, mrt, flowspec-firewall, anomaly-detect, anomaly-observe,
anomaly-shape, ddos-observe, ddos-local and ddos-flowtriq carry no
`IsInternal()` branch: spec 14 records connected, kernel, mrt and
flowspec-firewall as running inert forked (slices A13 to A15; A-1 here).

The owed fix is to choose, then implement, one of two answers for all 18
(choice C-1): declare each in-process only through
`Registration.RunsInProcessOnly`, so `ze doctor` and config validation name
the fault before start and the two doors are corrected to state the
exception; or make each one work forked through the boundaries the doors
require.

### Today's limit declared, 2026-12-18 (C-1 stays open)

The work that makes GitHub CI green set `Registration.RunsInProcessOnly` on
plugins whose CLI handler returned at once, so that a forked start ended
without a word. With the field set, `process separate` is refused with a fix
line, and `ze doctor` reports an `external` block that runs the plugin. A
commit does not refuse `external { run "ze plugin mrt"; }`: the process exits 1
there, and since d108405a3e the daemon log gives the problem, the reason and the
`internal` endpoint to write.

This states the limit Ze has today. It is not Thomas's answer to C-1: option
(b) stays open, and a plugin later made to work forked drops its declaration in
the same work. That work corrects neither door, so option (a) is not complete
either.

The registrations below were read in the checkout on 2026-12-18. They land with
that work's own commit, not with this record.

| Plugins | State |
|---------|-------|
| anomaly-detect, anomaly-observe, anomaly-shape, ddos-detect, ddos-observe, ddos-local, as112, dhcpserver, flow-export, flowspec-firewall, mrt, traffic-usage | declared; these are 12 of the 18 |
| bgp, firewall, interface, traffic, policy, iface-dhcp, iface-ra, imageserver, tftpserver | declared in the same work; outside the 18 |
| ddos-flowtriq | not declared; one of the 18. It gained a real CLI handler, and forked it still has no event bus until `plan/release/fixes/spec-plugin-event-bus-across-the-process-boundary.md` lands |
| vrrp | declared in 73a49a3e88; one of the 18 |
| ddos-flowspec, cos, connected, kernel | not declared, unchanged by that work; 4 of the 18 |
| ike | declared by Thomas's decision of 2026-12-18 (C-1); outside the 18 |

## Required Reading

- [ ] `ai/doors/system.md` - a plugin can run in another process
  → Constraint: "Code that only works internal is broken." Option (a) departs from it (Design documents)
- [ ] `ai/doors/system-plugins.md` - Boundaries
  → Constraint: "Every plugin here can run in another process." Option (a) departs from it
- [ ] `ai/doors/plugin-infra.md` - both transports, `./le mock plugin-external`
  → Constraint: every feature works over both transports; a forked plugin never gets `DirectBridge`
- [ ] `docs/architecture/plugin/plugin-system.md` - "The process boundary", "Communication patterns"
  → Constraint: the EventBus, DirectBridge and the text command dispatcher are the boundaries that survive a process split
- [ ] `plan/post-release/features/spec-doctor-coverage-14-system-plugins.md` - the doctor checks of these plugins
  → Constraint: every runtime check of these plugins is a Stage 1 `runtime` declaration answered by `OnDoctorCheck` (its AC-2), so either option leaves spec 14's checks as they are

## Current Behavior

**Source files read:**
- [ ] `internal/plugins/as112/register.go`, `internal/plugins/dhcpserver/register.go`, `internal/plugins/flowexport/register.go`, `internal/plugins/trafficusage/register.go`, `internal/plugins/vrrp/register.go` - each run function refuses to start when `p.IsInternal()` is false
- [ ] `internal/plugins/cos/register.go`, `internal/plugins/ddos/detect/register.go`, `internal/plugins/static/register.go` - `warnIfExternal` Warns and the plugin runs on
- [ ] `internal/plugins/ddos/flowspec/register.go` - `loadBus` hands a forked plugin a process-local bus
- [ ] `internal/component/plugin/registry/registry.go` - `Registration.RunsInProcessOnly`. At 49a304db42 (2026-12-18) `l2tp` `pool`, `bgp-epe`, the BGP-LS export plugin, the firewall WireGuard plugin and two test plugins set it; the registrations added since are under Task, "Today's limit declared"
- [ ] `internal/component/plugin/doctor/check_external.go` - `checkExternalInProcess` reports `doctor-plugin-external-unsupported` for a forked block whose registration sets the field
- [ ] `internal/component/plugin/process/process.go` - refuses `process separate` for a registration that sets the field

**Behavior to preserve:**
- every one of the 18 plugins works as it does today when it runs internal, its default
- spec 14's doctor checks and codes of these plugins

**Behavior to change:**
- a forked copy of one of the 18 either is refused before start with `doctor-plugin-external-unsupported` (option a) or works (option b); none runs inert or degraded with no doctor row

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| In-process-only declaration | `Registration.RunsInProcessOnly` (`internal/component/plugin/registry/registry.go`), read by the `plugin-external-in-process` check (`checkExternalInProcess`, `internal/component/plugin/doctor/check_external.go`, code `doctor-plugin-external-unsupported`) and by the separate-process start (`internal/component/plugin/process/process.go`) | exists since commit 4e7c1d25fa (`spec-doctor-coverage-12-plugin-infra`); the plugins that set it are under Current Behavior and Task, "Today's limit declared" | option (a) extends it: each of the 18 registrations sets the field, and no check of its own is built; option (b) does not use it |
| Per-plugin `IsInternal()` branches | the run functions in the table under Task | refuse, warn, or fall back to a local bus, each in its own words | option (a) replaces the refusals and warnings with the declared field (`ai/rules/no-layering.md`); option (b) deletes each branch once its plugin works forked |
| Process-boundary paths | the EventBus, DirectBridge, the text command dispatcher (`plugin-system.md`, "Communication patterns") | carry the same protocol internal and forked | option (b) extends them: each same-process call of the 18 moves onto one of them; option (a) does not apply |
| Boundary heuristic | `./le plugin boundary check` | flags known same-process calls | option (b) uses it to find each call; option (a) does not apply |
| External-mode proof | `./le mock plugin-external <name>` | runs a registered engine through real TLS connect-back | option (b) proves each plugin forked with it; option (a) does not apply |

## Design documents

Skeleton: the two rows below moved from spec 14. The verdicts on the decision rows of the pages `./le spec design documents spec plan/post-release/engineering/spec-system-plugins-in-process-only.md` derives (core-design, tls-listeners, plugin-system, api/commands, testing/interop on 2026-11-30) are owed when the design phase starts.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the system door every change respects | "Code that only works internal is broken." | departs | under option (a), the same departure: the 18 plugins keep code that only works internal and declare it, rather than being made to work forked. On approval the implementation states the declared exception on this page beside the statement. Option (b) agrees with it |

## Data Flow

### Entry Point
- `bus { endpoint <name> { external { ... } } }` or `process separate` for one of the 18 plugins

### Transformation Path
1. Option (a): `ze doctor` reports `doctor-plugin-external-unsupported` from `checkExternalInProcess`, and the process manager refuses to start the plugin as a separate process
2. Option (b): the plugin starts forked and reaches daemon state through the bus, DirectBridge or a command

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Registration to doctor and process start | `Registration.RunsInProcessOnly` read in the daemon process | Yes: `l2tp` `pool` sets it today |
| Forked plugin to daemon state | the EventBus, DirectBridge or the command dispatcher | No |

### Integration Points
- option (a): `Registration.RunsInProcessOnly` in each of the 18 registrations
- option (b): each plugin's same-process call, replaced by a boundary call

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | connected, kernel, mrt and flowspec-firewall run inert when forked, and the six other plugins without an `IsInternal()` branch also depend on same-process state | spec 14 slices A13 to A15; no `IsInternal()` branch in their `register.go` | each plugin run under `./le mock plugin-external <name>` before C-1 is put to Thomas | unvalidated |
| R-1 | Option (b) for one plugin needs a new engine op or bus event | the same-process calls name interface registries and the trafficstat tracker | the design phase lists each call and its boundary replacement; a plugin whose replacement needs a design of its own gets a child spec | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze doctor --json` with `plugin { external mrt }` (option a) | → | child 12 check over the field mrt sets | `test/ui/doctor-plugin-external-unsupported-mrt.ci` |
| each of the 18 plugins started forked (option b) | → | the plugin's boundary calls | one functional test per plugin, run forked |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Choice C-1 | Thomas's decision is recorded in this spec, and the ACs and tests of the option not chosen are deleted |
| AC-2 | Option (a): `plugin { external <name> }` for anomaly-detect, anomaly-observe, anomaly-shape, ddos-detect, ddos-observe, ddos-flowspec, ddos-local, ddos-flowtriq, as112, dhcpserver, cos, connected, flow-export, flowspec-firewall, kernel, mrt, vrrp or traffic-usage | each of these registrations sets `Registration.RunsInProcessOnly` (the `departs` rows under Design documents), so the `plugin-external-in-process` check reports `doctor-plugin-external-unsupported` (error) naming the plugin and why it cannot run forked, with the fix that removes the `external` entry; each plugin's own refusal line (the `IsInternal()` branches) carries the same code; the silent ones (connected, kernel, mrt, flowspec-firewall) refuse to start forked with that line instead of running inert; both doors name the declared exception and the field. A plugin that works forked sets nothing and is never reported |
| AC-3 | Option (b): each of the 18 plugins started forked | it does what it does internal, proven under `./le mock plugin-external <name>`; its `IsInternal()` branch is deleted; `./le plugin boundary check` reports none of its calls |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestExternalUnsupportedDeclared` (`internal/component/plugin/registry/`, a table over the 18 registrations) | AC-2 | |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `doctor-plugin-external-unsupported-mrt` | `test/ui/` | option (a): `external mrt` reported before start | |
| one forked-run test per plugin | `test/plugin/` | option (b): the plugin works forked | |

## Subsystems changed
- `internal/plugins/anomaly` - the detect, observe and shape registrations, or their boundary calls
- `internal/plugins/ddos` - the detect, observe, flowspec, local and flowtriq registrations, or their boundary calls
- `internal/plugins/as112` - registration, or boundary calls
- `internal/plugins/dhcpserver` - registration, or boundary calls
- `internal/plugins/cos` - registration, or boundary calls
- `internal/plugins/connected` - registration, or boundary calls
- `internal/plugins/flowexport` - registration, or boundary calls
- `internal/plugins/flowspec-firewall` - registration, or boundary calls
- `internal/plugins/kernel` - registration, or boundary calls
- `internal/plugins/mrt` - registration, or boundary calls
- `internal/plugins/vrrp` - registration, or boundary calls
- `internal/plugins/trafficusage` - registration, or boundary calls

### Integration Checklist
- [ ] Applicable surfaces checked (YANG, CLI grammar, doctor check, docs) or N-A: option (a) reuses child 12's doctor check and adds no YANG or command

### Documentation Update Checklist
- [ ] Option (a): `ai/doors/system.md` ("A plugin can run in another process") and `ai/doors/system-plugins.md` (Boundaries) name the declared in-process-only exception and `Registration.RunsInProcessOnly`, in the same change
- [ ] Updated any doc whose `<!-- source: -->` or `// Design:` claim changed (or verified unaffected via `./le spec citation anchors spec plan/post-release/engineering/spec-system-plugins-in-process-only.md`)

## Design presentation

### What changes
- A forked copy of one of the 18 system plugins that work only in process is either refused before start and reported by `ze doctor`, or made to work forked.

### Before and after
- **Before:** `external mrt` starts a forked mrt that, by spec 14's slices, runs inert with no log line; `external cos` runs with dynamic QoS updates off and one Warn line; `external dhcpserver` exits 1 with a line of its own wording.
- **After, option (a):** each is refused before start with `doctor-plugin-external-unsupported`, naming the plugin and the fix. **After, option (b):** each works forked.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| A list of in-process-only plugin names in a check | a list is a central enumeration (`ai/rules/principles.md`); child 12's registration field is declared per plugin |
| Leave each plugin's own `IsInternal()` refusal or warning in place | five wordings of a refusal, two plugins that run degraded, and plugins that run inert, none reported by `ze doctor` before start |

### Documents departed from

| Page | Section | Statement | Why this design departs |
|------|---------|-----------|-------------------------|
| `ai/doors/system-plugins.md` | Boundaries | "Every plugin here can run in another process." | option (a) only: 18 plugins of this door work only in the daemon's process (the table under Task); the design declares that on each registration through `Registration.RunsInProcessOnly`, so `ze doctor` and config validation name the fault, instead of making each one work forked. No owner ruling or approved design introduced the field (`spec-doctor-coverage-12-plugin-infra`, commit 4e7c1d25fa), so this is Thomas's decision. Approved, the door is rewritten in the implementation to name the exception |
| `ai/doors/system.md` | A plugin can run in another process | "Code that only works internal is broken." | option (a) only: the same 18 plugins keep code that only works internal and declare it; approved, the page names the declared exception |

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | The 18 plugins that work only in the daemon's process (moved from `spec-doctor-coverage-14-system-plugins` on 2026-11-30) | (a) declare them in-process only through `Registration.RunsInProcessOnly`, so doctor and config validation report an `external` or `process separate` block, and correct both doors (AC-2, Documents departed from); (b) make each one work forked through the bus, DirectBridge or a command, as the doors require, which is a redesign of each plugin (AC-3) | open: Thomas made it a post-release fix on 2026-11-30 and has not chosen between (a) and (b) for them. Declaring today's limit on some of the plugins (Task, "Today's limit declared") does not choose (a) and leaves (b) open. Decided for one plugin outside the 18 on 2026-12-18: the IPsec engine (`ike`) takes (a) for now. The main session recommended it and Thomas answered yes: the engine runs inside the daemon only and `external { run "ze plugin ike"; }` is refused, because a separate process installs live tunnels that show, clear, health and redistribution do not see (`docs/architecture/ike/ipsec-7-ikev2-engine.md`, "Design decisions") |

## Implementation Steps

1. **Phase: Choose** -- Thomas decides C-1 (AC-1)
2. **Phase: Fix and prove** -- option (a): set the field in the 18 registrations, delete the per-plugin refusals and warnings, correct both doors; option (b): one child spec per plugin whose boundary replacement needs a design of its own

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path <dir>/` and `./le go lint run scope "<dir>"`
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove <spec-path>`)
