# Spec: a command declares the ways it can fail

<!-- DESIGN-TIME template: everything that must exist BEFORE code is written.
     The closure half lives in plan/templates/TEMPLATE-CLOSURE.md and is
     APPENDED by /ze-close at step 1. -->

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | cli |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | The commands `plan/release/fixes/spec-rfc2545-readvertise-on-condition-flip.md` adds or extends (`request bgp rib refresh-selected`, `request bgp rib refeed-local`, `request bgp adj-rib-in replay-routes`) and the existing `clear bgp rib out-excluding-owner` it found a failure in owe their failure declarations in the release, so the declaration they record into must exist in the release too. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-11-30 |

Scope is `cli`: the declaration is part of the command model and of the
help and documentation surfaces derived from it. No wire protocol, so the
protocol blocks below (RFC summaries, interop tests, RFC documentation) do
not apply.

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Thomas, on 2026-11-30 (voice-transcribed): "Make it optional and record it
for the new command. We can backfill progressively as we go back through the
commands and when we detect that they're failing."

The rule as recorded (`ai/META-DECISIONS-SITUATIONAL.md`, "CLI, config, and
daemon surfaces", last bullet; committed on main as b524cccf11): a command
may declare in its registration the ways it can fail, each with what the
operator sees and the command that fixes it, and the documentation of its
failures is generated from that declaration. The declaration is optional: no
gate refuses a command that has none. Work that adds a command, or that finds
a way an existing command fails, records that failure in the command's
declaration, so the commands gain theirs as work reaches them.

Scope: an optional per-command failure declaration in the command registry
and in the Stage 1 `CommandDecl`, read by the help catalog and the docs
generator. The mechanism (the declaration's fields, the registry that holds
it, how help and the generated docs render it) is designed in a later phase
of this spec, not here.

First consumer: `plan/release/fixes/spec-rfc2545-readvertise-on-condition-flip.md`
(its AC-12). Its new commands `request bgp rib refresh-selected` and
`request bgp rib refeed-local`, and the command it extends,
`request bgp adj-rib-in replay-routes`, record their failures; all three are
hidden. It also records the failure it found in the existing command
`clear bgp rib out-excluding-owner`, which is not hidden. Its tests read each
declaration from the command registry.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/api/commands.md` - "Per-command declarations: what a command says about itself", the five registries a failure declaration would sit beside
  → Constraint: a per-command declaration is keyed by command path and resolved by `commandRegistry[T]` to the longest registered prefix; absent and empty are different answers
- [ ] `docs/architecture/plugin/plugin-system.md` - "The process boundary": a command declared to one reader only
  → Constraint: `Registration.Commands` and the Stage 1 declaration must agree, or the catalog and the daemon differ
- [ ] `docs/architecture/api/process-protocol.md` - Stage 1 declaration of commands
  → Constraint: an `rpc` field name is wire; a third-party plugin in any language declares through it

**Key insights:**
- No failure declaration exists today, on any reader.
- Help, usage and completion are derived from the owner's registration and schema, never written in a second place (`ai/doors/commands-cli.md`, Boundaries).

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `pkg/plugin/rpc/types.go` - `CommandDecl` carries `Name`, `ShortHelp`, `Description`, `RetiredHelp`, `Args`, `Completable`, `Hidden`, `DeprecatedNames`, `Shape`, `Columns` and `AddressFields`; no field declares a failure
- [ ] `internal/component/command/column_order.go` - `commandRegistry[T]` resolves the per-command registries by longest path prefix; none holds failures
- [ ] `docs/architecture/api/commands.md` - "Per-command declarations" lists five registries (`RegisterShape`, `RegisterColumns`, `RegisterAddressFields`, `RegisterPipeFilters`, `RegisterAliases`), none for failures

**Behavior to preserve:**
- A command with no failure declaration behaves, answers and documents exactly as today: no gate, check or catalog refuses it.
- The existing `CommandDecl` keys and the five registries keep their wire spelling and semantics.

**Behavior to change:**
- A command may declare its failures; the help catalog and the generated docs show a declared failure with its operator text and its fix.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The five per-command registries | `internal/component/command/column_order.go` `commandRegistry[T]`; `docs/architecture/api/commands.md`, "Per-command declarations: what a command says about itself" | Hold shape, column order, address fields, pipe filters and aliases per command path, resolved by longest prefix | Expected to extend: a failure declaration is one more thing a command says about itself; decided in the design phase |
| Stage 1 command declaration | `pkg/plugin/rpc/types.go` `CommandDecl` | Carries what a plugin declares about each of its commands at Stage 1 | Expected to extend: an optional field so an external plugin declares its failures too, over both transports; decided in the design phase |
| Help and catalog derivation | `docs/architecture/api/commands.md` (the two help texts); `./le cli catalog check` | Help, usage and the command catalog are derived from the registries and the schema, and the catalog check compares them with the live registries | Expected to extend: the declared failures reach help and the generated docs from the one declaration; decided in the design phase |

## Design documents

<!-- DERIVED by ./le spec design documents spec plan/release/fixes/spec-command-failure-declarations.md -->

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Ze is a platform, and other people's code runs against it | the door every change reads | "A change under `pkg/` is a change to a published contract." | agrees | The optional field on `rpc.CommandDecl` is a deliberate change to the plugin contract, made with its page (`docs/architecture/api/process-protocol.md`), and absent keeps today's declaration valid |
| `ai/doors/commands-cli.md` | Boundaries | the door covering `internal/component/command` | "from the owner's registration and schema, never written in a second place." | agrees | The failures are declared once, in the command's registration, and help and the generated docs derive from it |
| `ai/doors/plugin-infra.md` | Who depends on it from outside | the door covering `pkg/plugin/rpc` | "A field or method name in `rpc` is wire, not Go: renaming a JSON tag breaks" | agrees | The spec adds one optional key and renames none; its spelling is fixed in the design phase |
| `docs/architecture/api/commands.md` | Per-command declarations: what a command says about itself | `// Design:` page of `internal/component/command` | "One implementation resolves all five: `commandRegistry[T]` in `column_order.go`." | agrees | Expected to extend this mechanism; whether failures become a sixth registry on `commandRegistry[T]` is decided in the design phase, and this page gains the row then |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops" | agrees | A failure declaration is registration data; it adds no path word, argument or subcommand |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-20 | "A command may override any generic pipe operation that acts on its data" | agrees | No pipe operation or override changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-23 | "A pipe operation works on the answer of the command before it." | agrees | No pipe operation changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries or `none` with a reason" | agrees | No engine operation is added: the field rides the existing Stage 1 declaration |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No event delivery changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only an optional dependency edge loads" | agrees | No startup or boot-failure policy changes; a command with no failure declaration is never refused |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "it keeps the line intact" | agrees | No config display changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path." | agrees | No bus participant or registration of messages changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `send > to` list written on a participant replaces the destinations its messages have by registration" | agrees | No destination list changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `receive > from` list limits who may address a participant." | agrees | No receive list changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names" | agrees | No allow-list changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "compile into one filter per participant" | agrees | No participant filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants" | agrees | No arbitration is added |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote" | agrees | No implied display changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | No gNMI listener changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | No ExaBGP bridge change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64`" | agrees | No UPDATE delivery change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No data-plane or commit verdict change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start" | agrees | No data-plane verdict change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | No firewall verifier change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | No selector change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No next-hop rewriting change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Egress export chains configure next-hop rewriting through one underlying" | agrees | No export chain change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No chain step change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop sets" | agrees | No folding change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No next-hop set change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | No next-hop change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts" | agrees | No filter insertion change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts." | agrees | A failure declaration is documentation the command carries; no start, reload or service verdict depends on it |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "is superseded for the start: ze starts, that feature stays off" | agrees | No start verdict change |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | No interop suite change; the spec owes no interop test (no wire protocol) |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start Looking Glass unless auth-mode" | agrees | No looking-glass change |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie (matching the web UI)" | agrees | No authentication change |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | No API gate change |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC profile" | agrees | No RBAC change; a failure declaration authorizes nothing |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "An install of Ze that is not a package lives under /usr/local" | agrees | No install layout change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The launcher runs the latest installed version" | agrees | No launcher change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The systemd unit that ze install systemd writes runs the launcher." | agrees | No unit change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Old versions are kept: installing a version removes no other." | agrees | No version removal change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The version commands take the spelling the CLI grammar requires" | agrees | No command is added or renamed |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "There is no install.sh." | agrees | No release artifact change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Ze does not require root to run." | agrees | No privilege change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "A first-release version directory holds ze alone" | agrees | No version directory change |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-11-23 | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | A failure declared at Stage 1 is read from the same declaration query mode already writes; query mode stays pure |
| `docs/architecture/cli/command-completion.md` | The producers | derived from `## Subsystems changed` | "" | silent | Completion candidates do not change; the design phase confirms whether a failure line reaches any completion producer |
| `docs/architecture/cli/command-verbs.md` | The axis: does the command change the system | derived from `## Subsystems changed` | "" | silent | No verb is added or moved |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Decisions | derived from `## Subsystems changed` | "" | silent | No SSH credential change |
| `docs/architecture/mcp/overview.md` | Protocol Profile | derived from `## Subsystems changed` | "" | silent | MCP derives its tools from the registry; whether a tool description carries the declared failures is decided in the design phase |
| `docs/architecture/config/yang-config-design.md` | 1. Key Principle | derived from `## Subsystems changed` | "" | silent | No YANG or config schema change is planned at skeleton |
| `docs/architecture/api/ipc_protocol.md` | Overview | derived from `## Subsystems changed` | "" | silent | No answer framing change |
| `docs/architecture/bgp/on-demand-origination.md` | The decisions | derived from `## Subsystems changed` | "" | silent | No BGP origination change |
| `docs/architecture/api/json-format.md` | Overview | derived from `## Subsystems changed` | "" | silent | No answer envelope change; the help JSON key, if any, is named in the design phase |
| `docs/architecture/cli/command-namespacing.md` | The question | derived from `## Subsystems changed` | "" | silent | No root or namespace change |
| `docs/architecture/cli/root-namespace-grammar.md` | The command shape, and what each feeder checks | derived from `## Subsystems changed` | "" | silent | No grammar change |
| `docs/architecture/doctor-and-health-checks.md` | BGP policy absences in the supplied configuration | derived from `## Subsystems changed` | "" | silent | No doctor check is added; a declared failure may name a doctor code as its fix, which the design phase settles |
| `docs/guide/config-editor.md` | Usage | derived from `## Subsystems changed` | "" | silent | No editor behavior change |
| `docs/architecture/config/syntax.md` | TL;DR (Read This First) | derived from `## Subsystems changed` | "" | silent | No config syntax change |
| `docs/architecture/api/wire-format.md` | Transport | derived from `## Subsystems changed` | "" | silent | No event wire change |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Redistribution source identity | derived from `## Subsystems changed` | "" | silent | No IKE change |
| `docs/architecture/plugin/show-enrichers.md` | The decisions | derived from `## Subsystems changed` | "" | silent | No show enricher change |
| `docs/architecture/plugin/rib-storage-design.md` | Overview | derived from `## Subsystems changed` | "" | silent | No RIB storage change |
| `docs/plugin-development/protocol.md` | Wire Format | derived from `## Subsystems changed` | "" | silent | The guide for plugin authors gains the optional key once the design phase names it; the line format does not change |
| `docs/architecture/behavior/peer-lifecycle.md` | TL;DR | derived from `## Subsystems changed` | "" | silent | No peer lifecycle change |
| `docs/architecture/resolve.md` | Structure | derived from `## Subsystems changed` | "" | silent | No resolver change |
| `docs/architecture/rib/unified-locrib.md` | Owner requirement: internal and external system RIB | derived from `## Subsystems changed` | "" | silent | No Loc-RIB change |
| `docs/architecture/zefs-format.md` | Netcapstring | derived from `## Subsystems changed` | "" | silent | No persisted state |
| `docs/architecture/config/apply-ordering.md` | The requirement | derived from `## Subsystems changed` | "" | silent | No apply ordering change |
| `docs/architecture/config/transaction-protocol.md` | 1. Design Principles | derived from `## Subsystems changed` | "" | silent | No config transaction change |
| `docs/architecture/firewall/firewall-irr.md` | Decisions | derived from `## Subsystems changed` | "" | silent | No firewall change |
| `docs/architecture/forked-route-install.md` | The wire carries a name, the engine resolves it | derived from `## Subsystems changed` | "" | silent | No route install change |
| `docs/architecture/plugin-manager-wiring.md` | Problem | derived from `## Subsystems changed` | "" | silent | No plugin manager wiring change |
| `docs/architecture/system-architecture.md` | System RIB process boundary | derived from `## Subsystems changed` | "" | silent | No system RIB change |
| `docs/architecture/update-cache.md` | Purpose | derived from `## Subsystems changed` | "" | silent | No update cache change |
| `docs/architecture/wire/nlri.md` | TL;DR (Read This First) | derived from `## Subsystems changed` | "" | silent | No NLRI change |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- A command's registration: `init()` of an internal owner, or a plugin's Stage 1 declaration.

### Transformation Path
1. Designed in the design phase.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ Plugin | Stage 1 `CommandDecl` (optional field, designed later) | No |

### Changed-Wire Census

**Search evidence:** owed in the design phase, when the field is named.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| [format] | [role] | [source site] | [search finding] | [change or preserve] |

### Integration Points
- Designed in the design phase.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | |
| No unintended coupling (components stay isolated) | No | |
| No duplicated functionality (extends existing, does not recreate) | No | |
| Zero-copy preserved where applicable (refs, not copies) | No | |
| Registration over hardcoding, outbound | No | |
| Registration over hardcoding, inbound | No | |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | No failure declaration exists on any reader today | `pkg/plugin/rpc/types.go` `CommandDecl`; `docs/architecture/api/commands.md`, "Per-command declarations" | The design extends that mechanism instead | Grep in the design phase | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The declaration is held by one reader only, so help and the daemon differ | `./le cli catalog check` or `./le plugin declarations check` disagree | One declaration, every reader derived from it |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Help and generated docs of a command that declares failures; nothing for a command that declares none |
| How is it reverted? | Single commit revert |
| Who else touches this path? | `plan/release/fixes/spec-rfc2545-readvertise-on-condition-flip.md` (first consumer) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A command registers a failure declaration | → | help catalog and docs generator | [test name, design phase] |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A command declares a failure, internal or through a plugin's Stage 1 declaration; a second command declares none | The declared failure shows in the command's help and in its generated docs, with what the operator sees and the command that fixes it. The command with no declaration behaves, answers and documents as today | A command with no declaration has no failure section and no gate refuses it: the declaration is optional by Thomas's rule, and commands gain theirs progressively |
| AC-2 | A hidden command (`Hidden: true`) declares a failure, as the first consumer's `refresh-selected`, `refeed-local` and `replay-routes` do | The declared failure, with what the operator sees and the command that fixes it, is rendered in the generated documentation, read from the one declaration. Where it is rendered (the command's own generated page, a section for hidden commands, or the documentation of the plugin that owns it) is an open point of this spec's design phase | The operator's help listing keeps hiding the command, as `Hidden` does today: AC-2 is about the generated documentation, not about the help a hidden command is left out of |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Reads the help of a command that declares its failures | registration → help catalog → help output | [test name, design phase] |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| [design phase] | AC-1, AC-2 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| [design phase] | | | | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| [design phase] | `test/.../*.ci` | An operator reads a declared failure in help | |

