# Spec: editor refusal names the active entry

<!-- DESIGN-TIME template: everything that must exist BEFORE code is written.
     The closure half (Implementation Summary, Audit, Goal Validation, Review
     Gate, Pre-Commit Verification, Mistake Log) lives in
     plan/templates/TEMPLATE-CLOSURE.md and is APPENDED by /ze-close at step 1.
     Do not copy it in advance: sections copied 300 lines ahead of their use
     reach closure untouched, the ones created when needed get filled. -->

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | config |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | In the config editor, a BGP refusal about an entry written beside a deactivated twin names the twin, and its fix line (a `deactivate` line included) acts on the twin. The editor's messages and fix lines are a shipped feature, and these give a wrong answer. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-05 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Provenance.** Found 2026-12-05 by the main thread during the config-printer
review work (`plan/handover/2026-12-04-config-printer-review-findings.md`,
item 18). That work fixed the reactor peer pass and left the paths below. It
is recorded in `plan/journal/identity-default-hides-a-mapping.md`, row of
2026-12-05 on BGP config refusals. It is too large for that work, because its
fix needs one design across every producer.

**The problem.** A list entry written beside a deactivated entry under the
same key is stored under a generated key. `peer edge` written after
`inactive: peer edge` is stored as `edge#1`, and `Tree.ListEntryKey` keeps the
key as written, `edge`. The editor validates the configuration without its
deactivated entries, and `PruneInactive` leaves the active repeat under its
written key, so in that tree the active entry is named `edge`. At the editor
prompt, `edge` addresses the deactivated twin. A message that names the
active entry by that key points the operator at the wrong entry, and a `fix:`
line built from it changes the twin and leaves the faulty entry as it was.

**What is already right.** The reactor peer parser's refusals are typed
(`infra.BGPPeerRefusal`). `engineRefusalIssue`
(`internal/component/cli/validator.go`) translates one back to the key the
candidate stores the peer under, so its `fix:` line sets the active peer.
`docs/guide/config-editor.md`, in the paragraph on deactivated entries,
promises this: the active `peer edge` written after `inactive: peer edge` is
`peer edge#1`, and its fix line sets the active peer, never its deactivated
twin. `engineRefusalIssue` relays in the engine's words a refusal that a layer
above the peer parser wrapped. The same paragraph says a plugin's own refusal
names the entry as written. That sentence describes the current behaviour. It
is not the fix.

**What still names the pruned key.** The producers below were read at their
source on 2026-12-05. They are the set known when this skeleton was written,
not a census: other refusals in the same packages name a peer or a group the
same way, and the design owes the full census of every BGP configuration
refusal that names a peer or a group, on every path the editor and the web
reach.

| Producer | What it names |
|----------|---------------|
| `insertForPeer`, `insertionHolds`, `requiredInsertionRefusal` (`internal/component/bgp/config/filter_insertion.go`) | `peer <name>` in filter-list and filter-insertion refusals |
| `compileLibraryChains` (`internal/component/bgp/config/library_chains.go`) | `peer <name>` in import and export chain refusals |
| `hasFlowSpecFamily` (`internal/component/bgp/config/flowspec_binding.go`) | `peer <name>` with an unregistered family |
| `buildPeerPopulationsWithResolved` (`internal/component/bgp/config/peers.go`) | the `bgp/peer/<key>` path of filter policies, `peer <name>` in the two `validateChainNames` refusals of its import and export filters, and `peer <name>` when connect and accept are both false |
| `validateExportPolicyReferences` (`internal/component/bgp/config/peers.go`) | a `deactivate <location>` fix line built by `config.FormatEditPath`, which deactivates the twin |
| `validateFilterPolicies` (`internal/component/bgp/config/redistribution.go`) | the `bgp/group/<key>`, `bgp/group/<key>/peer/<key>` and `bgp/peer/<key>` paths of a policy layer |
| `ResolveBGPTree`, `checkDuplicateRemoteIPs` (`internal/component/bgp/config/resolve.go`) | group and peer names in name-validation, duplicate-name (grouped and standalone) and duplicate-address refusals |
| `resolveDynamicGroup` (`internal/component/bgp/config/resolve.go`) | `bgp/group <name>` in every dynamic-group template refusal, so a group twin `g#1` is named `g` |
| `Editor.validateStagedTree` (`internal/component/cli/editor_commit.go`), the web commit door | wraps the error of the injected pre-commit validator, `config/cli.ValidateContent` on the web, as `validation: <text>`, with the text unchanged |
| `ConfigValidator.ValidateTransition` (`internal/component/cli/validator.go`) | appends the plugin-verify error (`pluginVerifyTransitionError`), which names the entry as written |

**Candidates, not designed.** Two shapes came up. In the first, every producer
returns a typed refusal that names the entry, as `infra.BGPPeerRefusal` does,
and the editor translates it where it holds the map from pruned key to storage
key. In the second, one place that every message passes translates it.
Matching text is unsafe for the second shape, because a key can occur inside
another word or value. The design picks one shape for every producer above,
the web door and the plugin-verify text. It also answers which key a message
names outside the editor (`ze config validate` on a file, the daemon log),
where the operator reaches the entry by the file text and the generated key
does not exist.

**Goal.** Every refusal and `fix:` line the editor shows, on SSH and on the
web, names the entry the operator reaches at the prompt.

## Required Reading

<!-- NEVER tick [ ] to [x] -- these checkboxes are template markers, not progress. -->

