# Spec: interface-monitor-container-names-no-behavior

| Field | Value |
|---|---|
| Status | in-progress |
| Priority | P1 |
| Subsystem | forwarding |
| Release reason | Refuse a setting that has never affected interface monitoring. |
| Scope | config |
| Depends | - |
| Phase | 1/1 |
| Handoff | - |
| Updated | 2026-12-28 |

## Owner decisions (2026-11-24)

| Node | Decision |
|------|----------|
| `interface { monitor { loopback } }` | Delete both nodes from `internal/component/iface/yang/ze-iface-conf.yang` so configuration naming `monitor` is refused as an unknown key. |

## Task

Remove the unused interface monitor container and its loopback leaf. An operator with an old configuration must remove the monitor block. Keep the actual loopback interface and event monitor unchanged.

## Required Reading

- `ai/doors/system.md`, `internal/component/iface/README.md`, `docs/architecture/iface/management.md` and `docs/architecture/config/yang-config-design.md`
  → Constraint: change the registered schema, preserve the interface monitor that watches the backend.
- `docs/architecture/config/syntax.md`, `docs/architecture/testing/ci-format.md`
  → Decision: check the two input grammars with the normal configuration command.

## Current Behavior

The 2026-11-24 decision covers two unused nodes at the end of `ze-iface-conf.yang`. `parseIfaceConfigWithOptions` in `config.go` reads the sibling loopback and its units. It never reads monitor. The original concern about silent acceptance after removal predates the current parser. The hierarchical and set parsers now refuse unknown keys before plugin validation. Check both with a real command.

## Existing Mechanisms