## Subsystems changed
- `internal/component/command` - the optional per-command failure declaration in the command registry, read by help and the catalog
- `pkg/plugin/rpc` - an optional failure field on `CommandDecl`, so an external plugin declares its failures too

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | | design phase |
| YANG validation constraints | | design phase |
| YANG custom validators | | design phase |
| CLI commands/flags | | design phase |
| CLI grammar (keyword before value) | | design phase |
| Editor autocomplete | | design phase |
| Functional test for new RPC/API | | design phase |
| Pipe completeness | | design phase |
| Env var registration | | design phase |
| Doctor check for runtime dependencies | | design phase |
| Doctor code per problem class | | design phase |
| Prometheus counters/metrics | | design phase |
| BGP family surface (new SAFI / capability / attribute) | | design phase |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | | design phase |
| 3 | CLI command added/changed? | | design phase |
| 4 | API/RPC added/changed? | | `docs/architecture/api/commands.md` |
| 8 | Plugin SDK/protocol changed? | | `ai/rules/plugins.md`, `docs/architecture/api/process-protocol.md` |
| 16 | Any changed source file referenced by existing doc source anchors? | | DERIVED: `./le spec citation anchors spec plan/release/fixes/spec-command-failure-declarations.md` |

## Design presentation

### What changes

[design phase]

### Before and after

[design phase]

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| A gate that refuses a command with no failure declaration | Thomas's rule: the declaration is optional, and commands gain theirs as work reaches them |
| A sweep that declares the failures of every command now | Thomas's rule: backfill is progressive |

### Documents departed from

[design phase]

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | [design phase] | | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- designed in the design phase.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Rule: optional declaration | No gate, check or catalog refuses a command that declares no failure |
| Rule: one declaration | Help and the generated docs read the one declaration; neither holds a second copy |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| [design phase] | |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | A plugin-supplied failure text is bounded and control-character free, like the other Stage 1 help text |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |

## Design Insights

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The declaration is optional | A required declaration with a gate | Thomas, 2026-11-30 (voice-transcribed): "Make it optional and record it for the new command." |

## Known Limitations
- Backfill is progressive: no sweep over every command is owed. A command
  gains its declaration when work adds it or finds a way it fails
  (Thomas's rule, Task).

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
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for end-to-end behavior

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove plan/release/fixes/spec-command-failure-declarations.md` only, in the same `./le commit create` script