### Architecture Docs
- [ ] `docs/guide/config-editor.md` - the paragraph on deactivated entries and the `fix:` lines the editor promises
  → Constraint: (fill during research)
- [ ] `docs/architecture/cli/error-surface.md` - where a refusal appears on each surface
  → Constraint: (fill during research)

**Key insights:** (fill during research)

## Current Behavior (MANDATORY)

**Source files read:** (2026-12-05, when this skeleton was written)
- [ ] `internal/component/cli/validator.go` - `ValidateTransition`, `bgpPeerErrors`, `engineRefusalIssue`: the typed peer refusal is readdressed, a wrapped one is relayed in the engine's words
- [ ] `internal/component/bgp/config/filter_insertion.go` - `insertForPeer`, `insertionHolds`, `requiredInsertionRefusal` name `ps.Name`
- [ ] `internal/component/bgp/config/library_chains.go` - `compileLibraryChains` names `ps.Name`
- [ ] `internal/component/bgp/config/flowspec_binding.go` - `hasFlowSpecFamily` names `peer.Name`
- [ ] `internal/component/bgp/config/peers.go` - `buildPeerPopulationsWithResolved` and `validateExportPolicyReferences` use the tree key
- [ ] `internal/component/bgp/config/redistribution.go` - `validateFilterPolicies` uses the tree key
- [ ] `internal/component/bgp/config/resolve.go` - `ResolveBGPTree`, `checkDuplicateRemoteIPs` use the tree key
- [ ] `internal/component/config/tree.go` - `Tree.ListEntryKey`
- [ ] `internal/component/config/prune.go` - `PruneInactive`, `pruneNode`: after removing deactivated entries, `promoteListRepeats` gives a survivor written under a removed entry's key that key
- [ ] `internal/component/cli/editor_commit.go` - `Editor.validateStagedTree` wraps the injected validator's text
- [ ] `internal/component/bgp/config/resolve.go` - `resolveDynamicGroup` names the group by its tree key
- [ ] `internal/component/config/edit_path.go` - `FormatEditPath`

**Behavior to preserve:** a configuration with no deactivated twin keeps every message as it reads today.

**Behavior to change:** (fill during design)

## Existing Mechanisms (MANDATORY)

A skeleton may leave this table partial; the design completes it.

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Typed peer refusal | `infra.BGPPeerRefusal`, the reactor peer parser | Carries a refusal of one peer as a value naming the peer, its reason and the setting that ends it | extends: the candidate shape for the remaining producers |
| Editor translation to the storage key | `engineRefusalIssue`, `activePeer`, `candidateRefusal` (`internal/component/cli/validator.go`) | Readdresses a typed peer refusal and a section value refusal to the key the candidate stores the entry under | extends: the place the remaining refusals are readdressed |
| Written key of a repeated entry | `Tree.ListEntryKey` (`internal/component/config/tree.go`) | Answers the key a repeat was written under beside its generated storage key | extends: the source of the pruned-to-storage key map |
| Pruning of deactivated entries | `PruneInactive` (`internal/component/config/prune.go`) | Removes deactivated entries; the active repeat stays under its written key | does not apply: the pruned tree stays what validation judges |
| Edit path of a fix line | `config.FormatEditPath` (`internal/component/config/edit_path.go`) | Spells the location a `deactivate` or `set` fix line names | extends: it must be given the storage key |

## Design documents

(fill during design: `./le spec design documents spec plan/release/fixes/spec-editor-refusal-names-the-active-entry.md` once `## Subsystems changed` names its directories)

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| [page] | [section heading] | [what derived it] | "[verbatim span]" | [agrees / departs] | [why] |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- [Where data enters: wire bytes, API command, config, plugin message]
- [Format at entry]

### Transformation Path
1. (fill during design)

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| (fill during design) | | No |

### Integration Points
- (fill during design)

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | (fill during design) | | | | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | (fill during design) | | |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| (fill during design) | → | (fill during design) | (fill during design) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | In the editor, `inactive: peer edge { ... }` then an active `peer edge { ... }` (stored `edge#1`), and the same for a peer inside a group, refused by every BGP configuration refusal that names a peer or a group (the census the design owes, which includes each producer in the Task table) | Every message names `peer edge#1`, and every `fix:` line, the `deactivate` line included, run as printed, changes the active entry | The same configuration without the twin keeps naming `peer edge`, because there the written key and the storage key are equal |
| AC-2 | A dynamic group written beside a deactivated twin (`g#1`) that the template check refuses | The refusal names `g#1`, and its fix line acts on the active group | None beyond AC-1's |
| AC-3 | The configuration of AC-1 committed through the web commit door | The web shows the same text and fix lines as the SSH editor | None: both surfaces run the same validation |
| AC-4 | A plugin's in-process verifier refuses the active entry of AC-1 during `ValidateTransition` | The message names the entry the operator reaches at the prompt, and `docs/guide/config-editor.md` describes that instead of saying a plugin's refusal names the entry as written | None |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| (fill during design) | | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| (fill during design) | | An operator with a deactivated twin runs the printed fix line and the active entry changes | |

## Subsystems changed
<!-- Filled at design: one bullet per directory, never a file. -->
- `internal/...` - [what changes there]

## Implementation Steps

1. (fill during design)

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `identity-default-hides-a-mapping.md` | 2026-12-05 | BGP config refusals at the editor prompt name the deactivated twin |

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] The targeted tests for what changed pass, run by the main thread: `./le test unit pkg path internal/component/cli/` and `./le test unit pkg path internal/component/bgp/config/`, and the editor suite `./le test functional editor`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only
