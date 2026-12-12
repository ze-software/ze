# Spec: cli-name-shadowed-by-child-command

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | cli |
| Priority | P2 |
| Subsystem | config-cli |
| Release reason | Post-release CLI usability: an operator whose configured object is named like a child command learns that only the pipe form reaches it. |
| RFC gaps | - |
| Depends | `spec-cli-command-rationalization-families` |
| Phase | - |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-11 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

State: skeleton. The design below is complete except the `## Design documents` table, which holds only the rows this design rests on. Before Status `design`, it owes one row for every decision row on the pages `./le spec design documents spec plan/post-release/features/spec-cli-name-shadowed-by-child-command.md` derives, then `./le spec design check`, a `ze-design-judge` run, and Thomas's answer to Choice C-1.

## Task

`spec-cli-command-rationalization-families` (AC-9) makes one word typed after a command the value of the command's default `| limit` key, unless the word is a registered child command, which wins. A configured object whose name is such a child word is then reached only through the pipe: a BGP peer named `rib` is `show bgp | limit peer rib`, because `show bgp rib` runs the RIB command. Today nothing tells the operator so.

Thomas chose on 2026-12-11 that such an object gets a warning naming the pipe form that reaches it (the 2026-12-11 row of `docs/architecture/api/commands.md` `## Design decisions`; the 2026-12-11 section of `plan/records/ruling-cli-structured-tree-and-pipes.md`), and asked that the work be a spec of its own rather than more work in `spec-cli-command-rationalization-families`.

Goal: for every command that has a default `| limit` key naming a configured object and has child commands, an operator who configures an object named like a child word is warned, with the object, the child command that hides it, and the pipe form that reaches it. The names are derived from the command registry, never written as a list.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/api/commands.md` - `## Design decisions`, the 2026-12-09 default-selector row and the 2026-12-11 row
  → Decision: the child command wins over the word; an object named like a child is warned about, never refused, interface names excepted.
  → Constraint: the names are derived from the command registry, never a hand list beside it.
- [ ] `docs/architecture/cli/output-and-pipes.md` - the paragraph on the order a word after a command is judged in
  → Constraint: child command, then view, then default selector value; this spec changes no part of it.
- [ ] `docs/architecture/doctor-and-health-checks.md` - "The phase decides what a check may read"
  → Constraint: a `post-config` check reads the configuration `ze doctor` judged, and a finding at `warning` severity keeps the box ready.
- [ ] `ai/doors/bgp-plugins.md` - Boundaries, "A doctor check takes one route, never both"
  → Constraint: a check over the config tree is a `registry.DoctorCheckDef` at a config phase and runs in whichever process answers.