| Mechanism | Where | Current role | Use |
|---|---|---|---|
| Interface schema | `ze-iface-conf.yang` | Declares the monitor container and unrelated loopback | Remove just the two unused nodes. |
| Unknown field | `internal/component/config/parser.go` and `setparser.go` | Both call `unknownNodeLinef` for unknown fields | Reuse this refusal. |
| Unit configuration | `config.go`, `parseIfaceConfigWithOptions` | Reads `ifaceMap["loopback"]` and parses units | Keep a valid loopback control. |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|---|---|---|---|---|---|
| `docs/architecture/iface/management.md` | Facts | Old schema | "In `ba1a94c8be`, the schema accepted `interface monitor loopback`, but the interface plugin read only the separate `interface loopback` container for loopback units. No registered interface kind consumed `monitor`." | agrees | Remove only the unused setting. |
| `docs/architecture/config/syntax.md` | Unknown keys | Parser | "The keys come from the schema of the running build" | agrees | Use the normal unknown key refusal and verify the key it names. |
| `standards/rfc/short/rfc7950.md` | Compliance Checklist | Revision | "[RFC7950-11-1] [MUST] For any published change, a new" | agrees | The project is pre-release under `ai/META-DECISIONS.md`. Add a dated revision before the others. Preserve the module name and namespace. This is an incompatible correction before release, not a procedure for removing definitions from published modules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-01 | "we should use/store the hash of" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-01 | "A fresh download generates the built-in" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-02 | "The interactive CLI and config editor" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-10-12 | "The settings a client gives feature" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-11-24 | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`):" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-11-24 | "BFD client grammar across BGP, OSPFv2/OSPFv3," | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-08 | "A session editor (SSH, attached console)" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-08 | "The adoption offer is by identity" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-08 | "Adopting requires the `config set` permission," | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-08 | "Only the sessions of the same" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-09 | "The config editor's session verbs are" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-11 | "The allow and deny source lists" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-11 | "WireGuard, whose socket the kernel holds," | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-11 | "`policy { address-group <name> }` is" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-11 | "Refuse the commit: a deny, drop" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-11 | "One keyword, `none`, may stand alone" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-11 | "A deny, drop or reject rule" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-11 | "The row above that begins "One" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "Every named definition a config references" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "An address group names each source" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "A list may name a defined" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "Keep `address-group` with `cidr`, `port-group` with" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "A nonempty group with no address" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "The longest matching prefix wins across" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "Equal-length matches on both service lists" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "A management access change that would" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "Protect the entire `policy` root against" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "Investigate chained set lookups and XFRM" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "An address group has at most" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "An address group `url` accepts HTTP" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "Use the group-level `invert yes` modifier" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "`invert yes` applies to `cidr`, `dns`," | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-14 | "The 2026-12-12 row above is narrowed" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-18 | "Add `policy { address-pair-group <name> { pair <id> { source <cidr\|host>; destination <cidr\|host>; } } }`" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-18 | "Add `external` as a 6th mutually" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-20 | "The two 2026-12-18 rows above are" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-21 | "When the same YANG structure or" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-21 | "Use `tcp-mss` for the fixed MSS" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-22 | "Every service that contacts a configured" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-22 | "The source address of the row" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-22 | "Ze has no built-in server. It" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-22 | "An IPsec peer that Ze connects" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-22 | "Completion lists the well-known public DNS" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-24 | "On a service that binds its" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-24 | "The 2026-12-12 `policy` root protection row" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-27 | "The shared draft of the session" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-27 | "Pending changes carry no numbers: a" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-27 | "When Ze cannot tell what the" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-27 | "An entry renamed, saved, and renamed" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-27 | "When you delete an entry in" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-27 | "`discard saved all` clears a shared" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-27 | "`discard force <path>` confirms a discard" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-27 | "Resuming a session that clashes with" | agrees | The schema remains the single source of accepted fields. |
| `docs/architecture/api/process-protocol.md` | Design decisions | 2026-11-23 | "Every engine operation names the message" | agrees | No plugin message changes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | 2026-11-25 | "Engine-to-plugin event delivery never drops events" | agrees | No plugin message changes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | 2026-11-28 | "At boot, a plugin that only" | agrees | No plugin message changes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | 2026-12-06 | "Narrow exception to the 2026-11-23 bus-filter" | agrees | No plugin message changes. |
| `docs/architecture/address-group-owner.md` | Design decisions | 2026-12-11 | "Replace `firewall domain-group` with an address" | agrees | This change leaves the documented contract in place. |
| `docs/architecture/address-group-owner.md` | Design decisions | 2026-12-14 | "Move the bounded change log for" | agrees | This change leaves the documented contract in place. |

## Data Flow

Configuration input → registered YANG schema → parser → validation. An unknown field must stop the load before the interface plugin runs.

## Risks & Assumptions

| ID | Assumption | Basis | Check | Status |
|---|---|---|---|---|
| A-1 | Both parsers reject the old path once the schema omits it | Both parsers have unknown field refusals | `test/parse/iface-monitor-refused.ci` checks the field and exit status for each syntax | confirmed |

| ID | Risk | Mitigation |
|---|---|---|
| R-1 | An overbroad removal could break real loopback units | Require a valid control with a unit and an address. |

## Wiring Test

| Entry point | → | Feature code | Test |
|---|---|---|---|
| `ze config validate` | → | Registered interface schema and configuration parsers | `test/parse/iface-monitor-refused.ci` |

## Acceptance Criteria

| AC ID | Input or condition | Expected behavior |
|---|---|---|
| AC-1 | Hierarchical `interface { monitor { loopback true; } }` | Validation fails at monitor under interface. |
| AC-2 | `set interface monitor loopback false` | Validation refuses monitor even when the leaf has its former default value. |
| AC-3 | Configure a real loopback unit | Validation succeeds. No CLI command or kernel event changes. |

## 🧪 TDD Test Plan

Run the new draft before removing the schema nodes. Check the old acceptance. Remove the nodes and run all three checks with the rebuilt schema. Stress the draft and promote it, then run the parse suite.

## Subsystems changed

- `internal/component/iface/yang/` owns the declaration.
- `test/parse/` covers the command.

### Integration Checklist

| Surface | Applies | Reason |
|---|---|---|
| Schema, completion and config | Yes | Regenerate the schema through the normal build and verify both grammars. |
| Protocol, backend, APIs and CLI verbs | No | No event or command changes. |

### Documentation Update Checklist

| Surface | Applies | Evidence |
|---|---|---|
| Feature and release note | Yes | This change adds the regression to Real-path tests and updates Defect review in `features/interfaces.md`. The After section of `website/changes/fragments/interface-monitor-container-names-no-behavior.md` gives the removal steps. |
| Architecture | Yes | Commit `35a1a0925a` records the old schema and absence of a consumer in Facts in `docs/architecture/iface/management.md`. |
| Guide and syntax | No | `docs/guide/configuration.md` and `docs/features/interfaces.md` describe the real loopback. The grammars in `docs/architecture/config/syntax.md` already reject unknown keys. |
| CLI, API, RPC, SDK, wire, RFC, metadata and counters | No | The only product change is in `ze-iface-conf.yang`. The two command modules and the event bus do not read this setting. |
| Tests and agent discovery | No | The regression uses existing `stdin`, `cmd` and `expect` directives from `docs/architecture/testing/ci-format.md`. |
| Website, wiki and comparison pages | No | The pages below make no claim about the old setting. |

### Public Pages

| Surface | Page, or search | What the change makes wrong or missing | Phase |
|---------|-----------------|----------------------------------------|-------|
| Feature declaration | `features/interfaces.md` | Record the last fix from the October review and the command test. | Closure |
| User documentation | `docs/features/interfaces.md` | Loopback units and backend event monitoring remain separate. | Checked |
| User documentation | `docs/guide/pppoe.md` | The PPPoE keepalive and IPv6 settings are unchanged. | Checked |
| User documentation | `docs/guide/configuration.md` | Its interface table documents the sibling loopback. | Checked |
| Website-only | `website/use-cases/fttp-cpe/index.md` | The example uses PPPoE, delegated prefixes and router advertisements. | Checked |
| Website-only | `website/use-cases/site-to-site-vpn/index.md` | The example uses XFRM and WireGuard. | Checked |
| Comparison | `website/compare/nos/interfaces.md` | The comparison describes link state and supported kinds. No comparison claims this switch controls events. | Checked |
| Wiki | None. Searched `../wiki` for interface monitor, monitor loopback and both former help strings. | No matching page. | Wiki sync |

## Design presentation

### What changes

Remove the unused interface monitor container and its loopback leaf. An operator with an old configuration must remove the monitor block. Keep the actual loopback interface and event monitor unchanged.

### Before and after

1. `interface { monitor { loopback true; } }` was accepted with no effect. Validation now names `monitor` as unknown.
2. `interface { loopback { unit 0 { ipv4 { address [ 192.0.2.1/32 ]; } } } }` remains valid.

### Alternatives set aside

| Alternative | Why set aside |
|---|---|
| Add a dedicated validator | The parsers already refuse a field outside the schema. |
| Implement a new monitoring feature | The owner explicitly chose removal. |

### Documents departed from

None.

### Choices for Thomas

None.

## Implementation Steps

1. Add the command regression and confirm it fails.
2. Add a revision dated 2026-12-28 and delete the two nodes, verify schema, run the regression and update guidance.

### Deliverables Checklist

| Deliverable | Verification method |
|---|---|
| Schema and regression | The 2026-12-28 revision removes only the unused subtree. The Linux regression checks status 1, 1 and 0 and the corresponding diagnostic or success text. |

### Security Review Checklist

| Boundary | Verification method |
|---|---|
| Invalid input | `Parser.parseContainer` and `SetParser.unknownField` reject the removed key at schema lookup. The change adds no runtime operation, allocation, external input path, privilege or dependency. |

### Critical Review Checklist

| Check | What to verify |
|---|---|
| AC-1 and AC-2 | The unknown field is monitor in both cases. Do not accept a generic failure. |
| AC-3 | Verify the real loopback sibling, command verbs and event monitoring remain intact. |

## Owned journal rows

None.

## Implementation Summary

### What Was Implemented

The 2026-12-28 revision of `ze-iface-conf.yang` removes the `monitor`
container under `interface` and its boolean `loopback` leaf. The sibling
`loopback` still uses `interface-unit`. No parser or backend changed.

### Bugs Found/Fixed

The former schema let operators set a value that the interface plugin never
used. `test/parse/iface-monitor-refused.ci` now checks the rejection in
both formats and verifies that a loopback address still validates.

### Documentation Updates

- `features/interfaces.md` lists the command test and closes the finding.
  Row 77 in `plan/records/release-user-defects-by-impact.md` records the fix.
- `docs/architecture/iface/management.md` records the prior behavior in
  Facts at `35a1a0925a`, citing `parseIfaceConfigWithOptions` and the kind
  registry. The news fragment tells operators which lines to remove.
- The work had no earlier commit attributed to this spec. The page lists for
  `internal/component/iface/yang` and `test/parse` and a search of `docs/`,
  `website/` and the wiki for `interface monitor`, `monitor loopback` and the
  former help strings yielded the Public Pages table above. No wiki page
  needs correction.
- The main session ran `./le doc check all` and `./le feature report`
  through `agy-compile run`. The documentation check reported unrelated
  source references and could not build the live catalog during the
  concurrent VPP changes. It reported no issue with this change. The
  feature report lists Interfaces as complete in scope and experimental.

### Deviations from Plan

None.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| none | | | | |

## Implementation Audit

### Requirements from Task

| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Remove the unused subtree | Done | `internal/component/iface/yang/ze-iface-conf.yang` | Removed the container, leaf and default together. |
| Preserve real loopback and monitoring | Done | `internal/component/iface/config.go` and `register.go` | `parseIfaceConfigWithOptions` reads loopback units. The `runEngine` configure callback still calls `StartMonitor` after backend setup. |
| Explain removal | Done | `website/changes/fragments/interface-monitor-container-names-no-behavior.md` | Covers both file formats. |

### Acceptance Criteria

| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `iface-monitor-refused`, block | Names the parent and key. |
| AC-2 | Done | `iface-monitor-refused`, set-line | Rejects the former default too. |
| AC-3 | Done | `iface-monitor-refused`, loopback | Accepts unit 0 with 192.0.2.1/32. The command modules are unchanged. |

### Tests from TDD Plan

| Test | Status | Location | Notes |
|------|--------|----------|-------|
| Discrimination | Done | `ze config validate -` | Both old inputs returned `configuration valid: -` and status 0. The draft failed on the block with expected exit code 1 and actual 0. |
| Linux regression | Done | `test/parse/iface-monitor-refused.ci` | With the revised schema the draft passed once, then 80 of 80 runs in the Linux arm64 QEMU guest with parallelism 4. |
| Promoted test and parse suite | Done | Linux arm64 QEMU, parse suite | `PASS 283 iface-monitor-refused` alone and in the suite. The suite reported 622 passes, 8 other failures and 2 skips. |

### Files from Plan

| File | Status | Notes |
|------|--------|-------|
| `internal/component/iface/yang/ze-iface-conf.yang` | Done | Dated revision and subtree removal. |
| `test/parse/iface-monitor-refused.ci` | Done | Promoted from draft after stress. |

### Audit Summary

The audit covers 11 items. All three acceptance criteria passed. The
suite result above is for the full parse group and includes failures
outside the new test.

The first `TestRepositoryConfigsValidate` attempt stopped at compilation.
Concurrent changes to `internal/plugins/iface/vpp/bond.go` referenced
`GetActiveVPPStartMethod` and `StartMethodExec` before
`internal/component/vpp` defined them. That attempt gives no evidence
about repository configurations. The rerun compiled and examined 5,807 Ze configurations and 262 migrated ExaBGP configurations. It reported 83 findings, including unavailable plugin validators and invalid bus endpoints. None named the removed setting, the loopback control or the new test.

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Refuse the unused configuration | Functional | `iface-monitor-refused` runs `ze config validate -` with the old hierarchy and set syntax. Both exit 1 and name `monitor`. |
| Keep real loopback and monitoring | Functional and source | The same test accepts `interface loopback` with a unit. `runEngine` in `internal/component/iface/register.go` starts the backend monitor via the event bus. No event code changed. |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/interface-monitor-container-names-no-behavior-01a2be35-dc2e-7e23-a840-6c156c2b4f21.md` |
| `./le spec review check` | `review_gate: OK` (2 code files, clean, hashes match) via `agy-compile run` |
| Rounds | 1 |
| Reviewer lenses used | Schema and command wiring, input validation and edge cases, regression coverage and public documentation |

