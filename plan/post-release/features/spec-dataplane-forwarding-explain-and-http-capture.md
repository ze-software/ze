# Spec: dataplane-forwarding-explain-and-http-capture

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | cli |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Unified end-to-end forwarding decision explanation and streaming HTTP PCAP capture are new diagnostic capabilities that matter most once non-Linux dataplanes are supported; on the Linux kernel first release, `show route lookup`, `show firewall trace`, and `show capture interface` already cover operator troubleshooting. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-14 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

A skeleton note, not a design: no design decision is made here.

Ze already provides separate point diagnostics across its control and forwarding planes: `show route lookup <destination-ip>` (`internal/component/iface/cmd/show_route_lookup.go`) performs a longest-prefix FIB lookup through the active interface backend, `show firewall trace` (`internal/component/firewall/explain.go`) evaluates applied firewall tables offline, `show rib bgp | best | reason` explains BGP best-path selection, and `show capture interface` (`internal/plugins/diag/cmd/capture_interface.go` and `capture_interface_linux.go`) captures bounded frames on a Linux interface and returns base64-encoded PCAP plus text lines.

Two gaps remain for operators and automation, especially when Ze drives a non-Linux dataplane (VPP, a switch ASIC, or a userspace software forwarder) whose transit packets do not traverse the Linux networking stack:

1. **Unified forwarding explanation:** Answering "given this packet tuple (ingress interface, source/destination IP, protocol, ports, table), what route, egress interface/next-hop, ECMP choice, and firewall/policy verdict does the active dataplane apply, and what evidence backs that answer?" in one structured command across CLI, REST, gRPC, and MCP.
2. **Direct streaming HTTP PCAP capture:** Streaming live raw PCAP bytes directly over the REST API (`application/vnd.tcpdump.pcap`) from the active dataplane's observation point (so an operator can pipe directly into Wireshark or `tcpdump -r -`), with explicit labeling of the observation point and capture limits.

### Open questions (for the design phase, not answered here)

| # | Question |
|---|----------|
| Q-1 | Should forwarding explanation extend `show route lookup` (for example with optional 5-tuple/ingress flags composing FIB lookup with `firewall.EvaluatePacket`) or register a dedicated `show forwarding explain` verb? |
| Q-2 | How should each dataplane backend (`kernel`, `vpp`, future ASIC or software backends) register its own forwarding-explain and packet-capture provider so the command layer stays backend-agnostic? |
| Q-3 | For HTTP streaming PCAP (`application/vnd.tcpdump.pcap`), should it reuse `internal/core/pcap` and `show capture interface`'s per-interface single-capture guard, and what hard duration/packet/byte caps and authorization permissions apply? |
| Q-4 | Should this skeleton split into two independent child specs at design (one for forwarding explanation, one for HTTP streaming PCAP) so each lands cleanly? |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - registration over hardcoding, single command registry, and process boundaries
- [ ] `docs/architecture/diagnostics/production-diagnostics.md` - existing diagnostic architecture, `show firewall trace`, and CLI-first / MCP-for-free contract
- [ ] `docs/architecture/diagnostics/packet-capture.md` - `show capture interface`, `internal/core/pcap`, and `mdlayher/packet` / `go-pcap/filter` choices
- [ ] `docs/architecture/diagnostics/active-probes.md` - `show route lookup` via `iface.RouteLookup`
- [ ] `docs/architecture/api/architecture.md` - REST transport and authorization model
- [ ] `internal/plugins/diag/README.md` - diagnostics plugin ownership and command YANG
- [ ] `internal/component/iface/README.md` - interface backend seam and `show route lookup` ownership
- [ ] `internal/component/api/README.md` - REST transport boundaries