**Key insights:**
- The warning is a report, not a validation: nothing about the configuration is wrong, and the operator may keep the name.
- The editor's validation warnings stop a plain `commit` until the forced commit, so a warning there is a refusal the operator overrides (Current Behavior).

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/iface/validate.go` - `loadReservedIfaceNames` collects every child of `show interface` and `clear interface` from `yang.BuildCommandTree`; `ValidateIfaceName` refuses an interface so named, naming the command that uses the word.
- [ ] `internal/component/iface/config.go` - calls `ValidateIfaceName` for every ethernet, dummy and veth entry while the interface config is parsed, so `ze config validate` refuses the name.
- [ ] `internal/component/bgp/config/resolve.go` - `reservedPeerNames` copies the keywords a bgp `peer` container declares (`pause`, `resume`, `teardown` and the rest), refused by `validatePeerName`; `TestReservedPeerNamesSyncWithRPCs` compares it with the live command tree both ways. It guards the slot right after `peer` in a peer command, not the word after `show bgp`, and holds none of the `show bgp` children.
- [ ] `internal/component/cli/validator.go` - `validateCore` fills `ConfigValidationResult.Warnings` from the parser, from the BGP peer checks `validateWithYANG` makes itself, and from the bcrypt leaves.
- [ ] `internal/component/cli/model_commands_commit.go` - `cmdCommitVerify` lists the warnings; `blockingIssues` makes every warning stop a plain `commit` until the forced commit.
- [ ] `internal/component/pki/show.go` - registers `| limit name` ("Select one certificate by configured store name") with the `name` kind and a default selector on `show pki certificate` and its export forms; `show pki certificate pem` is a child command (`ze-pki-cmd.yang`), so a certificate named `pem` is reached only with `show pki certificate | limit name pem`.

**Behavior to preserve:**
- The order a word after a command is judged in (AC-9 of `spec-cli-command-rationalization-families`).
- `ValidateIfaceName`'s refusal of interface names, and `reservedPeerNames` with its sync test, which guards another slot.
- Every configuration that loads and commits today still does, with no extra step.

**Behavior to change:**
- An object named like a child word of a command that selects it by its default key is reported as a warning naming the pipe form.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Interface reserved names | `internal/component/iface/validate.go` `loadReservedIfaceNames`, `ValidateIfaceName` | Derives the reserved interface names from the command tree and refuses them | Stays as it is: the 2026-12-11 row keeps interface names refused. Its derivation, child words read from the command tree, is the model this spec follows |
| Peer keyword reservation | `internal/component/bgp/config/resolve.go` `reservedPeerNames`, `TestReservedPeerNamesSyncWithRPCs` | Refuses a peer named like a keyword of a bgp `peer` container, checked against the tree | Does not apply: it guards the word after `peer` in a peer command, not the word after `show bgp`, and already has a sync check. It is left for its own purpose |
| Default selector registry | `internal/component/command` `RegisterDefaultSelector`, and `commands[].default-selector` at Stage 1 | Declares, per command, the `\| limit` key one word stands for | Extended: the owner states beside it which configured list the default key names, so the warning needs no second list |
| Command tree | `internal/component/command` registry, `yang.BuildCommandTree` | Holds every command and its children, compiled-in and Stage 1 | Read: the child words of a selecting command are its children in the tree |
| Doctor config-phase checks | `docs/architecture/doctor-and-health-checks.md`, "The phase decides what a check may read"; `registry.DoctorCheckDef`; `pkg/plugin/rpc` `DoctorCheckPhase` | Runs registered checks over the configuration; a `warning` finding keeps the box ready | Extended: one `post-config` check reports each shadowed name (Choice C-1) |
| Editor validation warnings | `internal/component/cli/validator.go` `ConfigValidationResult.Warnings`; `model_commands_commit.go` `blockingIssues` | Listed by `commit verify`; stop a plain `commit` until the forced commit | Not used under Choice C-1 (a): a name the operator chose would stop every later plain commit |

## Design documents

Partial (State above): only the rows the design rests on.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "A configured object whose name is the word of a child command, below a command that selects that object by its default `\| limit` key, is reached only through the pipe, and Ze warns about it" | agrees | This spec builds that warning, with the names derived from the registry and interface names left refused |
| `docs/architecture/api/commands.md` | Design decisions | same | "Every command that has `\| limit` keys declares one default selector" | agrees | What a default key names is stated on the default selector, in the owner's registration |
| `docs/architecture/api/commands.md` | Design decisions | same | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | Views stay out of the warned names: a view named like a child is already refused, and a view word is not a child word |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The configuration `ze doctor` judges, offline or through the daemon.

### Transformation Path
1. Each owner states, beside its default selector, every configured list its default key's objects live in (for `show bgp` and `show bgp irr`, the BGP peers under `bgp peer` and under `bgp group <name> peer`; `show bgp rib` states none, because its default word is an IP form, never a configured object).
2. The check collects, for each such list, the child words of every command whose default key names it, from the command tree.
3. It reads the keys of that list in the configuration and reports each key equal to a collected word, as a warning naming the object, the child command and the pipe form.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ Plugin | An external plugin states the list beside `commands[].default-selector` at Stage 1 | No |

### Changed-Wire Census

**Search evidence:** the Stage 1 `declare-registration` per-command entry (`commands[]`) gains one optional member. To search before `design`: `default-selector` under `pkg/plugin/rpc`, `pkg/plugin/sdk` and `internal/component/plugin/server`, positive control `validateShapeDecls`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Stage 1 `commands[]` | writer | `pkg/plugin/sdk` registration of a plugin's commands | Writes `default-selector` today | Change: writes the new optional member where the plugin states one |
| Stage 1 `commands[]` | reader | `internal/component/plugin/server` Stage 1 validation | Validates `default-selector` today | Change: validates the new member and writes it into the command-scoped registry |

### Integration Points
- `RegisterDefaultSelector` and the Stage 1 `default-selector` member.
- The doctor check registry, at the `post-config` phase.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The check reads the command tree and the configuration through their registries |
| No unintended coupling (components stay isolated) | Yes | The check names no feature; each owner states its own list |
| No duplicated functionality (extends existing, does not recreate) | Yes | Extends the default selector declaration and the doctor phases |
| Zero-copy preserved where applicable (refs, not copies) | N-A | No wire encoding |
| Registration over hardcoding, outbound | Yes | Each owner states its list beside its default selector |
| Registration over hardcoding, inbound | Yes | The warned names come from the command tree; no name list exists |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | An owner can state every configured place its default key's objects live in; a BGP peer lives under `bgp peer` and under `bgp group <name> peer` (`validateWithYANG` in `internal/component/cli/validator.go` walks both) | `internal/component/cli/validator.go`, the census in Design presentation | The statement cannot reach a place an owner's objects live in, and those objects go unwarned | Reading each owner at implementation, and the grouped peer of AC-1 | unvalidated |
| A-2 | Offline `ze doctor` sees the children an external plugin registers | `docs/architecture/plugin/plugin-system.md` `## Design decisions`: with no daemon, a command that parses a config starts each declared external program in query mode | The offline check misses a child an external plugin adds | A unit test with a Stage 1 child | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A name the operator keeps on purpose is reported on every doctor run | Operator reports | It is a warning, so the box stays ready |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A spurious or missing doctor warning; no configuration is refused |
| How is it reverted? | Single commit revert |
| Who else touches this path? | `spec-cli-command-rationalization-families`, which owns the default selector declaration |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze doctor` over a config with a BGP peer named `rib` | → | the shadowed-name `post-config` check | `test/parse/doctor-peer-named-like-child.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A config with a BGP peer named `rib` under `bgp peer`, and one named `rpki` under `bgp group <name> peer` | For each, `ze doctor` reports a warning naming the peer, `show bgp rib` as the child command that hides it, and `show bgp \| limit peer rib` as the form that reaches it; the box stays ready | The config loads and commits unchanged: the name is the operator's to keep |
| AC-2 | Every command that has a default `\| limit` key and child commands | Its owner states the configured list the key names, or that it names no configured object; a test over the registry finds every such command and fails on one that states neither | A key that names no configured object (a metric name) states so and gets no warning, listed in Design presentation |
| AC-3 | A child command registered after the configuration was written | The next `ze doctor` run warns about an object named like it, with no edit outside the child's owner | None: the names are read from the command tree |
| AC-4 | An external plugin whose default key names its configured list, stated at Stage 1 | Its objects are checked as a compiled-in owner's are | None |
| AC-5 | A BGP peer named like a child of `show bgp rib` | No warning names `show bgp rib`: its default word is an IP form only, never a peer name (`spec-cli-command-rationalization-families` AC-63, the 2026-12-12 row of `docs/architecture/api/commands.md` `## Design decisions`), so no child of `show bgp rib` hides a peer; a name that is a child of `show bgp` still gets the `show bgp` warning | None |
| AC-6 | An interface named like a child of `show interface` | Still refused by `ValidateIfaceName`, unchanged | Interfaces are the one family the 2026-12-11 row keeps refused |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Names a BGP peer `rib` and runs `ze doctor` | config → doctor `post-config` → command tree children → warning | `test/parse/doctor-peer-named-like-child.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `internal/component/command`: shadowed words of a stated list | The words for a list are the children of every command whose default key names it, read from the registry; a child registered later is included | |
| `internal/component/command` (external test package, linking the composition root): census walk | Every command with a default key and children states its list, or that its key names no configured object (AC-2) | |
| `pkg/plugin/rpc`, `internal/component/plugin/server`: Stage 1 member | The new member is validated and reaches the registry; a malformed one is refused with problem, why and fix (AC-4) | |
| One per owner (`bgp/plugins/cmd`, `bgp/plugins/filter_irr`, `bgp/plugins/filter_path_asn`, `pki`, `ike/cmd`, `managed`) | Each owner's default key states its list, and an object named like one of its children is reported with the right pipe form | |
| The doctor check | The warning names the object, the child command and the pipe form, at `warning` severity; a name no child uses gives no finding | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| N-A | The feature takes no numeric input | | | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `doctor-peer-named-like-child` | `test/parse/doctor-peer-named-like-child.ci` | A peer named `rib` gets the warning with `show bgp \| limit peer rib`; the config is accepted | |

## Subsystems changed
- `internal/component/command` - the statement of the list a default key names, and the derivation of the shadowed words
- `pkg/plugin/rpc` - the optional Stage 1 member
- `internal/component/plugin/server` - Stage 1 validation of that member
- `internal/component/doctor` - the `post-config` check
- `internal/component/bgp/plugins/cmd` - `show bgp` states the BGP peer list (`show bgp rib` states none: its default word is an IP form)
- `internal/component/bgp/plugins/filter_irr` - `show bgp irr` states the BGP peer list
- `internal/component/bgp/plugins/filter_path_asn` - `show bgp reject-asn` states its list
- `internal/component/pki` - `show pki certificate` states the certificate list
- `internal/component/ike/cmd` - the IPsec command whose default key names a configured object states it
- `internal/component/managed` - the fleet commands state the device list

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No RPC or config node is added |
| YANG validation constraints | No | No config leaf changes |
| YANG custom validators | No | The warning is not a validation |
| CLI commands/flags | No | No command is added |
| CLI grammar (keyword before value) | No | The judgment order is unchanged |
| Editor autocomplete | No | Completion is unchanged |
| Functional test for new RPC/API | Yes | `test/parse/doctor-peer-named-like-child.ci` |
| Pipe completeness | No | No answer changes |
| Env var registration | No | None added |
| Doctor check for runtime dependencies | No | No runtime dependency is added |
| Doctor code per problem class | Yes | One code for the shadowed name, `warning` severity, `post-config` phase, in `docs/architecture/doctor-and-health-checks.md` |
| Prometheus counters/metrics | No | None |
| BGP family surface (new SAFI / capability / attribute) | No | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | A doctor finding, not a feature |
| 2 | Config syntax changed? | No | None |
| 3 | CLI command added/changed? | No | None |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md`, "Per-command declarations": the new statement beside the default selector |
| 5 | Plugin added/changed? | No | None |
| 6 | Has a user guide page? | Yes | `docs/guide/cli.md`: a name a child command hides, and the warning |
| 7 | Wire format changed? | No | None |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md`, the Stage 1 per-command entry |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | No | None |
| 11 | Affects daemon comparison? | No | None |
| 12 | Internal architecture changed? | Yes | `docs/architecture/doctor-and-health-checks.md`: the check, its code and phase |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived at implementation with `./le spec citation anchors spec plan/post-release/features/spec-cli-name-shadowed-by-child-command.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/architecture/cli/output-and-pipes.md`, the paragraph on the judgment order |

## Design presentation

### What changes

An operator who names a configured object like a child command of the command that selects it (a BGP peer `rib`, a certificate `pem`) gets a `ze doctor` warning that names the object, the child command that hides it, and the pipe form that reaches it. The configuration is accepted as before. The names are read from the command tree, so a new child command is covered without an edit anywhere else.

### Before and after

1. Peer named `rib`. Before: `show bgp rib` runs the RIB command, and nothing says the peer `rib` is reached otherwise. After: `ze doctor` prints a warning naming the peer `rib`, the child command `show bgp rib`, and the fix `show bgp | limit peer rib`.
2. Certificate named `pem`. After: the warning names `show pki certificate pem` and the fix `show pki certificate | limit name pem`.

The commands with a default key and children, from the main session's survey of 2026-12-11 (a reading that the AC-2 registry test replaces): `show bgp` (peer), `show bgp irr` (peer), `show bgp reject-asn`, `show pki certificate`, `show vpn ipsec`, `show fleet device`, `show fleet alarm` and `show fleet divergence` (device), and `show metrics`, whose default key names a metric, not a configured object. `show interface` stays refused by `ValidateIfaceName`. Commands whose default key's kind refuses every child word (`show l2tp tunnel`, `show bfd`, `show route`) need no warning, and the AC-2 test finds them. `show bgp rib` is one of them since 2026-12-12: its default word is an IP form only (`spec-cli-command-rationalization-families` AC-63), so it selects no configured object.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Refuse the name, as interfaces do | The 2026-12-11 row makes it a warning |
| A list of reserved names per owner, like `reservedPeerNames` | A second copy of the command tree (`ai/rules/principles.md`) |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Where the warning is shown | (a) recommended: a `ze doctor` `post-config` warning only, because the editor's validation warnings stop a plain `commit` until the forced commit, which would make the name a refusal the operator overrides at every commit; (b) also an editor validation warning, accepting that stop | |
| C-2 | Who runs the check | (a) the agent's proposal, not yet settled by the main session: one generic `post-config` check reading a statement each owner adds beside its default selector, which needs a new optional Stage 1 member under `pkg/plugin/rpc`; (b) one `registry.DoctorCheckDef` per owner at a config phase, the route `ai/doors/bgp-plugins.md` names for a check over the config tree, each owner reading the child words from the command tree, with no Stage 1 change but the same walk written once per owner | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the `.ci` with a peer named `rib`, failing for want of the warning
   - Tests: `test/parse/doctor-peer-named-like-child.ci`
   - Verify: the doctor answer holds no such warning
2. **Phase: Statement and derivation** -- the list a default key names, compiled-in and at Stage 1, and the shadowed words
   - Tests: the `internal/component/command`, `pkg/plugin/rpc` and `plugin/server` unit tests
3. **Phase: Check and owners** -- the doctor check, each owner's statement, the census walk
   - Tests: the doctor and per-owner unit tests, the census walk, the `.ci`

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Correctness | The pipe form in each warning reaches the object it names |
| Data flow | No list of names exists; the check names no feature |
| Operator errors and doctor codes | The warning names its code, the object and the fix |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| The doctor warning | `test/parse/doctor-peer-named-like-child.ci` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | Object names are printed in a warning: the name kinds already refuse control characters |

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Known Limitations
- Interface names stay refused, by the 2026-12-11 row.

## Checklist

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for end-to-end behavior

### Verification
- [ ] `./le test unit pkg` over `internal/component/command`, `pkg/plugin/rpc`, `internal/component/plugin/server`, `internal/component/doctor` and each owner package the change reaches, run by the main thread
- [ ] `./le test functional parse` for `test/parse/doctor-peer-named-like-child.ci`
