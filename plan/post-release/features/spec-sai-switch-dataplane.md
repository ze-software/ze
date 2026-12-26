# Spec: sai-switch-dataplane

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | switch-dataplane |
| Release reason | Forwarding on a switch ASIC is broader platform support. The first release ships the Linux kernel data plane only, and no first-release surface (docs, feature declarations, website, release notes, appliance image) presents a switch-ASIC data plane as supported, by the same reasoning `ai/META-DECISIONS.md`, "Goal and scope", applies to VPP |
| RFC gaps | - |
| Depends | spec-onie-0-umbrella (the ONIE set installs Ze on the switches this data plane drives) |
| Phase | - |
| Handoff | - |
| Updated | 2026-11-28 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

A note, not a design: no design decision is made here.

Thomas, of NOSaic (`Salvaged-silicon/nosaic-switch`), on 2026-11-28
(voice-transcribed): they "have done exactly what I wanted to do when I
started Ze, which is a C daemon using SAI with an API which we can connect
from the Go code". Asked whether to record it as a post-release spec: "You can
take a note on the post-release, yes". That description is his. No agent has
read NOSaic's SAI daemon yet: the one NOSaic row of
`docs/architecture/appliance/onie-installer.md`, "Facts", is about its ONIE
installer.

On a whitebox switch installed through the ONIE set
(`plan/post-release/features/spec-onie-0-umbrella.md`: the Dell S4048-ON and
the Dell S5232F-ON), the front-panel ports are driven by the switch ASIC, and
the ASIC forwards nothing until the vendor's SAI (Switch Abstraction
Interface) library programs it. After an ONIE install the switch is reachable
on its management port only (`spec-onie-0-umbrella.md`, R-4). The ASIC vendor
is known for one machine: ONIE's upstream `dell_s4000_c2338` machine names
`bcm` as its switch ASIC vendor (`onie-installer.md`, "Facts", verified). That
the S4048-ON runs that machine is an unverified row of the same section, and
no row names the ASIC of the S5232F-ON.

The feature has two parts:

1. A small C daemon that links the vendor's SAI library and exposes an API
   Ze's Go code connects to. The vendor's C library stays out of the `ze`
   binary.
2. A Ze data-plane backend that programs the ASIC through that daemon (FIB
   routes, interfaces), as the kernel data plane does today.

### Constraint: clean-room engineering