**Key insights:**
- Skeleton: the research and design phases fill this section.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/iface/cmd/show_route_lookup.go` - `handleRouteLookup` resolves a single destination IP via `iface.RouteLookup` through the active interface backend.
- [ ] `internal/plugins/diag/cmd/capture_interface.go` - parses capture options (`duration`, `snap-len`, `format`), enforces one active capture per interface (`activeCaptures`), and formats capture responses backed by `internal/core/pcap`.
- [ ] `internal/component/firewall/explain.go` - `TraceQuery` / `TraceResult` and `EvaluatePacket` evaluate applied firewall tables offline and mark live-kernel-only predicates as `unevaluated: true` / `incomplete: true`.

**Behavior to preserve:**
- Existing `show route lookup`, `show firewall trace`, `show capture`, `show capture raw`, and `show capture interface` command contracts, text/JSON shapes, and MCP schemas.

**Behavior to change:**
- Skeleton: research and design will define the unified forwarding-explain command/seam and streaming HTTP PCAP delivery.

## Existing Mechanisms (MANDATORY)

Named for the design phase; what this spec does with each is for that phase to decide.

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Route lookup command | `internal/component/iface/cmd/show_route_lookup.go` (`handleRouteLookup`, `iface.RouteLookup`) | Performs longest-prefix destination lookup on the active interface backend | extends: supplies the FIB lookup leg of unified forwarding explanation |
| Offline firewall packet trace | `internal/component/firewall/explain.go` (`EvaluatePacket`, `show firewall trace`) | Evaluates a packet tuple against `firewall.LastApplied()` with explicit `incomplete` flags for runtime-only predicates | extends: supplies the policy evaluation leg without rebuilding a second firewall evaluator |
| Live interface capture and PCAP writer | `internal/plugins/diag/cmd/capture_interface.go`, `internal/core/pcap` | Captures bounded frames on Linux AF_PACKET and writes standard PCAP headers/records without cgo or libpcap | extends: reuses `internal/core/pcap` and capture-slot guarding for streaming HTTP PCAP and pluggable dataplane capture providers |
| REST API server and auth | `internal/component/api/rest/server.go` (`RESTServer`, `withAuth`) | Authenticates and authorizes HTTP callers against Ze's command/RBAC policy | extends: hosts any binary PCAP streaming endpoint under the same authentication, RBAC, and accounting pipeline |

## Design documents

Filled at design from `./le spec design documents spec plan/post-release/features/spec-dataplane-forwarding-explain-and-http-capture.md`.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | system door | "A feature registers from `init()` in its own `register.go` and is discovered." | agrees | Skeleton adds no code; design will register dataplane explain and capture providers through backend registries rather than hardcoding dataplane names in diagnostics. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- CLI/REST/gRPC/MCP forwarding-explain command and REST streaming capture endpoint.

### Transformation Path
1. [Filled at design: authorize caller, dispatch forwarding-explain across active dataplane FIB + firewall evaluators, return structured verdict and evidence]
2. [Filled at design: authorize caller, acquire bounded capture slot on active dataplane observation point, stream standard PCAP bytes via `internal/core/pcap`]

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Operator / HTTP client ↔ Command dispatcher / REST server | YANG command RPC and binary HTTP stream | No |
| Diagnostics ↔ Active dataplane backend | Registered backend explain / capture seam | No |

### Changed-Wire Census

**Search evidence:** [Filled at design]

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| [Filled at design] | [role] | [source site] | [search finding] | [disposition] |

### Integration Points
- `internal/component/iface/cmd` - forwarding-explain lookup command integration
- `internal/plugins/diag/cmd` - dataplane capture provider seam and streaming PCAP producer
- `internal/component/api/rest` - authenticated streaming PCAP HTTP endpoint with hard bounds

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | |
| No unintended coupling (components stay isolated) | No | |
| No duplicated functionality (extends existing, does not recreate) | No | |
| Zero-copy preserved where applicable (refs, not copies) | No | |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | No | |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Existing `internal/core/pcap` writer can stream incrementally to an `io.Writer` with flush boundaries | `docs/architecture/diagnostics/packet-capture.md` | Writer assumes buffered whole-file output and needs a streaming helper | Read `internal/core/pcap/pcap.go` at design | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Unbounded HTTP packet captures could exhaust CPU, memory, or management bandwidth | High CPU or blocked HTTP worker during capture | Enforce hard max duration, packet count, byte cap, per-interface capture lock, and immediate cancel on client disconnect |
| R-2 | Explaining a packet from control-plane cache alone could misreport actual dataplane behavior | Disagreement between explain output and live forwarded packets | Label observation source and mark unevaluated runtime predicates explicitly (following `show firewall trace`) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Misleading diagnostic verdicts or resource exhaustion during live packet capture |
| How is it reverted? | Single-commit revert of the new diagnostic endpoints and backend hooks |
| Who else touches this path? | `internal/plugins/diag`, `internal/component/iface`, `internal/component/firewall`, `internal/component/api/rest`, and future dataplane backends |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| [Forwarding-explain command and REST streaming PCAP endpoint] | → | [Registered backend explain and streaming PCAP producer] | [filled at design] |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | [Filled at design: operator queries forwarding decision for a packet tuple] | [Returns matched route, egress/next-hop, policy verdict, and explicit evidence/incomplete flags across CLI/REST/gRPC/MCP] | [Filled at design] |
| AC-2 | [Filled at design: authorized client opens HTTP streaming PCAP capture and disconnects or hits bound] | [Streams valid PCAP readable by `internal/core/pcap/reader.go`, enforces bounds, and releases the capture socket cleanly on disconnect] | [Filled at design] |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | [Filled at design: operator diagnoses why traffic is routed or dropped in one call, or pipes live dataplane PCAP into Wireshark over HTTPS] | [Filled at design] | [Filled at design] |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestForwardingExplain` | [Filled at design] | |
| `TestRESTCapturePCAPStream` | [Filled at design] | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| [Filled at design: capture duration, packet limit, byte limit, snaplen] | | | | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `diag-forwarding-explain` | `test/diag/*.ci` | [Filled at design] | |
| `rest-capture-pcap-stream` | `test/api/*.ci` | [Filled at design] | |