### Run 1

The independent review found 0 BLOCKER and 0 ISSUE in the schema change
and test. Both grammars check the field name before reading its value.
The test checks the exact field in each refusal, including the former
default value, and exercises the sibling loopback through the same command.
The old declaration supplied no runtime guard. Its removal leaves the
command registrations, backend monitoring and message contracts intact.

The main session ran the automated checks through `agy-compile run`.
`./le repo check` reported 48 issues outside this change.
`./le test weakened check` reported two findings in
`internal/le/test/qemu/install_ota_health_test.go`. This work adds one
test and changes no existing test.

### Findings fixed

| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|

## Pre-Commit Verification

### Files Exist (ls)

| File | Exists | Evidence |
|------|--------|----------|
| Regression | Yes | `test/parse/iface-monitor-refused.ci` |
| News | Yes | `website/changes/fragments/interface-monitor-container-names-no-behavior.md` |

### AC Verified (grep/test)

| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Unknown block | `iface-monitor-refused` PASS, exit 1 and `unknown field in interface: monitor` from `Parser.parseContainer` in `internal/component/config/parser.go`. |
| AC-2 | Unknown set key | `iface-monitor-refused` PASS, exit 1 and `unknown field: monitor` from `SetParser.unknownField` in `internal/component/config/setparser.go`. |
| AC-3 | Real loopback | `iface-monitor-refused` PASS, exit 0 and `configuration valid`. In the generated interface schema the only remaining `monitor` nodes belong to `ze-iface-interface-cmd` and `ze-iface-monitor-cmd`. |

### Wiring Verified (end-to-end)

| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze config validate -` | `test/parse/iface-monitor-refused.ci` | Three foreground commands use separate inputs. `runValidationUnansweredWithContext` in `internal/component/config/cli/cmd_validate.go` loads the schema and selects `ParseSetDiagnostics` or `Parser.ParseDiagnostics`. Each assertion checks stdout and exit status. |

### Assumptions Resolved

| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Both grammars refused the removed name in the Linux guest. The successful unit case covers R-1. |

### Documentation Verified

| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Feature, release note and architectural fact | The old schema declared a default of false. `parseIfaceConfigWithOptions` and `register_kind_*.go` have no consumer for that setting. | Yes |
| No change to published instructions | A search for `ze-iface-conf.yang` source links and the old path found real loopback units, backend events and the historical Fact. The two use cases and the comparison cite other fields. | Yes |
| Other contracts and test infrastructure | The schema diff adds a revision and removes only the unused configuration. No command, protocol, SDK, event, test runner or runtime dependency changed. | Yes |