Ze is built by clean-room engineering against every other implementation of
the same function, NOSaic named among them (`ai/META-DECISIONS.md`, "Code and
dependencies"). For this spec:

- An agent that designs this spec, or writes its design pages and their
  Facts, may read NOSaic's source, SONiC's `syncd` or any other SAI user to
  learn what it does. It records what it learns as behaviour, as Facts rows
  with their source on the design page of the subject, never as copied code.
- An agent that writes or edits Ze's code, tests or YANG for this spec never
  reads that source. It works from this spec and the design pages alone, and
  its brief names none of that source.

### Open questions (for the design phase, not answered here)

| # | Question |
|---|----------|
| Q-1 | SAI licensing and distribution: the vendor SAI library is a binary blob under the vendor's terms. Who may ship it, in which artifact (appliance image, package), and does the daemon link it or load it at run time? |
| Q-2 | Which SAI version the daemon is written against, and how a vendor library of another version is refused |
| Q-3 | The API between the daemon and Ze: gRPC, Ze's own plugin process protocol (`docs/architecture/api/process-protocol.md`), or another, and where its schema is declared |
| Q-4 | Process supervision: who starts, watches, kills and restarts the daemon, and what Ze does to its interfaces and routes while the daemon is down (the VPP rows of Existing Mechanisms below are the precedent to weigh) |
| Q-5 | Which ASICs first, after the ASIC of each target switch is read on the unit |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`, `ai/doors/forwarding.md`, `ai/doors/plugin-infra.md`, `ai/doors/appliance.md`
  → Constraint: a backend registers from its own `init()` and is discovered; no switch, table or help string elsewhere learns its name.
  → Constraint: one writer per data plane; a backend that cannot apply a config exactly refuses it at verify, never approximates.
- [ ] `docs/architecture/core-design.md`, sections 14, 14a, 16, and "Design decisions"
  → Decision: a data-plane selector names the plane it programs, never an implementation.
- [ ] `docs/research/vpp-deployment-reference.md`, "Design decisions"
  → Decision: Ze refuses to run VPP unmanaged; the precedent for supervising an external data-plane process.

**Key insights:**
- Skeleton: the research and design phases fill this section.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/fib/p4/register.go` - `fib-p4` registers `ProgramsFIB` with no `DataPlane`; its P4Runtime client is not written, so it reaches no switch.

**Behavior to preserve:**
- The kernel data plane, and VPP where it is configured, do what they do today.

**Behavior to change:**
- None yet: a skeleton. No Ze data plane drives a switch ASIC today; a switch installed through the ONIE set forwards on its management port only.

## Existing Mechanisms (MANDATORY)

Named for the design phase; what this spec does with each is for that phase
to decide.

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Pluggable data-plane backends | `docs/architecture/core-design.md`, sections 14 "Interface Management" and 14b "Firewall and Traffic Control"; `ai/doors/forwarding.md`, "Where it sits" | `iface`, `firewall` and `traffic` each declare a `Backend` interface with a `RegisterBackend`/`LoadBackend` pair; the kernel backends and the `vpp` backends register into it, and the YANG `backend` leaf selects one | for the design to decide: the seam an ASIC interface backend would register into |
| The commit-time backend capability gate | `docs/architecture/core-design.md`, section 14a "Commit-Time Backend Capability Gate" | `ze:backend` annotations, judged by one whole-tree walk at the config doors and in `ze doctor`, refuse a config that uses a feature the active backend does not implement, naming the YANG path | for the design to decide: how an ASIC that cannot implement a configured feature exactly refuses it at verify |
| Data-plane naming | `docs/architecture/core-design.md`, "Design decisions", the row of 2026-11-23 beginning "Every data-plane selector names the plane it programs" | A selector value, a `ze:backend` value and a plane name are the same word, the plane (`kernel`, `vpp`), never an implementation name; a second implementation on one plane takes a value of its own | binds the design: the plane this spec adds takes a name of its own, chosen at design, and no implementation name |
| The FIB pipeline and one writer per data plane | `docs/architecture/core-design.md`, section 16 "FIB Pipeline"; `ai/doors/forwarding.md`, "Boundaries", "One writer per data plane" | sysrib publishes `system-rib/best-change`; one FIB plugin per data plane (`fib-kernel`, `fib-vpp`) programs it, declaring `ProgramsFIB` and its `DataPlane`, and the engine judges the writer over the whole candidate selection | for the design to decide: the ASIC FIB writer is one more writer on its own plane |
| VPP as an external data plane | `docs/architecture/core-design.md`, "FIB VPP"; `ai/digests/vpp-dataplane.md`; `ai/doors/forwarding.md`, "Who depends on it from outside", the VPP row | The `vpp` component supervises the VPP process and its GoVPP connection over Unix sockets; `fib-vpp` and `iface-vpp` each take a channel from the running connector and program VPP's FIB and interfaces through its binary API | for the design to decide: the closest precedent for Ze driving a data plane that lives in another process |
| VPP process lifecycle decisions | `docs/research/vpp-deployment-reference.md`, "Design decisions" | Ze refuses to run VPP unmanaged, knows how to kill and restart it, bounds recovery with a deadline and a crash-loop limit, and ships its own VPP build in the same package | for the design to decide: the precedent for Q-1 and Q-4 |
| The P4 FIB writer | `ai/doors/forwarding.md`, "Where it sits" (`fib-p4`); `plan/post-release/features/spec-fib-p4-leaves-reach-a-noop-backend.md` | `fib-p4` declares `ProgramsFIB` with no `DataPlane`; its P4Runtime gRPC client is not written and owner-deferred, so it holds routes and reaches no switch | for the design to decide: a prior, unbuilt FIB writer for a switch reached over an API; it targets P4Runtime, not SAI, so that spec's scope does not take this one |
| The plugin process boundary | `docs/architecture/plugin/plugin-system.md`, "The process boundary"; `ai/doors/plugin-infra.md`, "Who depends on it from outside" | An external program runs as a forked subprocess (`bus { endpoint <name> { external { run ...; } } }`) speaking the process protocol over TLS, and a compiled-in plugin behaves the same internal or forked | for the design to decide: one of the routes for Q-3, if the daemon speaks Ze's protocol rather than Ze's backend being its client |
| Data-plane seams review | `plan/post-release/engineering/spec-dataplane-seams-0-umbrella.md`; `docs/architecture/iface/logical-name-resolution.md` (`spec-dataplane-seams-2-backend-typed-index`, closed) | Reviewed every seam where the control plane meets a data plane; child 2 types the interface index a backend answers, a kernel ifindex or a VPP `sw_if_index` | for the design to decide: an ASIC backend's own object identifiers meet the same seam |

## Design documents

Filled at design from `./le spec design documents spec plan/post-release/features/spec-sai-switch-dataplane.md`.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "It never needs an edit to a switch, a factory, a field list, a" | agrees | The skeleton adds no code. The design phase registers the ASIC backend and its FIB writer from their own `init()`, as the kernel and `vpp` backends register, so no selector, factory or list elsewhere learns the new plane's name |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- [Where data enters: config, the system RIB's best-change events, interface config]

### Transformation Path
1. [Stage 1]

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Ze ↔ SAI daemon | [the API of Q-3] | No |

### Integration Points
- [Existing function/type this connects to] - [how it integrates]

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| [config/CLI/event that triggers it] | → | [function that actually runs] | [test name proving the chain] |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | [what triggers the behavior] | [positive observable outcome] | [what remains permitted and why, or why none] |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestXxx` | `[test file]` | [description] | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `test-xxx` | `[.ci location]` | [what the user expects to happen] | |

## Files to Modify
- [filled at design]

## Files to Create
- [filled at design]

## Design presentation

### What changes

Nothing yet: this skeleton records the feature and its open questions, and holds no design. The design phase writes this section.

### Before and after

None yet: no design has been made.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| None yet | No design has been made |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | The open questions Q-1 to Q-5 of the Task | Framed with options and a recommendation at design | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- [filled at design]

## Design Insights

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] No code snippets
- [ ] Existing Mechanisms analysed and Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints

### Goal Gates (MUST pass)
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit plugins` for the backend plugin packages, and the functional and QEMU suites the design names

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