## Subsystems changed
- `internal/component/iface/cmd` - forwarding-explain lookup command integration
- `internal/plugins/diag/cmd` - dataplane capture provider seam and streaming PCAP producer
- `internal/component/api/rest` - authenticated streaming PCAP HTTP endpoint with hard bounds

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | | [Filled at design] |
| YANG validation constraints | | [Filled at design] |
| YANG custom validators | | [Filled at design] |
| CLI commands/flags | | [Filled at design] |
| CLI grammar (keyword before value) | | [Filled at design] |
| Editor autocomplete | | [Filled at design] |
| Functional test for new RPC/API | | [Filled at design] |
| Pipe completeness | | [Filled at design] |
| Env var registration | | [Filled at design] |
| Doctor check for runtime dependencies | | [Filled at design] |
| Doctor code per problem class | | [Filled at design] |
| Prometheus counters/metrics | | [Filled at design] |
| BGP family surface (new SAFI / capability / attribute) | N-A | Diagnostics touch no BGP family |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|----------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | | [Filled at design] |
| 2 | Config syntax changed? | | [Filled at design] |
| 3 | CLI command added/changed? | | [Filled at design] |
| 4 | API/RPC added/changed? | | [Filled at design] |
| 5 | Plugin added/changed? | | [Filled at design] |
| 6 | Has a user guide page? | | [Filled at design] |
| 7 | Wire format changed? | | [Filled at design] |
| 8 | Plugin SDK/protocol changed? | | [Filled at design] |
| 9 | RFC behavior implemented, changed, or newly proven? | | [Filled at design] |
| 10 | Test infrastructure changed? | | [Filled at design] |
| 11 | Affects daemon comparison? | | [Filled at design] |
| 12 | Internal architecture changed? | | [Filled at design] |
| 13 | Route metadata keys added/changed? | | [Filled at design] |
| 14 | Prometheus counters added/changed? | | [Filled at design] |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | | [Filled at design] |
| 16 | Any changed source file referenced by existing doc source anchors? | | [Filled at design via `./le spec citation anchors`] |
| 17 | Existing docs show config/CLI/API examples for this area? | | [Filled at design] |

## Design presentation

### What changes

Nothing yet: this skeleton records the feature and open design questions. The design phase writes this section.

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
| C-1 | Open questions Q-1 to Q-4 in Task | Framed with options and a recommendation at design | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- [filled at design]

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | [Filled at design] |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| [Filled at design] | [Filled at design] |

### Security Review Checklist
| Check | What to look for |
|-------|------------------|
| Capture authorization | HTTP PCAP capture exposes raw network payloads and must require explicit capture/admin RBAC permission and audit logging |
| Resource exhaustion | Enforce hard limits on duration, packets, bytes, and concurrent captures |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|

## Known Limitations
- Skeleton: scope boundaries will be recorded at design.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Targeted tests pass, run in the main checkout by the main thread
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-dataplane-forwarding-explain-and-http-capture.md` only
