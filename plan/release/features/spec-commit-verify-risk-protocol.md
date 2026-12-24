# Spec: commit-verify-risk-protocol

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | config |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | Operators committing remotely need plugins (including external plugins) to see the committing session origin and resolved egress route during verify, report structured risk warnings, and hold risky plain commits behind `commit confirmed` or `commit now force` while `commit verify` exercises the live verify-only pipeline without mutating state |
| RFC gaps | - |
| Depends | - |
| Phase | 4/4 |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-24 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Today, Ze's configuration verification pipeline separates two checks that
operators need together before a live commit:

1. `commit verify` (SSH `Model.cmdCommitVerify`, Web `EditorManager.verifyCommit`
   via `Editor.VerifySession`) runs only static YANG and custom-section
   validation. It never invokes the daemon's live plugin `config-verify` or
   `config-operation-verify` phases, so runtime backend refusals and plugin
   warnings appear only when an operator commits.
2. During live transactions, `rpc.ConfigVerifyInput`,
   `rpc.ConfigOperationVerifyInput`, `transaction.VerifyEvent`, and
   `transaction.ConfigOperationVerifyEvent` carry no commit origin or resolved
   management-session route, and `rpc.ConfigVerifyOutput` /
   `transaction.VerifyAck` carry no structured warnings. Only the central
   `sourceaccess.CheckCommitLockout` guard sees `CommitOrigin`, and it can
   reason only about direct service ACL and interface-VRF lockouts — not about
   a BGP peer, static route, OSPF area, IS-IS circuit, firewall rule, policy
   route, or external plugin change that might drop the operator's live SSH or
   API path.

**Goal.** Extend Ze's existing configuration transaction verification protocol
additively so that:

- Optional commit `Origin` (including the hub-resolved `SessionRoute` for the
  committing session's remote IP) travels on both section and operation verify
  events and RPC inputs, identically for internal (`DirectBridge`) and external
  JSON-RPC plugins.
- Optional structured `Warnings` (`code`, `severity`, `subject`, `message`,
  `fix`) travel back on section and operation verify outputs, acks, and
  `TxResult`.
- Plugins opt in via `sdk.Plugin.OnConfigVerifyWithContext` (and
  `OnConfigOperationVerifyWithContext`) while existing `OnConfigVerify` stays
  unchanged and emits zero warnings.
- `TxCoordinator.VerifyOnly` runs the live section and operation verify phases
  without applying or mutating state, discarding staged OPEN capabilities via
  `EventVerifyAbort`.
- `TxCoordinator.Execute` gates the Phase 1 to Phase 2 transition: when any
  plugin emits a warning with severity `"risk"` on a remote commit
  (`!origin.LocalVerified`) where neither `origin.Confirmed` nor `origin.Force`
  is set, the transaction aborts before Phase 2 with a structured operator
  refusal listing each risk warning and fix (`commit confirmed <seconds>` or
  `commit now force`). Direct ACL/VRF lockouts checked by
  `sourceaccess.CheckCommitLockout` remain hard-gated on `commit confirmed`
  and are never bypassed by `force`.
- The hub resolves `SessionRoute` once per verify or commit from
  `origin.RemoteIP` (reusing `iface.sessionPath` / route lookup), and owning
  plugins (`iface`, `bgp`, `ospf`, `isis`, `static`, `firewall`, `policyroute`)
  emit `"risk"` warnings for changes that threaten that path; external plugins
  participate automatically over the same wire fields.
- `commit verify` invokes the live verify-only pipeline across SSH, Web, and
  API, and `origin.Force` plumbs consistently across SSH, Web, REST, gRPC, and
  gNMI commit entry points. `origin.Confirmed` is supported on SSH and Web
  (which open automatic rollback windows); REST, gRPC, and gNMI refuse
  `confirmed=true` / `ze-commit-confirmed=true` because they have no automatic
  rollback window. MCP exposes no config commit tool.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/config/transaction-protocol.md` - stream transaction phases, verify events, capability staging
  → Constraint: verify is non-destructive; candidate OPEN capabilities staged during verify are installed only at the first apply (`installStagedCapabilities`), so `EventVerifyAbort` cleanly discards them on `VerifyOnly`.
- [ ] `docs/architecture/api/process-protocol.md` - plugin RPC framing, `config-verify`, `config-operation-verify`, capability declaration wrapping
  → Constraint: `DirectBridge` and external JSON-RPC transport share the same callback map and JSON payloads; `composeCapabilityVerify` wraps `callbackConfigVerify` and must preserve `Warnings` alongside `Capabilities`.
- [ ] `docs/architecture/config/yang-config-design.md` - management commit lockout guard and commit confirmation contract
  → Constraint: direct management access lockouts remain hard-gated on `commit confirmed` and are never overridden by `force`.
- [ ] `docs/architecture/api/architecture.md` - API config session delta commits and surface parity
  → Constraint: REST, gRPC, and gNMI config sessions commit recorded deltas only; origin confirmation and force fields must travel without changing delta merge semantics.
- [ ] `docs/guide/config-editor.md` - operator-facing `commit verify`, `commit confirmed`, and `commit now force` grammar
  → Constraint: `contract.ParseCommit` is the single commit grammar shared by SSH and Web editors.

**Key insights:**
- `sdk.Plugin.composeCapabilityVerify` already decodes `rpc.ConfigVerifyOutput` from the plugin's own verify callback, attaches `Capabilities`, and re-marshals it; keeping `Warnings` on `rpc.ConfigVerifyOutput` preserves warnings automatically without extra plumbing.
- `configTxBridge` encodes `phaseEnvelope` for both `VerifyEvent` and `ApplyEvent`; adding an optional `Origin` field to `VerifyEvent` and `phaseEnvelope` keeps the existing `ApplyEvent` bytes unchanged when omitted (`omitempty`).
- `iface.sessionPath` already resolves the egress device and tunnel outer devices for a remote IP; extending or wrapping that lookup into a reusable `SessionRoute` snapshot lets the hub resolve the session path once per commit/verify.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `pkg/plugin/rpc/types.go` - defines `ConfigVerifyInput` (`Sections`), `ConfigVerifyOutput` (`Status`, `Error`, `Capabilities`), `ConfigOperationVerifyInput` (`TransactionID`, `Operation`, `DeadlineMS`), and `ConfigOperationVerifyOutput` (`Status`, `Error`).
- [ ] `pkg/plugin/sdk/sdk_callbacks.go` - `OnConfigVerify` registers `callbackConfigVerify`; `configVerifyCallback` unmarshals `rpc.ConfigVerifyInput`, checks `configApplyRegistered`, runs `fn(input.Sections)`, and returns `marshalStatusOK(nil)`.
- [ ] `pkg/plugin/sdk/capability_declaration.go` - `composeCapabilityVerify` wraps `callbackConfigVerify` to attach candidate `Capabilities` on `rpc.StatusOK`.
- [ ] `internal/core/sourceaccess/commit_guard.go` - defines `CommitSurface`, `CommitOrigin` (`Surface`, `RemoteAddr`, `LocalAddr`, `LocalVerified`, `Confirmed`, `SupportsConfirm`), and `ConfirmFix`.
- [ ] `internal/component/config/transaction/types.go` - defines `VerifyEvent`, `ConfigOperationVerifyEvent`, `VerifyAck`, and `ConfigOperationVerifyAck` with no `Origin` or `Warnings` fields.
- [ ] `internal/component/config/transaction/orchestrator.go` - `TxCoordinator.Execute` runs `runVerify`, then operation planning/verify or section apply; `TxResult` has no `Warnings` field and there is no `VerifyOnly` method.
- [ ] `internal/component/config/transaction/executor.go` - `OperationExecutor.Verify` dispatches `ConfigOperationVerifyEvent` and waits on `ConfigOperationVerifyAck`, discarding any extra fields.
- [ ] `internal/component/config/transaction/topics.go` - defines `EventVerifyAbort`, `EventVerifyOK`, `EventVerifyFailed`, `EventOperationVerifyOK`, and `EventOperationVerifyFailed`.
- [ ] `internal/component/plugin/ipc/rpc.go` - `SendConfigVerify` wraps `sections` into `rpc.ConfigVerifyInput`; `SendConfigOperationVerify` sends `rpc.ConfigOperationVerifyInput`.
- [ ] `internal/component/plugin/server/config_tx_bridge.go` - `phaseKind.runRPC` calls `conn.SendConfigVerify` with no origin and returns only `(statusErr, declared, err)`; `subscribeOperationVerify` calls `conn.SendConfigOperationVerify` and drops non-error outputs.
- [ ] `internal/component/plugin/server/config_tx_capabilities.go` - `stageVerifiedCapabilities` stages candidate declarations during verify; `installStagedCapabilities` publishes them only on the first apply.
- [ ] `internal/component/plugin/server/reload_tx.go` - builds `configTxBridge` and `TxCoordinator`, calls `coordinator.Execute(ctx, diffs)`, and records `PluginSteps`.
- [ ] `internal/component/iface/instance_lockout_path.go` - `sessionPath` walks egress devices and tunnel parents for a remote IP.
- [ ] `internal/component/cli/contract/commit.go` - defines `CommitVerify`, `CommitConfirmed`, `CommitNow`, `CommitForce`, and `ParseCommit`.
- [ ] `internal/component/cli/editor_commit.go` - `VerifySession` runs static `validateStagedTree` only; `CommitSessionWithOrigin` runs `sourceaccess.CheckCommitLockout`.
- [ ] `internal/component/cli/model_commands_commit.go` - `cmdCommitVerify` calls `m.validateCommit()` only, never calling daemon verify.
- [ ] `internal/component/web/editor_commit_window.go` - `runCommitFrom` routes `CommitVerify` to `m.verifyCommit(username)` (static only) and passes `sourceaccess.RemoteCommitOrigin` to `commitWithOrigin`.
- [ ] `internal/component/api/config_session.go` - `checkConfigSessionLockout` calls `sourceaccess.CheckCommitLockout`; `commitSession` stages and invokes `onCommit` with no verify-only endpoint or `Confirmed`/`Force` flags.

**Behavior to preserve:**
- Existing `OnConfigVerify` and `OnConfigOperationVerify` handlers continue to compile and behave identically, emitting zero warnings.
- Existing plugins (including older external plugins) that ignore `Origin` and omit `Warnings` remain wire-compatible.
- `sourceaccess.CheckCommitLockout` remains hard-gated on `commit confirmed` for direct service ACL and interface-VRF lockouts; `force` never bypasses it.
- Staged OPEN capabilities are never installed during `VerifyOnly` and are discarded on `EventVerifyAbort`.
- Existing `DirectBridge` and external JSON-RPC transport parity holds for every callback and payload.
- API config sessions (REST, gRPC, gNMI) continue committing deltas only.

**Behavior to change:**
- Add additive `Origin` (including `SessionRoute`) to verify events and RPC inputs, and additive `Warnings` to verify outputs, acks, and `TxResult`.
- Add opt-in `OnConfigVerifyWithContext` and `OnConfigOperationVerifyWithContext` on `sdk.Plugin`.
- Add `TxCoordinator.VerifyOnly` and the Phase 1 to Phase 2 `"risk"` warning gate in `TxCoordinator.Execute`.
- Resolve `SessionRoute` once in the hub per verify or commit and pass it to `configTxBridge` / `TxCoordinator`.
- Add owning-plugin risk checks in `iface`, `bgp`, `ospf`, `isis`, `static`, `firewall`, and `policyroute`.
- Wire `commit verify` across SSH, Web, and API to the live verify-only pipeline, and plumb `origin.Confirmed` / `origin.Force` across SSH, Web, REST, gRPC, gNMI, and MCP.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Stream config transaction protocol | `internal/component/config/transaction/orchestrator.go` `TxCoordinator`; `types.go` | Runs Phase 1 verify (section + operation), Phase 2 apply, Phase 3 commit | Extends: adds `Origin` on verify events, `Warnings` on acks and `TxResult`, `VerifyOnly`, and the Phase 1 to Phase 2 `"risk"` gate |
| Plugin verify RPC and SDK callback | `pkg/plugin/rpc/types.go` `ConfigVerifyInput`/`Output`; `pkg/plugin/sdk/sdk_callbacks.go` `OnConfigVerify` | Sends candidate sections and receives `status`/`error`/`capabilities` | Extends: adds optional `Origin` and `Warnings`, plus opt-in `OnConfigVerifyWithContext` and `OnConfigOperationVerifyWithContext` |
| Capability declaration wrapping | `pkg/plugin/sdk/capability_declaration.go` `composeCapabilityVerify` | Wraps `callbackConfigVerify` to attach candidate `Capabilities` | Extends: preserves `Warnings` when re-marshaling `ConfigVerifyOutput` |
| Capability verify staging | `internal/component/plugin/server/config_tx_capabilities.go` `stageVerifiedCapabilities` | Stages candidate capabilities during verify and installs them only at first apply | Extends: `VerifyOnly` publishes `EventVerifyAbort` so staged declarations are discarded cleanly |
| Management commit lockout guard | `internal/core/sourceaccess/commit_guard.go` `CommitOrigin`, `CheckCommitLockout` | Blocks direct ACL/VRF self-lockouts unless `Confirmed` or `LocalVerified` | Extends: reuses `CommitOrigin` (adding `Force` and `SessionRoute` snapshot) without weakening `CheckCommitLockout` |
| Session egress path resolution | `internal/component/iface/instance_lockout_path.go` `sessionPath` | Resolves outgoing devices and tunnel parents for a remote IP | Extends: surfaces a read-only `SessionRoute` snapshot (egress interface, VRF, route prefix, route protocol, next hop) for the hub to compute once per verify/commit |
| Commit grammar contract | `internal/component/cli/contract/commit.go` `ParseCommit`, `CommitVerify` | Single commit grammar shared by SSH and Web editors | Does not apply: grammar already defines `commit verify`, `commit confirmed <seconds>`, and `commit now force` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/config/transaction-protocol.md` | 2. Transaction Phases | `internal/component/config/transaction/orchestrator.go` | "Verification is non-destructive: no state changes, no side effects." | agrees | `VerifyOnly` runs section and operation verify only and emits `EventVerifyAbort`, discarding staged OPEN capabilities without mutating state |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message" | agrees | Reuses existing `config-verify` and `config-operation-verify` callbacks with additive optional fields |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A management access change that would lock out the committing session requires a confirmed commit with automatic rollback." | agrees | Direct ACL/VRF lockouts stay hard-gated on `commit confirmed`; `force` overrides only plugin `"risk"` warnings, never `CheckCommitLockout` |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-14 | "An API config session (REST, gRPC," | agrees | Preserves delta commits while plumbing `Confirmed` and `Force` flags and exposing verify-only |
| `standards/rfc/short/rfc7950.md` | Compliance Checklist | the governing standard of a valid configuration | "[RFC7950-8.1-2] [MUST] The running configuration datastore MUST always be valid." | agrees | VerifyOnly and the risk gate preserve valid running datastore state before applying changes |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "With no daemon running, a command" | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start interfaces first, then configured SSH" | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start eligible routing protocols in ascending" | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start configured SSH without waiting for" | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Stagger eligible routing protocol starts by" | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "The three ordering decisions of 2026-12-13" | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "Order BGP in the routing configuration" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start Looking" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie (matching" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC profile" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "A browser that presents no credential" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The shared-secret authentication mode, and the" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows the" | agrees | Not touched |
| `docs/architecture/mcp/overview.md` | Design decisions | decision of 2026-12-22 | "MCP gives no access to a" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "A pipe operation works on the answer of the command before it." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "When BGP graceful restart is enabled," | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "In `\| text` and `\| table` output," | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "`show bgp peer` and `show bgp family`" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "Interface admin state (`up`/`down`), MTU, MAC" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "The shell commands `ze interface up`," | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich," | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "`\| status` and `\| summary` are" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Human rendering (`\| text` and `\| table`)" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "Identity-keyed maps no longer exist in" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "`peer` vs `address` field names across" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Uniform route payload shape and pipe" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "Every command that has `\| limit`" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "When the one word typed after" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "A word left over after a" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "Every command declares, for each of" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "On `show bgp` and `show bgp rib`," | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-13 | "Before the first release Ze owes" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "A command may not register a" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-11 | "A configured object whose name is" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "The one word typed after `show bgp rib`" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "`\| limit` is pre-processing: it narrows" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "The BGP peers are their own" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "`show bgp peer` answers the peer" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "`show bgp \| summary` answers the" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "In `\| text` and `\| table`," | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-15 | "A transition row of `show bgp peer \| history`" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Every operational JSON key and every" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "On `show bgp peer`, the default" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "Thomas said (voice-transcribed) “we also want" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "On `show bgp peer`, `\| limit asn 65001`" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "On `show bgp peer`, `name` selects" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-21 | "A named commit holds announcements through" | agrees | Not touched |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-11 | "Replace `firewall domain-group` with an address" | agrees | Not touched |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-14 | "Move the bounded change log for" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The rule of 2026-11-23 above, that" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The two rows of 2026-11-26 above" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own implied" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "When a plugin whose `mandatory` value" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Keep existing plugin failure handling. This" | agrees | Keeps existing plugin failure handling; changes verify warnings only |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`)" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-18 | "The two reactor commands that write" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "A firewall term's `source-address` and `destination-address`" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "Ze provides the built-in `admin` and" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default a second" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "Ze never starts with a policy" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path:" | agrees | Not touched |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "The RIB owes no order between" | agrees | Not touched |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-14 | "Ze itself never reads or uses" | agrees | Not touched |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Ze CLI commands obtain their DNS" | agrees | Does not query host DNS |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Local CLI DNS configuration lives in" | agrees | Not touched |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | decision of 2026-12-16 | "RIB code the reactor code" | agrees | Not touched |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "A peer filtered by IRR does" | agrees | Not touched |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "Lists refresh at the configured interval." | agrees | Not touched |
| `docs/architecture/provisioning/image-server.md` | Design decisions | decision of 2026-12-22 | "An enabled image server names the" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "An install of Ze that is" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The launcher runs the latest installed" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The systemd unit that ze install" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Old versions are kept: installing a" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The version commands take the spelling" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "There is no install.sh. The Linux" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Ze does not require root to" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "A first-release version directory holds ze" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-12-06 | "On vendor Linux kernels, the generated" | agrees | Not touched |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | decision of 2026-12-18 | "The IPsec engine (the `ike` plugin)" | agrees | Not touched |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "A reload that changes the certificate" | agrees | Not touched |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "Thomas chose “Allow first provisioning and" | agrees | Not touched |
| `docs/architecture/cli/command-completion.md` | Design decisions | decision of 2026-12-10 | "A keyed `\| limit` key that" | agrees | Not touched |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "The BGP RIB resolves next hops" | agrees | Not touched |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision of 2026-12-22 | "A RADIUS or TACACS+ server that" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-08 | "`ze config edit -f` refuses a" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-18 | "`connection md5` of a BGP peer," | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-23 | "A BGP configuration where the address" | agrees | Not touched |
| `docs/architecture/meta/role.md` | Design decisions | decision of 2026-12-07 | "Follow the RFC, BIRD and FRR" | agrees | Not touched |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init` claims every discovered device" | agrees | Not touched |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init --confirm` takes only an" | agrees | Not touched |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-12-06 | "Interface admin state (`up`/`down`), MTU, MAC" | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "A peer with `rib from disable`" | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API" | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary" | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated ExaBGP" | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`)" | agrees | Not touched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-08 | "The token-position rule for operational commands" | agrees | Not touched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "The BGP Egress Peer Engineering and" | agrees | Not touched |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision of 2026-11-25 | "For a declared device that has" | agrees | Not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The looking glass may serve plain" | agrees | Not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The web and looking glass use" | agrees | Not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A certificate that cannot be presented" | agrees | Not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "In `open` mode the RFC 8522" | agrees | Not touched |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-12 | "Static policy groups hold values without" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "All firewall tables referencing a dynamic" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "Refresh the shared expiry of a" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-13 cross-table row above is" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "Preserve learned `dynamic` group entries and" | agrees | Not touched |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-19 | "`ze_exabgp` is a dependent gate of" | agrees | Not touched |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-21 | "Every shipped optional feature is default-on" | agrees | Not touched |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active saved" | agrees | Not touched |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "During a live configuration restore, stage" | agrees | Not touched |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Keep the BGP graceful-restart marker beside" | agrees | Not touched |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Whenever a setting has an environment" | agrees | Adds no new env var setting |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Configuration settings remain in their own" | agrees | Adds no config leaf or env override |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "The precedence order in the first" | agrees | Adds no env var or CLI option precedence change |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "An environment-only bootstrap variable" | agrees | Not touched |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Syslog accepts hostnames as well as addresses" | agrees | Not touched |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Logging configuration lives under `system { log { ... } }`" | agrees | Not touched |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "`system { log { syslog { ... } } }` supports multiple syslog hosts" | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "The proposed alarm defaults apply together." | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "Thomas chose the following rule for" | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "When a critical alarm becomes visible" | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "For Force complete on a staged" | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "Thomas chose “Add the device Alarms" | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-12-07 | "Do not build the fleet interface" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze refuses to run VPP unmanaged." | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze knows how to manage and restart an external VPP:" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a failure, when the VPP process is alive," | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "When VPP could have crashed or stopped forwarding," | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "One timer: the alive test and" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "As soon as a loss is declared," | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "has exactly two forms. (1)" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Blackholing during the restart is accepted." | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "systemd configuration: Ze cannot be sure" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Two limits. The alive test and" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Form (1) adopts on the presence" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "A recovery deadline and a crash-loop" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a withdrawal Ze keeps retrying" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "The VPP loss itself triggers no" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "A process on VPP's API socket whose pidfd does not resolve to the configured systemd unit is reported, never refused or killed" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Ze starts VPP only in a way that it controls:" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Who starts VPP and which VPP runs are two questions." | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "On a Linux server the `ze` program carries Ze's VPP" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Without Ze's own VPP, Ze refuses to run the VPP backend." | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "A DEB, an RPM and every other package carry the same single `ze` program" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Ze does not work with a VPP that is not its own:" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "The time between two tries to start VPP doubles," | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "After a withdrawal for repeated crashes, the VPP-backed interfaces come up" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Ze's own VPP build is always installed with Ze:" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Ze starts only its own VPP," | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Every Ze patch is ported to" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Every appliance image carries Ze's VPP," | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "means this: nFPM stays the" | agrees | Not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "VPP is post-release. The first release" | agrees | Not touched |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop" | agrees | Not touched |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "A condition-flip rebuild of a direct" | agrees | Not touched |
| `docs/features/dns-resolver.md` | Design decisions | decision of 2026-12-14 | "Ze itself never reads or uses" | agrees | Not touched |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-11-22 | "Graceful Restart and Long-Lived Graceful Restart" | agrees | Not touched |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-10-14 | "Preserve LLGR_STALE on every further advertisement" | agrees | Not touched |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-10-14 | "Toward an IBGP neighbour without LLGR" | agrees | Not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | "Ze excludes BGP route-flap dampening (RFC" | agrees | Not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | "Interface and neighbor change re-advertisement runs" | agrees | Not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "The unit of an interface or" | agrees | Not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "A peer's link scope is published" | agrees | Not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "A commit that removes an address BGP uses is refused." | agrees | Not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "The loss of its local address does not stop an established session." | agrees | Not touched |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-12-09 | "A Ze release is named YY.WW.DR:" | agrees | Not touched |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-12-17 | "R in YY.WW.DR is the build's number within its UTC day," | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup" | agrees | Not touched |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | decision of 2026-12-04 | "When a primary link fails, fib-kernel" | agrees | Not touched |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | decision of 2026-12-04 | "Fast-reroute metrics are split by layer:" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "we should use/store the hash of" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config editor" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "The settings a client gives feature" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`):" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "BFD client grammar across BGP, OSPFv2/OSPFv3," | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "A session editor (SSH, attached console)" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "The adoption offer is by identity" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Adopting requires the `config set` permission," | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Only the sessions of the same" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-09 | "The config editor's session verbs are" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "The allow and deny source lists" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "WireGuard, whose socket the kernel holds," | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "`policy { address-group <name> }` is" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "Refuse the commit: a deny, drop" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "One keyword, `none`, may stand alone" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "A deny, drop or reject rule" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "The row above that begins" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Every named definition a config references" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group names each source" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A list may name a defined" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Keep `address-group` with `cidr`, `port-group` with" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A nonempty group with no address" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "The longest matching prefix wins across" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Equal-length matches on both service lists" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Protect the entire `policy` root against" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Investigate chained set lookups and XFRM" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group has at most" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group `url` accepts HTTP" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Use the group-level `invert yes` modifier" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "`invert yes` applies to `cidr`, `dns`," | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-12 row above is narrowed" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "Add `policy { address-pair-group <name> { pair <id> { source <cidr\|host>; destination <cidr\|host>; } } }`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "Add `external` as a 6th mutually" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-20 | "The two 2026-12-18 rows above are" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "When the same YANG structure or" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "Use `tcp-mss` for the fixed MSS" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Every service that contacts a configured" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "The source address of the row" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Ze has no built-in server. It" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "An IPsec peer that Ze connects" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Completion lists the well-known public DNS" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "On a service that binds its" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "The 2026-12-12 `policy` root protection row above stands with the earlier-configuration start path:" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "When `\| implied` modifies an existing" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `send > to` list written" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `receive > from` list limits" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "What is written on the participant" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-22 | "REST, gRPC and gNMI give no" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "An origin NLRI that carries an" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "The dissemination role graph is compiled" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events" | agrees | Verify events keep lossless delivery; no drop policy added |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "Narrow exception to the 2026-11-23 bus-filter" | agrees | Not touched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Interactive/automated commit: SSH (`Model.cmdCommit`), Web (`EditorManager.runCommitFrom`), REST (`handleConfigCommit`), gRPC (`ZeConfigService.Commit`), gNMI (`Server.Set`), MCP config commit tools.
- Live verify-only: `commit verify` on SSH and Web, plus API verify endpoint invoking the hub's verify-only hook.

### Transformation Path
1. The commit or verify surface builds `sourceaccess.CommitOrigin` from the trusted transport socket (never a client header), carrying `Surface`, `RemoteAddr`, `LocalAddr`, `LocalVerified`, `Confirmed`, `SupportsConfirm`, and `Force`.
2. In the hub (`cmd/ze/hub/main_reload.go`), when `origin.RemoteAddr` is valid and `!origin.LocalVerified`, the hub resolves `SessionRoute` once (reusing interface/route lookup: `egress-interface`, `vrf`, `route-prefix`, `route-protocol`, `next-hop`) and attaches it to the verify context passed into `pluginserver.Server`.
3. `configTxBridge` forwards `Origin` (including `SessionRoute`) on both `VerifyEvent` and `ConfigOperationVerifyEvent`, and `ipc.PluginConn` forwards it on `rpc.ConfigVerifyInput` and `rpc.ConfigOperationVerifyInput` identically over `DirectBridge` and external JSON-RPC.
4. On the plugin side, `configVerifyCallback` (and the operation-verify callback) invokes the opt-in `OnConfigVerifyWithContext` / `OnConfigOperationVerifyWithContext` handler when registered, otherwise calls the legacy handler returning zero warnings. `composeCapabilityVerify` preserves `Warnings` when attaching candidate `Capabilities`.
5. Each owning plugin inspects its candidate diff against `Origin.SessionRoute` and emits structured `VerifyWarning` rows (`code`, `severity`, `subject`, `message`, `fix`):
   - `iface`: egress interface admin-down, address/prefix removal, VRF move, VLAN or MTU disruption.
   - `bgp`: peer removal/disable or policy change affecting `RoutePrefix` when `RouteProtocol == "bgp"`.
   - `ospf`: area, interface, or process disruption when `RouteProtocol == "ospf"`.
   - `isis`: circuit, level, or process disruption when `RouteProtocol == "isis"`.
   - `static`: removal or next-hop change of a static route covering `RoutePrefix` when `RouteProtocol == "static"`.
   - `firewall`: input/management chain rule or referenced policy-group change affecting management port or `RemoteAddr`.
   - `policyroute`: policy-routing rule or table change matching management traffic.
   - External plugins: receive the exact same `Origin` and `SessionRoute` and may emit `Warnings` using the same wire fields.
6. `configTxBridge` collects `out.Warnings` into `VerifyAck.Warnings` and `ConfigOperationVerifyAck.Warnings`.
7. `TxCoordinator` aggregates all warnings into `TxResult.Warnings` (sorted deterministically by plugin, code, subject).
   - In `TxCoordinator.VerifyOnly`, after section verify and operation verify finish, the coordinator publishes `EventVerifyAbort` with reason `"verify-only"`, discards staged OPEN capabilities, and returns `TxResult` with `StateAborted`, any verify error, and all collected `Warnings`. No apply runs.
   - In `TxCoordinator.Execute`, at the Phase 1 to Phase 2 boundary, if any warning has `Severity == "risk"`, `!origin.LocalVerified`, and `!origin.Confirmed && !origin.Force`, the coordinator publishes `EventVerifyAbort`, discards staged capabilities, and returns `StateAborted` with an `*opererr.Error` listing each risk warning and fix (`commit confirmed <seconds>` or `commit now force`).
8. Direct management ACL/VRF lockouts continue to be refused by `sourceaccess.CheckCommitLockout` unless `origin.Confirmed` or `origin.LocalVerified`, independent of `origin.Force`.
9. SSH, Web, and API `commit verify` render the static validation results together with live `TxResult.Warnings` (`code`, `severity`, `subject`, `message`, `fix`) and apply nothing.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Hub ↔ `plugin/server` ↔ `config/transaction` | `VerifyOrigin` / `SessionRoute` passed on reload/verify context and `TxCoordinator` input | No |
| Engine ↔ internal/external plugins | Additive optional `origin` and `warnings` JSON fields on `config-verify` and `config-operation-verify` over `DirectBridge` and JSON-RPC | No |
| CLI/Web/API/gNMI/MCP ↔ Hub | `CommitOrigin` (`Confirmed`, `Force`) and verify-only hook producing `TxResult.Warnings` | No |

### Changed-Wire Census

**Search evidence:** Searched `pkg/plugin/rpc/`, `pkg/plugin/sdk/`, `internal/component/config/transaction/`, `internal/component/plugin/ipc/`, and `internal/component/plugin/server/` for `ConfigVerifyInput`, `ConfigVerifyOutput`, `ConfigOperationVerifyInput`, `ConfigOperationVerifyOutput`, `VerifyEvent`, `VerifyAck`, `ConfigOperationVerifyEvent`, and `ConfigOperationVerifyAck`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol) | Source evidence | Migration or preservation disposition |
|------|------------------------|-------------------------------------------|-----------------|----------------------------------------|
| `ze-plugin-callback:config-verify` input `origin` | Writer: `ipc.PluginConn.SendConfigVerify` (from `configTxBridge`). Reader: `sdk.Plugin.configVerifyCallback` and external plugins | `pkg/plugin/rpc/types.go` `ConfigVerifyInput`; `internal/component/plugin/ipc/rpc.go` `SendConfigVerify` | Existing struct carries `sections` only | Additive optional `origin` (`omitempty`); older plugins ignore unknown JSON fields |
| `ze-plugin-callback:config-verify` output `warnings` | Writer: `sdk.Plugin.configVerifyCallback` and external plugins. Reader: `configTxBridge.phaseKind.runRPC` | `pkg/plugin/rpc/types.go` `ConfigVerifyOutput`; `pkg/plugin/sdk/capability_declaration.go` `composeCapabilityVerify` | Existing struct carries `status`, `error`, `capabilities` | Additive optional `warnings` (`omitempty`); omitted means zero warnings |
| `ze-plugin-callback:config-operation-verify` input `origin` and output `warnings` | Writer: `configTxBridge.subscribeOperationVerify`, `sdk.Plugin` op-verify callback. Reader: both sides | `pkg/plugin/rpc/types.go` `ConfigOperationVerifyInput`, `ConfigOperationVerifyOutput` | Existing structs carry tx id, operation, deadline, status, error | Additive optional `origin` and `warnings` (`omitempty`) |
| `config` stream `VerifyEvent`, `VerifyAck`, `ConfigOperationVerifyEvent`, `ConfigOperationVerifyAck` | Writer/Reader: `TxCoordinator`, `OperationExecutor`, `configTxBridge` | `internal/component/config/transaction/types.go` | Stream JSON payloads | Additive optional `origin` and `warnings` (`omitempty`) |
| API config commit/verify request & response | Writer: REST/gRPC/gNMI/MCP/Web/SSH callers. Reader: `api.ConfigSessionManager`, `cmd/ze/hub` | `internal/component/api/config_session.go`, `rest/convert.go`, `grpc/convert.go` | Existing commit requests lack `confirmed`, `force`, and verify-only warnings | Additive optional fields; omitted preserves existing behavior |

### Integration Points
- `pkg/plugin/rpc/types.go` — defines `VerifyOrigin`, `SessionRoute`, `VerifyWarning`, and additive fields on `ConfigVerifyInput`/`Output` and `ConfigOperationVerifyInput`/`Output`.
- `pkg/plugin/sdk/sdk_callbacks.go` and `capability_declaration.go` — adds `OnConfigVerifyWithContext`, `OnConfigOperationVerifyWithContext`, and preserves `Warnings` in `composeCapabilityVerify`.
- `internal/component/config/transaction/orchestrator.go`, `executor.go`, `types.go` — adds `VerifyOnly`, collects `Warnings` into `TxResult`, and enforces the Phase 1 to Phase 2 `"risk"` gate.
- `internal/component/plugin/ipc/rpc.go` and `internal/component/plugin/server/config_tx_bridge.go` — forwards `Origin` and collects `Warnings` symmetrically for `DirectBridge` and external JSON-RPC.
- `cmd/ze/hub/main_reload.go` — resolves `SessionRoute` once per commit/verify and exposes the live verify-only hook to CLI, Web, and API.
- `internal/component/iface`, `internal/component/bgp`, `internal/plugins/ospf`, `internal/plugins/isis`, `internal/plugins/static`, `internal/plugins/firewall`, `internal/plugins/policyroute` — register context-aware risk checks.
- `internal/component/cli`, `internal/component/web`, `internal/component/api`, `internal/component/gnmi`, `internal/component/mcp` — wire `commit verify` and `Confirmed`/`Force`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers | Yes | Verify-only reuses `TxCoordinator`, `configTxBridge`, and the plugin RPC callbacks rather than adding a parallel validator |
| No unintended coupling | Yes | `VerifyOrigin` and `VerifyWarning` live in `pkg/plugin/rpc` (and mirrored value types in `transaction` to avoid import cycles); plugins never import hub or each other |
| No duplicated functionality | Yes | Reuses `sourceaccess.CommitOrigin`, `iface.sessionPath`, `stageVerifiedCapabilities`, and `contract.ParseCommit` |
| Zero-copy preserved where applicable | N-A | Config verify runs on operator commit paths, never on BGP UPDATE hot paths |
| Registration over hardcoding, outbound | Yes | Each owning plugin opts in through `OnConfigVerifyWithContext`; core knows no plugin names |
| Registration over hardcoding, inbound | Yes | `TxCoordinator` inspects `Severity == "risk"` generically without knowing which plugin emitted it |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Older external plugins ignore an extra `origin` JSON field in `config-verify` and return valid JSON with omitted `warnings` | Standard `encoding/json` behavior and documented JSON-RPC extensibility | Older plugin fails unmarshal | Wire-compat unit test with legacy handler | unvalidated |
| A-2 | Publishing `EventVerifyAbort` after `VerifyOnly` leaves live OPEN capabilities and plugin runtime state unchanged | `internal/component/plugin/server/config_tx_capabilities.go` `stageVerifiedCapabilities` stages only; `installStagedCapabilities` runs at first apply | Capability store mutated on `commit verify` | `TestVerifyOnlyDiscardsStagedCapabilities` | unvalidated |
| A-3 | Resolving `SessionRoute` via `iface` returns empty/best-effort fields when the kernel route table cannot be read (e.g. non-Linux tests or unknown remote IP) without blocking local commits | `internal/component/iface/instance_lockout_path.go` `sessionPath` | Unreadable route table blocks all commits | `TestHubSessionRouteBestEffort` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Risk warning false positives annoy operators on unrelated edits | Plain remote `commit now` blocked when change does not touch management path | Scope each plugin's check strictly to `Origin.SessionRoute` fields (`EgressInterface`, `VRF`, `RoutePrefix`, `RouteProtocol`, `NextHop`) and management ports/addresses |
| R-2 | Concurrent `commit verify` races with an active config apply | `ErrReloadInProgress` returned | `VerifyOnly` acquires the same reload transaction lock briefly or refuses cleanly with `ErrReloadInProgress` so no plugin sees interleaved verify calls |
| R-3 | `force` accidentally bypasses direct ACL/VRF lockout | `CheckCommitLockout` skipped when `origin.Force` is true | Keep `origin.Force` completely separate from `origin.Confirmed`; `CheckCommitLockout` reads `Confirmed` and `LocalVerified` only |
| R-4 | `composeCapabilityVerify` drops `Warnings` when re-marshaling `ConfigVerifyOutput` | Warnings vanish on plugins that also call `DeclareCapabilitiesFrom` | Explicitly test `composeCapabilityVerify` with both `Capabilities` and `Warnings` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A plugin risk check emits a false positive blocking a plain remote `commit now` (operator uses `commit confirmed` or `commit now force`), or a malformed `origin` fails verify |
| How is it reverted? | Single feature revert; all new JSON fields are additive and optional |
| Who else touches this path? | `pkg/plugin/rpc`, `pkg/plugin/sdk`, `config/transaction`, `plugin/ipc`, `plugin/server`, `cmd/ze/hub`, owning plugins, and management surfaces |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `TxCoordinator.VerifyOnly` | → | runs section + operation verify, returns `TxResult.Warnings`, emits `EventVerifyAbort`, discards staged capabilities | `TestVerifyOnlyDiscardsStagedCapabilities` |
| `TxCoordinator.Execute` with remote `origin` and `"risk"` warning | → | aborts before Phase 2 when `!Confirmed && !Force`; proceeds when `Confirmed` or `Force` | `TestExecuteGatesRiskWarnings` |
| `sdk.Plugin.OnConfigVerifyWithContext` + `DeclareCapabilitiesFrom` | → | preserves both `Warnings` and `Capabilities` over `DirectBridge` and JSON-RPC | `TestConfigVerifyWithContextPreservesWarningsAndCapabilities` |
| SSH/Web/API `commit verify` | → | invokes hub verify-only pipeline and displays structured warnings | `TestCommitVerifyCallsLiveVerifyOnly` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Hub initiates verify or commit from a remote IP (`!origin.LocalVerified`) | `Origin` (including resolved `SessionRoute`: `egress-interface`, `vrf`, `route-prefix`, `route-protocol`, `next-hop`) is delivered on both `config-verify` and `config-operation-verify` for internal and external plugins identically | Unresolved fields stay empty when route lookup cannot determine them (best-effort) |
| AC-2 | A plugin registers `OnConfigVerifyWithContext` and returns `[]VerifyWarning` (`code`, `severity`, `subject`, `message`, `fix`) | Warnings appear in `VerifyAck.Warnings` and `TxResult.Warnings`, even when the plugin also uses `DeclareCapabilitiesFrom` | Legacy `OnConfigVerify` plugins emit zero warnings |
| AC-3 | `TxCoordinator.VerifyOnly` runs against a valid candidate with staged capability changes and risk warnings | Both section verify and operation verify run, `TxResult.Warnings` contains all warnings, `EventVerifyAbort` is emitted, staged OPEN capabilities are discarded, and zero apply calls run | None |
| AC-4 | Remote plain `commit now` (`!LocalVerified`, `!Confirmed`, `!Force`) produces at least one `"risk"` warning | Transaction aborts at Phase 1 to Phase 2 boundary with an operator error naming every risk warning and fix (`commit confirmed <seconds>` or `commit now force`); zero apply calls run | `"info"` warnings alone do not block plain commits |
| AC-5 | Remote `commit confirmed <seconds>` or `commit now force` produces `"risk"` warnings | Transaction proceeds to Phase 2 (unless a hard error or `CheckCommitLockout` refuses) | Direct ACL/VRF lockouts from `sourceaccess.CheckCommitLockout` remain hard-gated on `commit confirmed` and are NOT bypassed by `force` |
| AC-6 | Local verified console commit (`origin.LocalVerified`) produces `"risk"` warnings | Transaction proceeds to Phase 2 and returns the warnings in `TxResult.Warnings` for operator visibility | None |
| AC-7 | Candidate changes affect `SessionRoute` in `iface`, `bgp`, `ospf`, `isis`, `static`, `firewall`, or `policyroute` | The owning plugin emits a structured `"risk"` warning naming the affected object and fix | Unrelated changes emit no `"risk"` warning |
| AC-8 | Operator runs `commit verify` via SSH, Web, or API | Static validation and live `VerifyOnly` both run, rendering structured warnings (`code`, `severity`, `subject`, `message`, `fix`), and no config or daemon state changes | None |
| AC-9 | Operator commits via SSH, Web, REST, gRPC, or gNMI | SSH and Web plumb `Confirmed` and `Force` into `CommitOrigin`. REST, gRPC, and gNMI plumb `Force` and refuse `confirmed=true` / `ze-commit-confirmed=true` with HTTP 400 / `INVALID_ARGUMENT` because they have no automatic rollback window, preserving API delta-commit merge semantics. MCP exposes no config commit tool | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Runs `commit verify` over SSH after editing a BGP peer that advertises the route carrying their SSH session | SSH -> hub `SessionRoute` lookup -> `TxCoordinator.VerifyOnly` -> `bgp` plugin returns `"risk"` warning -> `EventVerifyAbort` -> SSH displays warning, nothing applied | `TestCommitVerifyCallsLiveVerifyOnly` |
| 2 | Runs plain `commit now` on that change | Hub -> `TxCoordinator.Execute` -> Phase 1 returns `"risk"` warning -> aborts before Phase 2 telling operator to run `commit confirmed <seconds>` or `commit now force` | `TestExecuteGatesRiskWarnings` |
| 3 | Runs `commit confirmed 120` on that change | Hub -> `TxCoordinator.Execute` (`Confirmed: true`) -> applies with automatic rollback window | `TestExecuteGatesRiskWarnings` |
| 4 | Runs plain `commit now force` on a direct service ACL self-lockout | `sourceaccess.CheckCommitLockout` still refuses, because `force` never bypasses direct lockouts | `TestForceDoesNotBypassCheckCommitLockout` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestConfigVerifyWithContextPreservesWarningsAndCapabilities` | AC-1, AC-2: SDK callback, `composeCapabilityVerify`, and `DirectBridge`/JSON-RPC parity | |
| `TestLegacyOnConfigVerifyRemainsCompatible` | Preservation: legacy handlers ignore `origin` and emit zero warnings | |
| `TestVerifyOnlyDiscardsStagedCapabilities` | AC-3: `VerifyOnly` runs section + op verify, emits `EventVerifyAbort`, discards staged caps, never applies | |
| `TestExecuteGatesRiskWarnings` | AC-4, AC-5, AC-6: remote plain blocks on `"risk"`, `Confirmed`/`Force`/`LocalVerified` proceed, `"info"` does not block | |
| `TestForceDoesNotBypassCheckCommitLockout` | AC-5: `Force` never overrides `sourceaccess.CheckCommitLockout` | |
| `TestHubSessionRouteBestEffort` | AC-1, A-3: resolves `SessionRoute` once, degrades gracefully when unreadable | |
| `TestPluginRiskWarnings` | AC-7: per-plugin risk warning tests for `iface`, `bgp`, `ospf`, `isis`, `static`, `firewall`, `policyroute` | |
| `TestCommitVerifyCallsLiveVerifyOnly` | AC-8: SSH, Web, and API `commit verify` surface live warnings without mutating state | |
| `TestSurfaceCommitOriginPlumbing` | AC-9: `Confirmed` and `Force` plumb across SSH, Web, REST, gRPC, gNMI, MCP | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `VerifyWarning.Severity` | `"info"` or `"risk"` | `"risk"` | unknown string treated as `"info"` (logged) | unknown string treated as `"info"` (logged) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `commit-verify-risk-warning` | `test/plugin/commit-verify-risk-warning.ci` | Remote `commit verify` reports live risk warning; plain `commit now` stops; `commit confirmed` applies | |

## Subsystems changed
- `pkg/plugin/rpc` - add `VerifyOrigin`, `SessionRoute`, `VerifyWarning`, and optional fields on verify inputs/outputs
- `pkg/plugin/sdk` - add `OnConfigVerifyWithContext`, `OnConfigOperationVerifyWithContext`, and preserve `Warnings` in `composeCapabilityVerify`
- `internal/core/sourceaccess` - add `Force` and optional `SessionRoute` snapshot on `CommitOrigin`
- `internal/component/config/transaction` - add `Origin`/`Warnings` on verify events/acks/`TxResult`, `VerifyOnly`, and Phase 1 to Phase 2 `"risk"` gate
- `internal/component/plugin/ipc` - forward `Origin` in `SendConfigVerify` and `SendConfigOperationVerify`
- `internal/component/plugin/server` - forward `Origin` and collect `Warnings` in `configTxBridge`
- `cmd/ze/hub` - resolve `SessionRoute` once per verify/commit and expose live verify-only hook
- `internal/component/iface` - expose `SessionRoute` lookup helper and emit interface path-risk warnings
- `api/proto` - document `CommitRequest.confirmed` refusal and `CommitRequest.force` plus regenerated protobuf bindings
- `internal/component/bgp/plugin` - emit peer/prefix path-risk warnings when `RouteProtocol == "bgp"`
- `internal/plugins/ospf` - emit OSPF path-risk warnings when `RouteProtocol == "ospf"`
- `internal/plugins/isis` - emit IS-IS path-risk warnings when `RouteProtocol == "isis"`
- `internal/plugins/static` - emit static-route path-risk warnings when `RouteProtocol == "static"`
- `internal/component/firewall` - emit management-traffic firewall risk warnings
- `internal/plugins/policyroute` - emit management-traffic policy-route risk warnings
- `internal/component/cli` - wire `commit verify` to live verify-only and render structured warnings
- `internal/component/web` - wire `commit verify` to live verify-only and render structured warnings
- `internal/component/api` - expose verify-only warnings, refuse `confirmed=true`, and plumb `Force` on REST and gRPC
- `internal/component/gnmi` - refuse `ze-commit-confirmed=true` and plumb `Force` into `CommitOrigin`
- `test/plugin` - promoted `commit-verify-risk-warning.ci` functional test (uses fixture under `internal/test/fixture`)
(MCP under `internal/component/mcp` exposes no config commit tool and was not changed.)

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | Optional `confirmed`/`force` and verify-only fields on API config commit schema |
| YANG validation constraints | No | No new config leaves |
| YANG custom validators | No | Risk warnings run inside owning plugins |
| CLI commands/flags | No | Reuses existing `commit verify`, `commit confirmed <seconds>`, and `commit now force` |
| CLI grammar (keyword before value) | N-A | Existing grammar unchanged |
| Editor autocomplete | N-A | Existing commit completions unchanged |
| Functional test for new RPC/API | Yes | `test/plugin/commit-verify-risk-warning.ci` |
| Pipe completeness | N-A | Structured warning fields use kebab-case JSON keys matching CLI output |
| Env var registration | No | No new env var |
| Doctor check for runtime dependencies | No | No new runtime dependency |
| Doctor code per problem class | No | Commit-time refusal/warning returned inline to the committing operator |
| Prometheus counters/metrics | No | Out of scope for this spec |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP family change |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/config-editor.md` (or matching config feature declaration) |
| 2 | Config syntax changed? | No | No config syntax change |
| 3 | CLI command added/changed? | Yes | `docs/guide/config-editor.md` (live `commit verify` and `"risk"` warning gate) |
| 4 | API/RPC added/changed? | Yes | `docs/guide/api.md`, `docs/architecture/api/architecture.md` |
| 5 | Plugin added/changed? | No | Existing plugins gain opt-in risk checks |
| 6 | Has a user guide page? | Yes | `docs/guide/config-editor.md`, `docs/guide/operations.md` |
| 7 | Wire format changed? | Yes | `docs/architecture/api/process-protocol.md`, `docs/architecture/config/transaction-protocol.md` |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/plugin-development/protocol.md` (`OnConfigVerifyWithContext`, `VerifyWarning`) |
| 9 | RFC behavior implemented, changed, or newly proven? | No | No RFC wire change |
| 10 | Test infrastructure changed? | No | Uses existing test harness |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | None claimed today |
| 12 | Internal architecture changed? | Yes | `docs/architecture/config/transaction-protocol.md`, `docs/architecture/api/process-protocol.md` |
| 13 | Route metadata keys added/changed? | No | No route metadata change |
| 14 | Prometheus counters added/changed? | No | No metric change |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | Reuses existing `verify-*`, `operation-verify-*`, and `verify-abort` events |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Checked via `./le spec citation anchors spec plan/release/features/spec-commit-verify-risk-protocol.md` during implementation |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/config-editor.md` commit workflow examples |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/config-editor.md` (or exact matching file verified during implementation) | Needs live `commit verify` and plugin risk-warning gate | 4 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/config-editor.md`, `docs/guide/api.md`, `docs/guide/operations.md` | Missing live `commit verify` warnings and remote `"risk"` gate behavior | 4 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | none: searched `website/` for `commit verify` | No website page contradicts this | - |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: no commit-verify risk-warning row exists today | No false claim to correct | - |
| Wiki (`grep -il "commit verify\|commit confirmed" ../wiki/*.md`) | none: no `../wiki` checkout present | - | wiki sync |

## Design presentation

### What changes

Configuration verification carries the committing session's `Origin` and
hub-resolved `SessionRoute` to every participating plugin (internal and
external) and lets plugins return structured `Warnings` (`info` or `risk`) with
a `code`, `subject`, `message`, and `fix`. `commit verify` runs the live
verify-only pipeline without mutating state. A plain remote `commit now` stops
before apply on any `"risk"` warning and tells the operator to run
`commit confirmed <seconds>` or `commit now force`. Direct ACL and VRF lockouts
remain hard-gated on `commit confirmed` and are never bypassed by `force`.

### Before and after

1. Remote operator edits a BGP peer carrying their management path and runs `commit verify`:
   - Before: static YANG check says valid; nothing warns about the session path.
   - After: `commit verify` runs live plugin verify, emits `EventVerifyAbort` (nothing applied), and prints the `"risk"` warning naming the peer, route prefix, and fix.
2. Same operator runs `commit now`:
   - Before: applies immediately and can drop SSH silently.
   - After: aborts before Phase 2, lists each `"risk"` warning, and tells the operator to run `commit confirmed <seconds>` or `commit now force`.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Central hub simulation of BGP/OSPF/IS-IS/firewall impact | Couples the hub to every protocol's internals and excludes external plugins |
| Require `commit confirmed` unconditionally on every remote commit | Adds friction to safe edits that do not touch the management path |
| Let `force` bypass `sourceaccess.CheckCommitLockout` | Contradicts Thomas's 2026-12-12 decision requiring confirmed commit for direct management access lockouts |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Plain remote `commit now` with `"risk"` warning | (a) stop and require `commit confirmed <seconds>` or `commit now force` (recommended); (b) warn and apply | Stop and require `commit confirmed` or `commit now force` (a) |

## Implementation Steps

1. **Phase: Wire types, SDK, and coordinator wiring** -- add `VerifyOrigin`, `SessionRoute`, `VerifyWarning`, `OnConfigVerifyWithContext`, `OnConfigOperationVerifyWithContext`, `TxCoordinator.VerifyOnly`, and the Phase 1 to Phase 2 `"risk"` gate with failing wiring tests
   - Tests: `TestConfigVerifyWithContextPreservesWarningsAndCapabilities`, `TestVerifyOnlyDiscardsStagedCapabilities`, `TestExecuteGatesRiskWarnings`
2. **Phase: Hub route lookup and owning-plugin risk checks** -- resolve `SessionRoute` once in `cmd/ze/hub` via `iface`, implement risk checks in `iface`, `bgp`, `ospf`, `isis`, `static`, `firewall`, and `policyroute`
   - Tests: `TestHubSessionRouteBestEffort`, `TestPluginRiskWarnings`
3. **Phase: Surface wiring** -- wire `commit verify` and `Confirmed`/`Force` across SSH, Web, REST, gRPC, gNMI, and MCP
   - Tests: `TestCommitVerifyCallsLiveVerifyOnly`, `TestSurfaceCommitOriginPlumbing`, `TestForceDoesNotBypassCheckCommitLockout`, `test/cli/commit-verify-risk-warning.ci`
4. **Phase: Docs** -- update `docs/architecture/config/transaction-protocol.md`, `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md`, `docs/guide/config-editor.md`, `docs/guide/api.md`, `docs/guide/operations.md`, and matching `features/` declaration

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-9 has an implementation and test |
| Transport parity | `DirectBridge` and external JSON-RPC deliver identical `Origin` and `Warnings` |
| Capability safety | `VerifyOnly` discards staged OPEN capabilities via `EventVerifyAbort` |
| Security | `force` never bypasses `sourceaccess.CheckCommitLockout` |
| Origin trust | `Origin.RemoteAddr` comes from the committing socket only, never headers |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| Additive `Origin` and `Warnings` wire fields | `TestConfigVerifyWithContextPreservesWarningsAndCapabilities` |
| `TxCoordinator.VerifyOnly` and `"risk"` gate | `TestVerifyOnlyDiscardsStagedCapabilities`, `TestExecuteGatesRiskWarnings` |
| Owning-plugin risk checks | `TestPluginRiskWarnings` |
| Cross-surface `commit verify` and `Confirmed`/`Force` | `TestCommitVerifyCallsLiveVerifyOnly`, `TestSurfaceCommitOriginPlumbing` |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Trusted origin | `RemoteAddr` populated solely from socket peer address |
| Lockout integrity | `Force` never disables `CheckCommitLockout` |
| Secret leakage | Warning `Subject`/`Message`/`Fix` never include passwords, keys, or secret leaves |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails on behavior mismatch | Re-read Current Behavior; fix root cause at owning layer |
| Lint failure | Fix inline |
| 3 fix attempts failed | STOP and report all 3 approaches |

## Design Insights
- `stageVerifiedCapabilities` in `internal/component/plugin/server/config_tx_capabilities.go` stages candidate OPEN capabilities without mutating the live store until `installStagedCapabilities` runs at the first apply, so `VerifyOnly` emitting `EventVerifyAbort` leaves zero residue.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Separate `Force` from `Confirmed` on `CommitOrigin` | Reuse `Confirmed` for `force` | Keeps direct ACL/VRF lockouts hard-gated on `commit confirmed` per the 2026-12-12 decision |
| Emit `EventVerifyAbort` at end of `VerifyOnly` | Add a new verify-only event type | Reuses existing abort handling and discards staged OPEN capabilities cleanly |
| Resolve `SessionRoute` once in the hub | Let every plugin query netlink independently | Works for external plugins, avoids repeated lookups, and gives every participant one consistent view |

## Known Limitations
- Cannot prove remote reachability across upstream routers beyond the local device's egress route and configured rules; `commit confirmed` remains the ultimate safety net.
- Plugins that keep only legacy `OnConfigVerify` emit no risk warnings until they adopt `OnConfigVerifyWithContext`.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-9 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Targeted tests pass, run in main checkout by main thread
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled
- [ ] Critical Review passes and `ai/rules/quality.md` satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A: no protocol change)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove plan/release/features/spec-commit-verify-risk-protocol.md` only, in the same `./le commit create` script

## Implementation Summary

### What Was Implemented
- **Phase 1 (`34b5d75110`, `6671197e7f`) — Wire protocol, SDK, coordinator, IPC/bridge:** Added additive `VerifyOrigin`, `SessionRoute`, and `VerifyWarning` types on `pkg/plugin/rpc/types.go`; opt-in `OnConfigVerifyWithContext` and `OnConfigOperationVerifyWithContext` in `pkg/plugin/sdk/config_verify_context.go` preserving `Capabilities` alongside `Warnings`; `Force` and `SessionRoute` on `sourceaccess.CommitOrigin` (with `CheckCommitLockout` ignoring `Force`); `TxCoordinator.VerifyOnly` emitting `EventVerifyAbort` directly (no `reportCodeCommitAborted`) and the Phase 1 to Phase 2 `"risk"` warning gate in `internal/component/config/transaction/verify_risk.go`; and `Origin`/`Warnings` forwarding across `internal/component/plugin/ipc/rpc.go` and `internal/component/plugin/server/config_tx_bridge.go` with `DirectBridge` and JSON-RPC parity.
- **Phase 2 (`19eaa8b217`, `ecdf3c957e`, `b8a8302d94`) — Hub route lookup and owning-plugin risk checks:** Added hub `attachVerifyOrigin` / `VerifyCandidateConfig` (`cmd/ze/hub/verify_origin.go`), `iface.ResolveSessionRoute` (`internal/component/iface/verify_risk.go`), and owning-plugin `OnConfigVerifyWithContext` risk checks in `internal/component/iface`, `internal/component/bgp/plugin`, `internal/plugins/static`, `internal/plugins/ospf`, `internal/plugins/isis`, `internal/component/firewall`, and `internal/plugins/policyroute`.
- **Phase 3 (`15a49a6462`, `49e8a77bc8`, `ed38febe55`, `bb8ee4be29`, `94816790d0`, `3e9ea7aa6f`, `6fd5ff21d9`) — Surface wiring and functional test:** Wired live `commit verify` (`VerifyOnly`) across SSH (`internal/component/cli/verify_live.go`, `model_commands_commit.go`), Web (`internal/component/web/editor_commit_window.go`), REST (`POST /api/v1/config/sessions/{id}/verify`), and gRPC (`VerifySession`); plumbed `Force` across SSH, Web, REST, gRPC, and gNMI and `Confirmed` across SSH and Web; added `cmd/ze/hub/verify_hook.go` and end-to-end fixture (`internal/test/fixture/commit_verify_risk_fixture.go`, `register_commit_verify_risk.go`); promoted `test/plugin/commit-verify-risk-warning.ci`.
- **Phase 4 (`fb5604f49f`) — Documentation:** Updated `docs/architecture/config/transaction-protocol.md` (in `34b5d75110`), `docs/architecture/api/process-protocol.md`, `docs/guide/config-editor.md`, `docs/guide/api.md`, `docs/guide/operations.md`, `docs/plugin-development/protocol.md`, and `features/configuration.md`.
- **Review Gate Fixes (`54d8fbb918`, `71f2c37612`, `ab96b39ef7`):** Refused unsupported `confirmed=true` / `ze-commit-confirmed=true` on REST, gRPC, and gNMI (HTTP 400 / `codes.InvalidArgument` `opererr`); required `Confirmed && SupportsConfirm` in `CheckCommitLockout`, `ToVerifyOrigin`, and `shouldGateRiskWarnings`; removed unused `selection` parameter (`VerifyConfigWithSelection`); extracted `executor_ack.go` (105 lines) bringing `executor.go` to 916 lines; fixed missing newline in `docs/guide/config-editor.md` and missing `// Related:` headers; updated `docs/guide/operations.md` and `docs/architecture/config/transaction-protocol.md` to match the final refusal and guard logic.

### Bugs Found/Fixed
- `code-1` (`54d8fbb918`, `71f2c37612`): REST, gRPC, and gNMI previously accepted `confirmed=true` / `ze-commit-confirmed=true` with `SupportsConfirm: false`, allowing callers to bypass `CheckCommitLockout` and the `"risk"` gate without an automatic rollback window. Fixed by refusing `confirmed=true` / `ze-commit-confirmed=true` at entry and requiring `Confirmed && SupportsConfirm` in `CheckCommitLockout`, `ToVerifyOrigin`, and `shouldGateRiskWarnings`. Covered by `TestSurfaceCommitOriginPlumbing` (`rest`, `grpc`, `gnmi`), `TestExecuteGatesRiskWarnings` (`transaction`), and `TestForceDoesNotBypassCheckCommitLockout` (`sourceaccess`).
- `ecdf3c957e` / `b8a8302d94`: Fixed `iface` `int64` casts, reverted leaked foreign VRF hunks in `static/register.go`, fixed firewall table lookup (`indexFirewallTablesByKey` + Jump/Goto `Target`), and used `slices.EqualFunc` in `isis`. Covered by `TestPluginRiskWarnings` in each package.
- `ed38febe55` / `bb8ee4be29` / `94816790d0` / `3e9ea7aa6f`: Fixed `Model.cmdCommitVerify` storing `header.String()` once, `storage.PromoteCandidate` in test, and Bubble Tea receipt/diff-painted refusal/countdown-banner timing in `commit_verify_risk_fixture.go`. Covered by `TestCommitVerifyCallsLiveVerifyOnly` and `test/plugin/commit-verify-risk-warning.ci` (80/80 stress-repro PASS).
- `doc-2` / `doc-3` (`ab96b39ef7`): Updated `docs/guide/operations.md` ("SSH source access lists", gNMI `ze-commit-confirmed` refusal) and `docs/architecture/config/transaction-protocol.md` ("Verify origin, structured warnings, verify-only, and risk gate", `Confirmed && SupportsConfirm` guard).

### Documentation Updates
- `docs/architecture/config/transaction-protocol.md` (`34b5d75110`, `ab96b39ef7`): added "Verify origin, structured warnings, verify-only, and risk gate" with source anchors (`VerifyOrigin`, `SessionRoute`, `VerifyWarning`, `OnConfigVerifyWithContext`, `OnConfigOperationVerifyWithContext`, `TxCoordinator.VerifyOnly`, `TxCoordinator.checkRiskGate`, `TxCoordinator.emitVerifyAbort`, `WithVerifyOrigin`, `verifyOriginFrom`).
- `docs/architecture/api/process-protocol.md` (`fb5604f49f`): updated `config-verify` and `config-operation-verify` rows for optional `origin`/`warnings`.
- `docs/plugin-development/protocol.md` (`fb5604f49f`): documented `OnConfigVerifyWithContext`, `OnConfigOperationVerifyWithContext`, `VerifyWarning`, and severity normalization with source anchors.
- `docs/guide/config-editor.md` (`fb5604f49f`, `54d8fbb918`): documented live `commit verify` and remote `"risk"` warning gate with source anchors; fixed trailing newline after anchor comment.
- `docs/guide/api.md` (`fb5604f49f`, `54d8fbb918`): documented REST `POST /api/v1/config/sessions/{id}/verify`, gRPC `VerifySession`, `force`, and `confirmed=true` refusal.
- `docs/guide/operations.md` (`fb5604f49f`, `ab96b39ef7`): documented `"risk"` gate and gNMI `ze-commit-force` / refused `ze-commit-confirmed`.
- `features/configuration.md` (`fb5604f49f`): updated `Doc review` and removed stale scope gap claiming live `OnConfigVerify` runs only in reload/commit transactions.
- `./le doc consistency check`: 1280 errors / 8084 warnings repo-wide; 0 errors introduced by Spec 3 (2 pre-existing old-spec source-row errors under `docs/architecture/api/process-protocol.md` `## Design decisions`; >1000-line errors on pre-existing large files; missing reciprocal `Related:` warnings on pre-existing neighbor files).
- **Public pages:** `docs/guide/config-editor.md`, `docs/guide/api.md`, `docs/guide/operations.md`, `docs/plugin-development/protocol.md` updated in commits listed above; `docs/features/configuration.md` and `website/compare/nos.md` (`website/data/comparisons/nos.json`, "Per-service source access lists") read against the change and confirmed still accurate (listed under `checked:` in `website/changes/fragments/commit-verify-risk-protocol.md`).
- **Wiki pages left behind:** none — no `../wiki` checkout present; `docs/guide/config-editor.md`, `docs/guide/api.md`, `docs/guide/operations.md`, and `docs/plugin-development/protocol.md` wait for the next wiki sync.

### Deviations from Plan
- **API `confirmed=true` refusal:** REST, gRPC, and gNMI have no automatic rollback window, so instead of accepting `confirmed=true` with `SupportsConfirm: false`, they refuse `confirmed=true` / `ze-commit-confirmed=true` (HTTP 400 / `codes.InvalidArgument`) while keeping `force=true` for non-lockout `"risk"` warnings. Only SSH and Web support confirmed commits.
- **MCP surface:** `internal/component/mcp` exposes no config commit tool, so no MCP edit was needed.
- **Functional test location:** Promoted at `test/plugin/commit-verify-risk-warning.ci` (instead of `test/cli/commit-verify-risk-warning.ci`) because it exercises an external plugin subprocess over the live plugin RPC bridge.
- **Firewall package path:** Risk checks live in `internal/component/firewall/verify_risk.go` (not `internal/plugins/firewall`), and BGP risk checks live in `internal/component/bgp/plugin/verify_risk.go`.
- **Unused `selection` parameter removed:** Dropped `Server.VerifyConfigWithSelection` and the unused `selection` argument on `hub.VerifyCandidateConfig` (`54d8fbb918`).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Phase 3 plumbed `confirmed=true` into `RemoteCommitOrigin` on REST/gRPC/gNMI with `SupportsConfirm: false` | Accepting `confirmed=true` without an automatic rollback window lets a caller bypass `CheckCommitLockout` and risk gating | Run 1 independent review (`code-1`) | Refused `confirmed=true` / `ze-commit-confirmed=true` at entry and required `Confirmed && SupportsConfirm` in all three guards (`54d8fbb918`) |
| approach | `54d8fbb918` updated `docs/guide/api.md` for `confirmed=true` refusal but missed `docs/guide/operations.md` and `docs/architecture/config/transaction-protocol.md` | Both still described the pre-`54d8fbb918` gNMI `ze-commit-confirmed` and `!Confirmed` behavior | Run 2 independent review (`doc-2`, `doc-3`) | Updated both pages in `ab96b39ef7` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Optional `Origin` + `SessionRoute` on verify events/RPCs | Done | `pkg/plugin/rpc/types.go`, `internal/component/plugin/ipc/rpc.go`, `internal/component/plugin/server/config_tx_bridge.go` | Additive `omitempty` JSON fields; `DirectBridge` and JSON-RPC share payload |
| Optional structured `Warnings` on verify outputs/acks/`TxResult` | Done | `pkg/plugin/rpc/types.go`, `internal/component/config/transaction/types.go`, `verify_risk.go` | Deterministic sort by plugin, code, subject, message |
| Opt-in `OnConfigVerifyWithContext` / `OnConfigOperationVerifyWithContext` | Done | `pkg/plugin/sdk/config_verify_context.go` | Legacy `OnConfigVerify` unchanged, emits zero warnings |
| `TxCoordinator.VerifyOnly` emitting `EventVerifyAbort` | Done | `internal/component/config/transaction/verify_risk.go`, `internal/component/plugin/server/verify_only.go` | Discards staged OPEN caps; raises no `reportCodeCommitAborted` |
| Phase 1 -> Phase 2 `"risk"` warning gate; `force` never bypasses `CheckCommitLockout` | Done | `internal/component/config/transaction/verify_risk.go`, `internal/core/sourceaccess/commit_guard.go` | Requires `Confirmed && SupportsConfirm` |
| Hub `SessionRoute` lookup + 7 owning-plugin risk checks | Done | `cmd/ze/hub/verify_origin.go`, `internal/component/iface/verify_risk.go`, `bgp/plugin`, `ospf`, `isis`, `static`, `firewall`, `policyroute` | External plugins receive identical wire fields |
| Live `commit verify` and `Force`/`Confirmed` across surfaces | Done | `cli`, `web`, `api`, `api/rest`, `api/grpc`, `gnmi` | REST/gRPC/gNMI refuse `confirmed=true`; MCP has no commit tool |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestHubSessionRouteBestEffort`, `TestSendConfigVerifyWithOriginAndWarnings`, `TestVerifyOriginAndWarningsJSON`, `test/plugin/commit-verify-risk-warning.ci` | Remote `Origin` + `SessionRoute` delivered on both verify callbacks |
| AC-2 | Done | `TestConfigVerifyWithContextPreservesWarningsAndCapabilities`, `TestLegacyOnConfigVerifyRemainsCompatible` | `Warnings` and `Capabilities` preserved together |
| AC-3 | Done | `TestVerifyOnlyDiscardsStagedCapabilities`, `TestConfigTxBridgeVerifyOnlyLeavesCapabilitiesUntouched` | Zero apply calls; `EventVerifyAbort` emitted |
| AC-4 | Done | `TestExecuteGatesRiskWarnings`, `test/plugin/commit-verify-risk-warning.ci` | Plain remote commit stops on `"risk"`; `"info"` does not block |
| AC-5 | Done | `TestExecuteGatesRiskWarnings`, `TestForceDoesNotBypassCheckCommitLockout` | `Confirmed && SupportsConfirm` or `Force` proceeds on `"risk"`; `Force` never bypasses `CheckCommitLockout` |
| AC-6 | Done | `TestExecuteGatesRiskWarnings` | Local verified commit proceeds and surfaces warnings |
| AC-7 | Done | `TestPluginRiskWarnings` (7 packages: `iface`, `bgp/plugin`, `static`, `ospf`, `isis`, `firewall`, `policyroute`) | Structured `"risk"` warnings name object and fix |
| AC-8 | Done | `TestCommitVerifyCallsLiveVerifyOnly` (`cli`, `web`, `api`, `api/rest`, `api/grpc`), `test/plugin/commit-verify-risk-warning.ci` | Static + live verify-only run without mutating state |
| AC-9 | Done | `TestSurfaceCommitOriginPlumbing` (`cli`, `web`, `api/rest`, `api/grpc`, `gnmi`), `TestVerifyHookAdaptersHandleNilAndPreserveOrigin` | REST/gRPC/gNMI refuse `confirmed=true` and plumb `Force`; SSH/Web plumb both |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestConfigVerifyWithContextPreservesWarningsAndCapabilities` | Done | `pkg/plugin/sdk/config_verify_context_test.go` | PASS |
| `TestLegacyOnConfigVerifyRemainsCompatible` | Done | `pkg/plugin/sdk/config_verify_context_test.go` | PASS |
| `TestVerifyOnlyDiscardsStagedCapabilities` | Done | `internal/component/config/transaction/verify_risk_test.go` | PASS |
| `TestExecuteGatesRiskWarnings` | Done | `internal/component/config/transaction/verify_risk_test.go` | PASS |
| `TestForceDoesNotBypassCheckCommitLockout` | Done | `internal/core/sourceaccess/commit_guard_force_test.go`, `cli`, `web`, `api` | PASS |
| `TestHubSessionRouteBestEffort` | Done | `cmd/ze/hub/verify_origin_test.go`, `internal/component/iface/verify_risk_test.go` | PASS |
| `TestPluginRiskWarnings` | Done | `iface`, `bgp/plugin`, `static`, `ospf`, `isis`, `firewall`, `policyroute` | PASS in all 7 packages |
| `TestCommitVerifyCallsLiveVerifyOnly` | Done | `cli`, `web`, `api`, `api/rest`, `api/grpc` | PASS |
| `TestSurfaceCommitOriginPlumbing` | Done | `cli`, `web`, `api/rest`, `api/grpc`, `gnmi` | PASS |
| `commit-verify-risk-warning.ci` | Done | `test/plugin/commit-verify-risk-warning.ci` | Renamed from `test/cli/` to `test/plugin/`; 80/80 stress-repro, 1/1 promoted PASS |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `pkg/plugin/rpc/types.go`, `verify_risk_test.go` | Done | Wire types + JSON tests |
| `pkg/plugin/sdk/config_verify_context.go`, `config_verify_context_test.go`, `sdk_types.go` | Done | Opt-in callbacks + capability preservation |
| `internal/core/sourceaccess/commit_guard.go`, `commit_guard_force_test.go` | Done | `Force`, `SessionRoute`, `Confirmed && SupportsConfirm` |
| `internal/component/config/transaction/types.go`, `orchestrator.go`, `executor.go`, `executor_ack.go`, `verify_risk.go`, `verify_risk_test.go` | Done | `VerifyOnly`, risk gate, `executor_ack.go` extraction |
| `internal/component/plugin/ipc/rpc.go`, `rpc_verify_origin_test.go` | Done | IPC forwarding + test |
| `internal/component/plugin/server/config_tx_bridge.go`, `config_tx_bridge_verify_test.go`, `reload_tx.go`, `verify_only.go`, `verify_origin.go` | Done | Bridge plumbing + `VerifyConfig` |
| `cmd/ze/hub/verify_origin.go`, `verify_origin_test.go`, `verify_hook.go`, `verify_hook_test.go`, `main_reload.go`, service/session wiring | Done | Hub `SessionRoute` + live verify hooks |
| `internal/component/iface`, `bgp/plugin`, `firewall`, `internal/plugins/{static,ospf,isis,policyroute}` | Done | Risk checks + `TestPluginRiskWarnings` |
| `internal/component/cli`, `web`, `api`, `api/rest`, `api/grpc`, `gnmi`, `api/proto` | Done | Live verify + origin plumbing + `confirmed=true` refusal |
| `internal/test/fixture/commit_verify_risk_fixture.go`, `register_commit_verify_risk.go`, `test/plugin/commit-verify-risk-warning.ci` | Done | Promoted end-to-end functional test |
| `docs/` (6 files) + `features/configuration.md` | Done | Updated in `34b5d75110`, `fb5604f49f`, `54d8fbb918`, `ab96b39ef7` |

### Audit Summary
- **Total items:** 7 requirements, 9 ACs, 10 TDD tests, 11 file groups
- **Done:** all
- **Partial:** 0
- **Skipped:** 0
- **Changed:** API `confirmed=true` refusal, MCP omission (no commit tool), `test/plugin/` path, `internal/component/firewall` & `internal/component/bgp/plugin` paths, `VerifyConfigWithSelection` removal (all recorded in Deviations)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Additive `Origin`/`SessionRoute` and `Warnings` wire protocol identical for internal and external plugins | Unit + functional | `pkg/plugin/rpc` `TestVerifyOriginAndWarningsJSON` PASS (`task-2504`); `pkg/plugin/sdk` PASS (11.058s); `internal/component/plugin/ipc` PASS (4.042s); `test/plugin/commit-verify-risk-warning.ci` 1/1 PASS (12.9s, `task-2764`) |
| `VerifyOnly` runs live verify without mutating state or installing staged OPEN capabilities | Unit + functional | `TestVerifyOnlyDiscardsStagedCapabilities` (`task-2916`, `transaction` PASS 95.191s); `TestConfigTxBridgeVerifyOnlyLeavesCapabilitiesUntouched` (`task-2953`, 1.512s); `test/plugin/commit-verify-risk-warning.ci` asserts `candidate:absent=true` and `active:exists=true` |
| Phase 1 -> Phase 2 `"risk"` gate blocks plain remote commits while `force` never bypasses `CheckCommitLockout` | Unit + functional | `TestExecuteGatesRiskWarnings` (`task-2916`, `transaction` PASS); `TestForceDoesNotBypassCheckCommitLockout` (`task-2953`, `sourceaccess` PASS 1.099s); `test/plugin/commit-verify-risk-warning.ci` (80/80 stress-repro, `task-2741`) |
| Hub resolves `SessionRoute` once and all 7 owning plugins emit structured `"risk"` warnings | Unit | `cmd/ze/hub` `TestVerifyOrigin|TestHubSessionRoute|TestCommitVerify|TestSurfaceCommitOrigin|TestForceDoesNotBypass|TestVerifyHookAdapters` PASS (1.565s, `task-2953`); `iface` (143.292s), `bgp/plugin` (1.139s), `static` (0.431s), `ospf` (31.761s), `isis` (76.767s), `firewall` (1.709s), `policyroute` (10.349s) all PASS (`task-2504`) |
| Live `commit verify` and safe `Force`/`Confirmed` across SSH, Web, REST, gRPC, and gNMI | Unit + functional | `cli` PASS (3.154s, `task-2622`); `web` PASS (5.210s, `task-2578`); `api` (1.282s), `api/rest` (2.109s), `api/grpc` (3.472s), `gnmi` (6.980s) all PASS (`task-2916`); `test/plugin/commit-verify-risk-warning.ci` PASS (`task-2764`) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | All in-scope requirements landed across the 16 Spec 3 commits (REST/gRPC/gNMI refuse `confirmed=true` per lack of rollback window; MCP has no config commit tool) | - |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | [recorded by main thread] |
| `./le spec review check` | [recorded by main thread] |
| Rounds | 3 |
| Reviewer lenses used | logic+wiring, security+edge-cases, design-docs (`yang-config-design.md` 2026-12-12 lockout decision), Go 7-question style pass |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| `code-1` | BLOCKER | REST, gRPC, and gNMI accepted `confirmed=true` / `ze-commit-confirmed=true` without an automatic rollback window; guards checked `Confirmed` without `SupportsConfirm` | `internal/component/api/rest/server.go`, `grpc/server.go`, `gnmi/set.go`, `internal/core/sourceaccess/commit_guard.go`, `internal/component/config/transaction/verify_risk.go` | `54d8fbb918`, `71f2c37612` |
| `code-2` | ISSUE | Unused `selection` parameter on `Server.VerifyConfigWithSelection` and `hub.VerifyCandidateConfig` | `internal/component/plugin/server/verify_only.go`, `cmd/ze/hub/verify_origin.go`, `verify_hook.go` | `54d8fbb918` |
| `doc-1` | ISSUE | `transaction/executor.go` exceeded 1000 lines | `internal/component/config/transaction/executor.go` | `54d8fbb918` (extracted `executor_ack.go`, `executor.go` now 916 lines) |
| `spec-1` | ISSUE | Spec listed MCP, `internal/plugins/firewall`, `internal/component/bgp`, and `test/cli/commit-verify-risk-warning.ci`, and did not note REST/gRPC/gNMI `confirmed=true` refusal | `plan/release/features/spec-commit-verify-risk-protocol.md` | Reconciled in closure edit |
| `doc-2` | ISSUE | `docs/guide/operations.md` ("SSH source access lists") still stated gNMI `ze-commit-confirmed` plumbed confirmed commits after `54d8fbb918` refused it | `docs/guide/operations.md` | `ab96b39ef7` |
| `doc-3` | ISSUE | `docs/architecture/config/transaction-protocol.md` ("Verify origin, structured warnings, verify-only, and risk gate") omitted `SupportsConfirm` from the risk-gate expression | `docs/architecture/config/transaction-protocol.md` | `ab96b39ef7` |

### Run 2
- **Verdict:** NOT CLEAN (`doc-2`, `doc-3` open; `code-1`, `code-2`, `doc-1`, `note-1`, `note-2` verified resolved; `spec-1` pending closure edit).
- **NOTEs recorded (no fix required):** `note-1` (missing newline in `docs/guide/config-editor.md`, resolved in `54d8fbb918`), `note-2` (missing `// Related:` headers, resolved in `54d8fbb918`), `note-3` (`cmd/ze/hub/verify_hook_test.go` `TestVerifyHookAdaptersHandleNilAndPreserveOrigin` passes `true, false` on `SurfaceREST` in pass-through unit test).
- **Design-docs lens (`yang-config-design.md`, 2026-12-12 lockout decision):** PASS.
- **7-question Go style pass (`54d8fbb918`, `71f2c37612`):** PASS.

### Run 3
- **Verdict:** CLEAN (`0` BLOCKER, `0` ISSUE; `rounds = 3`).
- Verified `ab96b39ef7`: `doc-2` (`docs/guide/operations.md`, "SSH source access lists") and `doc-3` (`docs/architecture/config/transaction-protocol.md`, "Verify origin, structured warnings, verify-only, and risk gate") accurately match `Server.Set` (`internal/component/gnmi/set.go`) and `TxCoordinator.shouldGateRiskWarnings` (`internal/component/config/transaction/verify_risk.go`).
- All prior IDs (`code-1`, `code-2`, `doc-1`, `doc-2`, `doc-3`, `spec-1`) resolved or reconciled in this closure commit.

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `pkg/plugin/rpc/verify_risk_test.go` | Yes | `ls -l`: 3786 bytes |
| `pkg/plugin/sdk/config_verify_context.go`, `config_verify_context_test.go` | Yes | `ls -l`: 3893 / 8447 bytes |
| `internal/core/sourceaccess/commit_guard_force_test.go` | Yes | `ls -l`: 2682 bytes |
| `internal/component/config/transaction/executor_ack.go`, `verify_risk.go`, `verify_risk_test.go` | Yes | `ls -l`: 2638 / 8770 / 10638 bytes |
| `internal/component/plugin/ipc/rpc_verify_origin_test.go` | Yes | `ls -l`: 3124 bytes |
| `internal/component/plugin/server/config_tx_bridge_verify_test.go`, `verify_only.go`, `verify_origin.go` | Yes | `ls -l`: 2864 / 5659 / 1020 bytes |
| `cmd/ze/hub/verify_hook.go`, `verify_hook_test.go`, `verify_origin.go`, `verify_origin_test.go` | Yes | `ls -l`: 2770 / 2095 / 2661 / 3213 bytes |
| `internal/component/iface/verify_risk.go`, `verify_risk_test.go` | Yes | `ls -l`: 9739 / 6567 bytes |
| `internal/component/bgp/plugin/verify_risk.go`, `verify_risk_test.go` | Yes | `ls -l`: 6449 / 4870 bytes |
| `internal/plugins/static/verify_risk.go`, `verify_risk_test.go` | Yes | `ls -l`: 3925 / 4144 bytes |
| `internal/plugins/ospf/verify_risk.go`, `verify_risk_test.go` | Yes | `ls -l`: 9943 / 6028 bytes |
| `internal/plugins/isis/verify_risk.go`, `verify_risk_test.go` | Yes | `ls -l`: 8000 / 5497 bytes |
| `internal/component/firewall/verify_risk.go`, `verify_risk_test.go` | Yes | `ls -l`: 14473 / 6227 bytes |
| `internal/plugins/policyroute/verify_risk.go`, `verify_risk_test.go` | Yes | `ls -l`: 8902 / 4516 bytes |
| `internal/component/cli/verify_live.go`, `verify_live_test.go` | Yes | `ls -l`: 1448 / 5124 bytes |
| `internal/component/web/verify_live_test.go` | Yes | `ls -l`: 4235 bytes |
| `internal/component/api/verify_live_test.go`, `rest/verify_live_test.go`, `grpc/verify_live_test.go` | Yes | `ls -l`: 2876 / 5481 / 3994 bytes |
| `internal/component/gnmi/commit_origin_test.go` | Yes | `ls -l`: 3072 bytes |
| `internal/test/fixture/commit_verify_risk_fixture.go`, `register_commit_verify_risk.go` | Yes | `ls -l`: 8088 / 374 bytes |
| `test/plugin/commit-verify-risk-warning.ci` | Yes | `ls -l`: 1937 bytes |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | `Origin` + `SessionRoute` on both verify callbacks | `git grep` + `task-2504`: `TestVerifyOriginAndWarningsJSON` PASS, `ipc` PASS; `task-2953`: `hub` `TestHubSessionRoute` PASS; `task-2764`: `commit-verify-risk-warning.ci` PASS |
| AC-2 | `Warnings` and `Capabilities` preserved together | `task-2504`: `pkg/plugin/sdk` PASS (11.058s) (`TestConfigVerifyWithContextPreservesWarningsAndCapabilities`, `TestLegacyOnConfigVerifyRemainsCompatible`) |
| AC-3 | `VerifyOnly` emits `EventVerifyAbort`, discards staged caps, never applies | `task-2916`: `transaction` PASS (95.191s) (`TestVerifyOnlyDiscardsStagedCapabilities`); `task-2953`: `plugin/server` PASS (`TestConfigTxBridgeVerifyOnlyLeavesCapabilitiesUntouched`) |
| AC-4 | Plain remote commit stops on `"risk"`, `"info"` does not block | `task-2916`: `TestExecuteGatesRiskWarnings` PASS; `task-2764`: `commit-verify-risk-warning.ci` PASS |
| AC-5 | `Confirmed && SupportsConfirm` or `Force` proceeds on `"risk"`; `Force` never bypasses `CheckCommitLockout` | `task-2916`: `TestExecuteGatesRiskWarnings` PASS; `task-2953`: `sourceaccess` `TestForceDoesNotBypassCheckCommitLockout` PASS (1.099s) |
| AC-6 | Local verified commit proceeds and returns warnings | `task-2916`: `TestExecuteGatesRiskWarnings` PASS |
| AC-7 | All 7 owning plugins emit structured `"risk"` warnings | `task-2504`: `TestPluginRiskWarnings` PASS in `iface`, `bgp/plugin`, `static`, `ospf`, `isis`, `firewall`, `policyroute` |
| AC-8 | SSH, Web, REST, gRPC `commit verify` run live `VerifyOnly` without mutation | `task-2622`: `cli` PASS (3.154s); `task-2578`: `web` PASS (5.210s); `task-2916`: `api`/`rest`/`grpc` PASS; `task-2764`: `.ci` PASS |
| AC-9 | SSH/Web plumb `Confirmed` & `Force`; REST/gRPC/gNMI refuse `confirmed=true` and plumb `Force` | `task-2916`: `rest`, `grpc`, `gnmi` `TestSurfaceCommitOriginPlumbing` PASS; `task-2622`: `cli` PASS; `task-2578`: `web` PASS; `git grep` confirmed 0 MCP commit tools |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| SSH remote `commit verify` -> hub `SessionRoute`/`VerifyOrigin` -> external plugin `OnConfigVerifyWithContext` -> `EventVerifyAbort` -> plain `commit now` refusal -> `commit confirmed` apply | `test/plugin/commit-verify-risk-warning.ci` | Read file (53 lines); runs `ze start commit-verify-risk.conf` + `le test fixture plugin/commit-verify-risk-driver $PORT2`; asserts `active:exists=true`, `candidate:absent=true`, `router-id 2.2.2.2`; 80/80 stress-repro (`task-2741`) and 1/1 promoted PASS (`task-2764`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestLegacyOnConfigVerifyRemainsCompatible` (`pkg/plugin/sdk`, PASS `task-2504`) and `TestVerifyOriginAndWarningsJSON` (`pkg/plugin/rpc`, PASS `task-2504`) confirm additive `omitempty` JSON fields remain backward-compatible |
| A-2 | confirmed | `TestVerifyOnlyDiscardsStagedCapabilities` (`transaction`, PASS `task-2916`) and `TestConfigTxBridgeVerifyOnlyLeavesCapabilitiesUntouched` (`plugin/server`, PASS `task-2953`) confirm `EventVerifyAbort` leaves live OPEN capabilities untouched |
| A-3 | confirmed | `TestHubSessionRouteBestEffort` (`cmd/ze/hub` PASS `task-2953`, `internal/component/iface` PASS `task-2504`) confirms best-effort resolution degrades cleanly without blocking commits |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/architecture/config/transaction-protocol.md` (`VerifyOnly`, `shouldGateRiskWarnings` requiring `Confirmed && SupportsConfirm`) | `internal/component/config/transaction/verify_risk.go` `TxCoordinator.shouldGateRiskWarnings`, `ab96b39ef7` | Yes |
| `docs/architecture/api/process-protocol.md` (`config-verify`, `config-operation-verify` optional `origin`/`warnings`) | `pkg/plugin/rpc/types.go`, `fb5604f49f` | Yes |
| `docs/plugin-development/protocol.md` (`OnConfigVerifyWithContext`, `OnConfigOperationVerifyWithContext`) | `pkg/plugin/sdk/config_verify_context.go`, `fb5604f49f` | Yes |
| `docs/guide/config-editor.md` (live `commit verify` and `"risk"` gate) | `internal/component/cli/verify_live.go`, `cmd/ze/hub/verify_hook.go`, `fb5604f49f`, `54d8fbb918` | Yes |
| `docs/guide/api.md` (REST/gRPC verify endpoints, `force`, `confirmed=true` refusal) | `internal/component/api/rest/server.go` `RESTServer.handleConfigCommit`, `grpc/server.go` `zeConfigServiceImpl.CommitSession`, `54d8fbb918` | Yes |
| `docs/guide/operations.md` (gNMI `ze-commit-force` and refused `ze-commit-confirmed`) | `internal/component/gnmi/set.go` `Server.Set`, `ab96b39ef7` | Yes |
| `features/configuration.md` (`Doc review` and scope gap) | `features/configuration.md` Meta table and Description, `fb5604f49f` | Yes |
| `docs/features/configuration.md` (unchanged; still accurate) | Read in full; covers BGP peer settings/limits/update groups/resilience/loop detect/capabilities/process bindings/dependency graph | Yes (`checked:`) |
| `website/compare/nos.md` (`website/data/comparisons/nos.json`, "Per-service source access lists") (unchanged; still accurate) | Read section; source access list + commit lockout claim remains true and stronger | Yes (`checked:`) |
| No MCP, config syntax, env var, metric, or RFC change | `git grep` on `internal/component/mcp/` found no commit tool; no YANG config leaf or RFC wire changes | Yes |
