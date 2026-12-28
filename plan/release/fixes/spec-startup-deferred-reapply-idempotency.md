# Spec: startup-deferred-reapply-idempotency

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | A commit that edits one part of a shared config root restarts the NTP sync worker, closes and reopens every RPKI cache session, and rebuilds the subscriber RADIUS clients and their CoA listener, although the config of none of them changed. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Provenance.** Deferred out of the closed `spec-startup-resilience` (Known
Limitations, risk R-1; its text is in git history, deleted by `e9a4ced83`).
That spec was reachability-only and said so: "the audit did not hunt for
idempotency gaps and none were incidentally observed." This spec is the hunt
and its fixes.

**The contract.** Applying config a plugin already runs is a no-op: no
teardown, no rebuild, no closed socket, no restarted worker. A plugin receives
such an apply for two reasons, both read at the producer
(`reloadConfigSections`, `rootHasChanges`):

| Trigger | Why an unchanged config arrives |
|---------|---------------------------------|
| Shared root | A plugin is enrolled when the root it declared has a diff. A plugin that declares `environment`, `bgp`, `l2tp` or `service` and reads one container under it is enrolled by an edit anywhere else under that root |
| Read root | A plugin that declares a read root (`ConfigReads`) receives every root it declared, whole, as soon as one of them changed |

**What the hunt found.** Three plugins tear down and rebuild on such an apply:

| Plugin | Declared root | What an unrelated edit does today |
|--------|---------------|-----------------------------------|
| `ntp` | `environment` | Stops the sync worker, waits for it, and starts a new one |
| `bgp-rpki` | `bgp`, reads `pki` | Stops every RTR session to the RPKI caches and creates new ones |
| `l2tp-auth-radius` | `l2tp` | Builds two new RADIUS clients, closes the old authentication client, closes the CoA listener and binds it again |

**The work.**

1. Fix the three: an apply whose candidate equals the running config changes
   nothing in the plugin, and leaves nothing for a rollback to undo.
2. NTP takes its transaction from `sdk.ConfigTx`, which already holds that
   comparison. That also gives NTP the rollback it lacks: today a transaction
   that NTP applied and another plugin failed leaves NTP on the config the
   commit did not install.
3. Finish the audit: the handlers listed as `not read` in `## Re-apply audit`
   are classified at the producer, and each one found to tear down on an
   unchanged config is fixed here by the same contract, with a test.
4. Fix the converse defect in `bgp-healthcheck` (added 2026-12-21, AC-12). An
   unchanged apply rightly leaves the probe running, but the same reload can
   add the probe's watchdog group to another peer. The probe then owes that
   peer its standing command and sends nothing. The contract stays as it is:
   the probe is not restarted. How the command reaches the new entry is not
   designed yet: `## Open design question`.

**Out of scope.** Root-granularity delivery stays as it is: verifiers that
check a relation across roots depend on receiving sibling sections
(`reloadConfigSections`). The restart trigger of the July skeleton (boot
against dataplane objects a previous run left) is not designed here; see
`### Choices for Thomas`.

## Required Reading

- [ ] `ai/doors/system.md` - what every change keeps
  → Constraint: a plugin runs internal or forked; the fix lives inside each plugin's own callbacks and reaches nothing by a Go call into another component.
  → Constraint: `pkg/` is a published contract; this spec uses `sdk.ConfigTx` as it is and changes nothing under `pkg/`.
- [ ] `ai/doors/system-plugins.md` - NTP
  → Constraint: trap "A nil parsed config read as nothing to apply": an absent `ntp` block is a real answer (disabled), never "skip".
- [ ] `ai/doors/bgp-plugins.md` - RPKI
  → Constraint: the scoped package test runs with `-tags ze_bgp`; `./le rfc check` judges the RFC-tagged tests of the package.
- [ ] `ai/doors/access-security.md` - subscriber RADIUS
  → Constraint: trap "A field list over a config type misses the next field" (`peerConfigChanged`): the equality that decides a skip covers the whole config value, never a list of named fields.
  → Constraint: the CoA listener answers RFC 5176 requests from the operator's policy system; while it is closed they are lost.
- [ ] `docs/architecture/config/transaction-protocol.md` - section 2, "Phase 3: Rollback (conditional)", the `sdk.ConfigTx` paragraph
  → Decision: `sdk.ConfigTx` "installs nothing when the candidate is absent or deeply equal to the running config (so a shared-root edit outside the plugin's subtree restarts nothing)". It is the mechanism for a plugin whose whole config is one parsed value.
  → Constraint: a no-change apply drops the undo set of an earlier apply, because the SDK runs the rollback handler after every apply the plugin accepted.
- [ ] `ai/rules/rfc-conformance.md` - before the RPKI and RADIUS edits
  → Constraint: no RTR, RADIUS or NTP message, field or state rule changes; a tagged test whose body changes owes its record.

## Current Behavior

**Source files read:**
- [ ] `internal/component/plugin/server/reload.go` - `reloadConfig` enrolls every process whose `reloadConfigSections` is non-empty; `rootHasChanges` is prefix-aware over the declared root and compares nothing against what the plugin last applied
- [ ] `internal/component/plugin/server/reload_compensation.go` - `reloadConfigSections` delivers each changed declared root, and every declared root whole when the plugin declares `ConfigReads` and one of them changed
- [ ] `internal/component/plugin/server/reload_tx.go` - `buildTxInputs` builds one participant per enrolled plugin; owned roots go to `ConfigRoots`, read roots to `WantsConfig`
- [ ] `internal/component/config/transaction/orchestrator.go` - `Participant.FilterDiffs` selects by exact root and appends every section of a matched root
- [ ] `pkg/plugin/sdk/config_tx.go` - `ConfigTx.Apply` returns without installing when the candidate is absent or `reflect.DeepEqual` to the running config, and clears `previous`; `Rollback` installs the replaced config back
- [ ] `internal/plugins/ntp/register.go` - `runNTPPlugin` declares `WantsConfig` `environment`; `OnConfigVerify` stages any delivered `environment` section in `pendingNTPConfig`; `applyStagedConfig` hands it to `startWorker`, which stops and waits for the running worker, unsubscribes, then starts a new one, with no comparison; `OnConfigRollback` only clears the staged candidate
- [ ] `internal/plugins/ntp/ntp.go` - `ntpConfig` holds a bool, a string slice, three ints and a string, so it compares by value
- [ ] `internal/component/bgp/plugins/rpki/rpki.go` - `OnConfigVerify` composes the delivered sections over the running config, so a candidate always exists; `OnConfigApply` calls `replaceConfig(current, next)`; `startSessions` opens with `stopSessions` and builds new `RTRSession` values and a new cache group
- [ ] `internal/component/bgp/plugins/rpki/rpki_reload.go` - `replaceConfig`: when both configs have cache servers and `sameRPKIPolicy` holds, it calls `startSessions(next)` with no check that the transport changed
- [ ] `internal/component/l2tp/plugins/authradius/register.go` - `OnConfigApply` calls `replaceConfig(pending)` for every verified transaction; `activateRadiusConfig` builds the authentication and accounting clients, swaps them in, closes the replaced authentication client, closes `activeCoA` and calls `startCoAListener`; the apply then sets `applied` and clears `awaitingAcceptance`
- [ ] `internal/component/bgp/plugins/healthcheck/healthcheck.go` - `runProbe` sends the state's command when the state changed, when `debounce` is false, or when the last command failed (`standingWatchdogFailure`). With `interval 0` it enters END after a command succeeded and only waits to be stopped. A disabled probe sends again only after a failure, whatever `debounce` says. `applyConfig` keeps an unchanged probe running and tells it nothing (read 2026-12-21)
- [ ] `internal/component/bgp/plugins/healthcheck/config_tx.go` - the probe set is a `sdk.ConfigTx`, so a reload that changes no probe does not even call `applyConfig`
- [ ] `internal/component/bgp/plugins/watchdog/config_tx.go` - `carryEntryState` gives an entry new to an up peer the state its config writes (`withdraw true`: withheld). It does not look at the state of the same group on other peers
- [ ] `internal/component/bgp/plugins/watchdog/server.go` - `handlePoolActionAll` moves the peers that carry the group when the command arrives and keeps no record of the command; `handleStateUp` announces only entries already marked announced or announced by config, so a new session of the added peer does not repair it

**Behavior to preserve:**
- Root-granularity delivery, and whole delivery to a plugin that declares a read root.
- A changed config still applies with the effect it has today: NTP hands off synchronously (one clock writer), an RPKI transport-only change restarts the sessions without revalidating the RIB, an RPKI policy change revalidates, a RADIUS change replaces the clients and rebinds the CoA listener.
- An apply with no verified candidate is refused by NTP and RPKI.
- `ApplyBudget` and `VerifyBudget` of each plugin.
- The guards that already hold (`## Re-apply audit`, verdict `no-op`).

**Behavior to change:**
- NTP, RPKI and subscriber RADIUS do nothing on an apply whose candidate equals the running config.
- NTP's rollback puts the previous config back.
- An entry that a reload adds to a watchdog group takes the standing state of the unchanged probe that drives the group.

## Re-apply audit

Read on 2026-12-07 at `66c0849ac7`. A package is named by its directory and the
symbol that decides.

| Participant | Shared or read root | Deciding symbol | Verdict |
|-------------|--------------------|-----------------|---------|
| 29 packages that call `sdk.NewConfigTx` (the six `service` plugins, `irr`, `cos`, `container`, `routingtable`, `isis`, `ospf`, `policy`, `sysrib`, `vpp`, `l2tp/plugins/pool`, and under `bgp/plugins`: `adj_rib_in`, `rib`, `rs`, `gr`, `healthcheck`, `role`, six `filter_*`, `filterapi`) | various | `ConfigTx.Apply` | no-op, read at `ConfigTx.Apply`; each package's parse and wrapper not read |
| `bgp/plugins/bmp` | `bgp`, `environment`, `system` | `bindReceiverListeners` binds only addresses not held; `applySenderConfig` returns when behavior, identity and collectors are equal | no-op |
| `bgp/plugins/watchdog` | `bgp` | `watchdogServer.reconcile` carries each peer's state into the target pools | no-op at the entry; `carryPeerState` not read |
| `bgp/plugins/ls_export` | its exporter root | `topologyExporter.resume` stores the config and starts a worker only when none runs | no-op |
| `bgp/plugins/epe` | its root | `Source.Configure` reconciles labels by difference and emits a link-state snapshot | no teardown; whether an identical snapshot is suppressed is not read |
| `l2tp/plugins/authlocal` | `l2tp` | `setUsers` swaps the user table | no-op in effect |
| `l2tp/plugins/shaper` | `l2tp` | stores the config pointer | no-op in effect |
| `plugins/policyroute` | reads `firewall` | `applyPolicies` returns when `policiesUnchanged` | no-op |
| `plugins/ntp` | `environment` | `startWorker` | **tears down** |
| `bgp/plugins/rpki` | `bgp`, reads `pki` | `replaceConfig`, `startSessions` | **tears down** |
| `l2tp/plugins/authradius` | `l2tp` | `activateRadiusConfig` | **tears down** |
| `plugins/redistribute` | reads `policy` | `ruleState.apply` builds a new evaluator and calls `reconcileConsumers` | not read past the entry |
| `plugins/static` | reads `bfd`, `routing-table`, `interface` | `applyStaticSection` | not read past the entry |
| `plugins/vrrp` | reads `sysctl` | `engine.apply` builds the desired groups against the running instances | not read past the entry |
| `component/ike/engine` | reads `pki` | `ikeConfigStaging.commit` | not read past the entry |
| `component/iface` | reads `class-of-service` | `applyPendingConfig` | not read |
| `component/bgp/plugin` (the BGP engine) | reads `bfd` | its `OnConfigApply` | not read |
| `component/firewall` and its `plugins/domain`, `plugins/irr` | `firewall` | `stageConfig`, `domainPlugin.configure`, `irrPlugin.configure` then `passNow` | not read past the entry |
| every other package with an `OnConfigApply` and no read root (`bfd`, `sysctl`, `traffic`, `copp`, `fib/*`, `flowexport`, `ldp`, `mrt`, `rsvpte`, `trafficusage`, `anomaly/*`, `ddos/*`) | none found | - | enrolled only when its own root has a diff, provided no other participant declares the same root: the root constants of these packages are not resolved |

## Open design question

Undecided, recorded 2026-12-21: how the standing command of an unchanged probe
reaches an entry the same reload added (AC-12). `bgp-healthcheck` and
`bgp-watchdog` are two participants of one transaction, and the healthcheck
design relies on their applies being order-independent. A command sent before
bgp-watchdog reconciled its pools moves the old entries, succeeds, and misses
the new one, so a resend from the healthcheck apply alone does not fix the
defect. Candidates, none chosen:

| Candidate | What it must settle |
|-----------|---------------------|
| bgp-healthcheck sends the standing command again after the reload | A signal that comes after bgp-watchdog's apply, since `ConfigTx.Apply` skips the install of an unchanged probe set and gives no order between the two. An announce with a MED bypasses the pool's dedup, so a plain resend also sends an UPDATE to every peer that already has the route |
| bgp-watchdog keeps the last command of each group and gives it to an added entry in `reconcile` | It needs no order between the two applies. It qualifies "Newly added routes use the initial state that their configuration selects" (`docs/architecture/rib-transition.md`, "Watchdog initial announcement state"), and must say when a kept command ends: a probe that exited, a command an operator typed |

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| `sdk.ConfigTx` | `pkg/plugin/sdk/config_tx.go` `ConfigTx`; `docs/architecture/config/transaction-protocol.md`, "Phase 3: Rollback (conditional)" | Verify holds a parsed candidate, apply skips a candidate equal to the running config and keeps the replaced one, rollback installs it back | extends its use: NTP's hand-written staging (`pendingNTPConfig`, `applyStagedConfig`, `errApplyWithoutVerify`) is deleted and NTP registers a `ConfigTx` over `ntpConfig`. The type itself is unchanged |
| Per-handler comparison | `bgp/plugins/bmp` `applySenderConfig`; `plugins/policyroute` `policiesUnchanged` | A handler whose apply needs the previous config compares and returns | extends the pattern to RPKI and subscriber RADIUS, whose applies need the previous config (`replaceConfig(previous, next)`) or a nil config and the reload-acceptance state, which `ConfigParser` and `ConfigInstaller` do not carry |
| `sameRPKIPolicy` | `bgp/plugins/rpki/rpki_reload.go` | Decides whether a config change needs the RIB revalidated | does not apply to the skip: it is a list of named policy fields and says nothing about the transport. It keeps its one job |
| Root-granularity delivery | `plugin/server` `reloadConfigSections`, `rootHasChanges` | Enrolls a plugin by declared root | does not apply: unchanged, out of scope |
| Reload conformance round trip | `spec-single-owner-reload-reconcile-1-tx-conformance` (closed; `internal/component/plugin/all/reload_conformance_test.go`) | Runs a registry-derived test of apply, change, rollback and restart for every participant that owns a root | does not overlap: that suite verifies config apply/rollback/restart round trips per root; this spec's per-plugin tests stay for unchanged shared/read-root idempotency |
| Resend of a refused watchdog command | `bgp/plugins/healthcheck/healthcheck.go` `runProbe`, `resendRefusedCommand`; `docs/architecture/bgp/healthcheck-plugin.md`, "The decisions" | Sends the state's command again while the last one failed, so a pool a later reload adds gets the probe's state | extends: it covers a group that no peer carried. A command that succeeded for one peer leaves no failure, so an entry added to a second peer is missed (AC-12) |
| Announce state carried over a reload | `bgp/plugins/watchdog/config_tx.go` `reconcile`, `carryEntryState` | Keeps each kept entry's state per peer; an added entry takes its configured state | extends or stays, by the answer to `## Open design question` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/config/transaction-protocol.md` | Phase 3: Rollback (conditional) | the page of `pkg/plugin/sdk/config_tx.go`, which NTP adopts | "candidate is absent or deeply equal to the running config (so a shared-root" | agrees | NTP takes this behavior by registering a `ConfigTx`; RPKI and RADIUS give the same answer inside their own handlers |
| `docs/architecture/api/process-protocol.md` | Design decisions | `// Design:` page of files in `internal/plugins/ntp` and `rpki` | "Every engine operation names the message it carries" | agrees | No engine operation is added or changed; the three plugins answer the config callbacks they already answer |
| `docs/architecture/api/process-protocol.md` | Design decisions | same | "never drops events on queue overflow" | agrees | Event delivery is untouched; the change is inside the apply handlers |
| `docs/architecture/api/process-protocol.md` | Design decisions | same | "a plugin that only an optional dependency edge loads" | agrees | Nothing changes which plugin loads or what its start failure does; a skipped apply is a success, never a failure |
| `docs/architecture/api/process-protocol.md` | Design decisions | same | "mints one internal, non-wire boolean grant" | agrees | No grant, process field or wire field is added |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` page of a test in `internal/plugins/ntp` | "several versions are installed side by side" | agrees | The fix touches no install layout; it is confined to three plugins' reload handlers |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same | "The launcher runs the latest installed version" | agrees | No launcher or version selection is involved |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same | "The systemd unit that ze install systemd writes runs the launcher" | agrees | No unit file is written or read |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same | "Old versions are kept: installing a version removes no other" | agrees | Nothing is installed or removed |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same | "The version commands take the spelling the CLI grammar requires" | agrees | No command is added or renamed |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same | "There is no install.sh" | agrees | No release artifact is added |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same | "Ze does not require root to run" | agrees | No privilege is added: NTP keeps the one worker and the capability it already needs |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same | "A first-release version directory holds ze alone" | agrees | No VPP code or packaging is touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same | "On vendor Linux kernels, the generated ze.service unit emits the root-privileged kernel-module loading pre-step" | agrees | No unit step or kernel module is involved |
| `docs/features/interfaces.md` | Design decisions | `// Design:` page of the clock and doctor files in `internal/plugins/ntp` | "claims every discovered device by default" | agrees | `ze init` is not touched |
| `docs/features/interfaces.md` | Design decisions | same | "takes only an explicit answer" | agrees | No prompt is added |
| `docs/features/interfaces.md` | Design decisions | same | "MTU, MAC address, and interface/IP migration are declarative through configuration editing" | agrees | No interface command is added; the three fixes are reached only through a commit or reload |
| `docs/architecture/config/syntax.md` | Design decisions | `// Design:` page of a test in `internal/plugins/ntp` | "The short form at the edge of the tree is a screen display only" | agrees | No printer or parser is touched |
| `docs/architecture/config/syntax.md` | Design decisions | same | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | No printer is touched |
| `docs/architecture/config/syntax.md` | Design decisions | same | "A validation hint whose line is the line that opens a context" | agrees | No editor view is touched |
| `docs/architecture/config/syntax.md` | Design decisions | same | "A deactivated list entry never shares its key with another entry of the same list" | agrees | The plugins parse the same delivered sections as today; no key handling changes |
| `docs/architecture/testing/interop.md` | Design decisions | `// Design:` page of the chrony test in `internal/plugins/ntp` | "checks only the kernel capabilities it actually requires" | agrees | No interop suite or capability list is changed |
| `docs/architecture/testing/interop.md` | Design decisions | same | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal" | agrees | No ExaBGP comparison is touched |
| `docs/architecture/testing/interop.md` | Design decisions | same | "Repair the scoped VPN helper startup race in spec #4" | agrees | No VPN helper or fixture is touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `// Design:` page of a test in `internal/plugins/ntp`; anchored to `rpki.go` | "starts each declared external program in query mode, never its run loop" | agrees | NTP's `ConfigTx` is built and registered inside the run function, so a declaration query still starts nothing |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `// Design:` page of files in `rpki` | "The RIB owes no order between different prefixes it sends together" | agrees | An unchanged RPKI apply sends nothing to the RIB; a changed one revalidates as today |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `rpki.go` | "The pipe wins: a command path names the subject and stops" | agrees | No command or pipe is added |
| `docs/architecture/api/commands.md` | Design decisions | same | "A pipe operation works on the answer of the command before it" | agrees | No pipe operation is touched |
| `docs/architecture/api/commands.md` | Design decisions | same | "reserve storage for its restart marker before it is needed" | agrees | The graceful-restart marker is not touched |
| `docs/architecture/api/commands.md` | Design decisions | same | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | No output layout is touched |
| `docs/architecture/api/commands.md` | Design decisions | same | "are declared command-owned pipe operations" | agrees | No BGP peer view is touched |
| `docs/architecture/api/commands.md` | Design decisions | same | "MTU, MAC address, and interface/IP migration are declarative through configuration editing" | agrees | No interface command is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` page of a test in `rpki` | "we should use/store the hash of the yang we pre-compiled" | agrees | No YANG file changes, so no cache input changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated file is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "The interactive CLI and config editor follow shell key conventions" | agrees | No editor key handling is touched |
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Code that only works internal is broken." | agrees | Each fix is inside the plugin's own verify, apply and rollback callbacks, which the SDK serves internal and forked alike |
| `docs/architecture/bgp/healthcheck-plugin.md` | The decisions | the primary design page of `bgp/plugins/healthcheck` | "A refused watchdog command is sent again until it succeeds." | agrees | AC-12 keeps that resend and covers the case it cannot see: a command that succeeded before the reload added an entry |
| `docs/architecture/rib-transition.md` | Watchdog initial announcement state | `// Design:` page of `bgp/plugins/watchdog/server.go` | "true holds the route until an explicit announce command" | agrees | The added entry is withheld until a command moves it; AC-12 makes the probe's standing command that command. A candidate that departs from this section is judged when the open question is settled |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `// Design:` page of `bgp/plugins/watchdog/given.go` | "answers a route refresh the way ExaBGP does" | agrees | Route refresh is not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | same | "Use the 5.0 format for API 4 neighbor inspection." | agrees | No ExaBGP output is touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | same | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | No config root or runner is added; AC-12 is about configured entries, not routes a script gave |
| `docs/architecture/exabgp-bridge.md` | Design decisions | same | "The routes of a migrated ExaBGP script skip the RIB" | agrees | The bus `rib` switch is not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | same | "ExaBGP wrapper endpoints request `base64`" | agrees | UPDATE delivery to a wrapper is not touched |

## Data Flow

### Entry Point
- A commit or reload reaches `Server.reloadConfig` with the candidate tree and its diff.

### Transformation Path
1. `reloadConfig` asks `reloadConfigSections` for each running plugin; a non-empty answer enrolls it.
2. `buildTxInputs` and the coordinator deliver verify, then apply, to each enrolled plugin.
3. The plugin's verify parses the delivered sections into a candidate.
4. The plugin's apply compares the candidate with the config it runs. Equal: it returns success, changes nothing, and holds no undo state. Different: it applies as today and keeps what it replaced.
5. A rollback after an equal apply does nothing in that plugin.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine -> plugin | `config-verify`, `config-apply`, `config-rollback` callbacks of the SDK, unchanged | No |
| Plugin -> its runtime | NTP `startWorker`; RPKI `startSessions`; RADIUS `activateRadiusConfig` | No |

### Integration Points
- `sdk.ConfigTx.Register` binds NTP's configure, verify, apply and rollback.
- `replaceConfig` (RPKI) and the `OnConfigApply` handler (RADIUS) gain the comparison.

### Changed-Wire Census

No wire changes. The transaction events and their payloads, the SDK callback
set, and the RTR, RADIUS and NTP exchanges are untouched: the change is whether
a plugin acts on an apply it already receives.

**Search evidence:** `grep -rln "OnConfigApply(" internal pkg cmd` (control: it lists `internal/plugins/ntp/register.go` and `pkg/plugin/sdk/sdk_callbacks.go`) and `grep -rn "WantsConfig:" internal cmd` gave the participant population of `## Re-apply audit`; `grep -rn "ConfigReads:" internal pkg` gave the read roots. No encoder, decoder or event type is in the change.

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | The 29 `ConfigTx` packages skip an unchanged apply | Read at `ConfigTx.Apply` only; a config value holding a func or a channel never compares equal | Audit phase reads each parse result type | unvalidated |
| A-2 | A running RTR cache group recovers a dead session by itself, so keeping it across an apply loses no reconnect | `newCacheGroup(...).Run` polls the sessions; not read | Read `cacheGroup.Run` before the RPKI edit; if a session can stay dead, the skip also requires the group to be live | unvalidated |
| A-3 | NTP's rollback handoff fits the rollback wait | The handoff waits at most one in-flight query, about 5 s (`ApplyBudget` comment); the rollback ack wait of `collectRollbackAcks` is not read | Read it; `TestNTPRollbackRestoresPreviousConfig` | unvalidated |
| R-1 | The RPKI comparison never holds, so the fix is silent: `sortCachesByPreference` sorts the running config's servers in place, while a candidate is in config order | AC-5's test stays red | Compare independent of that order, or sort the candidate at parse |  |
| R-2 | A stale undo: RADIUS keeps `applied` and `previous` from an earlier committed transaction, an equal apply returns early, and the rollback of that transaction puts back a config two commits old | A rollback after an unrelated edit changes RADIUS servers | The equal apply clears the undo state, as `ConfigTx.Apply` does; `TestRadiusRollbackAfterUnchangedApplyDoesNothing` |  |
| R-3 | A nil slice and an empty slice differ under deep equality | One needless restart, never a missed change | Accepted: the error is on the safe side |  |
| R-4 | A skip hides a config the plugin failed to install | An install that failed and lost the running config | NTP: `ConfigTx` skips the comparison while broken. RPKI and RADIUS: `current` is advanced only after a successful replace, which stays |  |
| R-5 | The skip compares against the last delivered config instead of the one applied | A verify that was never applied changes the baseline | The baseline is the plugin's `current` (RPKI, RADIUS) or `ConfigTx.running`, each written only by a successful apply |  |
| R-6 | The fix for AC-12 announces again to peers that already have the route, on every `bgp` reload | An UPDATE to an unchanged peer after an unrelated edit | AC-12 forbids it, and its `.ci` counts the UPDATEs of the first peer |  |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Reload that edits an `environment` leaf outside `ntp` | → | NTP `ConfigTx.Apply` skips `startWorker` | `test/reload/ntp-unrelated-environment-edit.ci` |
| Reload that edits a BGP peer description, RPKI configured | → | RPKI `replaceConfig` keeps the sessions | `test/reload/rpki-unrelated-bgp-edit.ci` |
| Reload that edits the L2TP shaper rate, RADIUS configured | → | RADIUS apply keeps clients and CoA listener | `test/reload/radius-unrelated-l2tp-edit.ci` |
| Reload that adds an UP probe's watchdog group to a second peer | → | The probe's standing command reaches the added entry (producer open) | `test/reload/bgp-healthcheck-group-added-to-second-peer.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | NTP enabled; a reload changes only an `environment` leaf outside `ntp` | The reload succeeds, the same sync worker keeps running (one `ntp: sync worker started` line since boot) and `show system ntp` answers enabled with the same servers | None: no worker stop is owed, because the NTP config did not change |
| AC-2 | A reload changes an `ntp` leaf | The worker is handed off synchronously to the new config and `show system ntp` answers from the new worker, as today | This one restart, because the config changed and one clock writer must hold |
| AC-3 | NTP applied a changed config and another participant's apply fails | After the rollback NTP runs the previous config: its worker carries the previous servers and interval | The handoff back to the previous config, because the rollback must undo the apply |
| AC-4 | A `config-apply` reaches NTP with no accepted verify | It is refused with `sdk.ErrConfigApplyUnverified` and the running worker is untouched | None: an unverified apply installs nothing |
| AC-5 | RPKI has cache servers; a reload changes `bgp` outside the RPKI config and leaves `pki` as it is | The reload succeeds; the RTR sessions and their cache group are the same objects after the apply, and a rollback of that transaction leaves them running | None: no session stop is owed, because neither policy nor transport changed. The expiry check of held data at the head of `replaceConfig` still runs, because RFC 8210 Section 6 forbids keeping expired data |
| AC-6 | A reload adds a cache server, changes one field of a server or its TLS settings, or changes the PKI material RPKI uses | The sessions restart on the new config with no RIB revalidation; a policy change revalidates. Both as today | These restarts, because the transport changed |
| AC-7 | RADIUS configured; a reload changes `l2tp` outside the RADIUS config | The reload succeeds; the authentication client, the accounting client and the CoA listener socket are the same objects after the apply, the remote auth handler stays registered and answers, and `awaitingAcceptance` holds the value it had | None: nothing of RADIUS changed |
| AC-8 | A reload changes a RADIUS server, timeout or CoA port, or removes the RADIUS config | Clients and listener are replaced or retired as today | These replacements, because the config changed |
| AC-9 | A rollback follows an equal apply in RADIUS, after an earlier committed transaction had replaced the config | RADIUS keeps the config that earlier transaction installed | None: the equal apply cleared the undo state, so nothing older can come back |
| AC-10 | A field is added to `rpkiConfig`, to a cache server, or to `radiusConfig` | A change of that field alone is applied, not skipped: a test that walks the fields by reflection and changes each in turn sees a replace for every one | A field the test documents as not part of the running state, with the reason; none exists today |
| AC-11 | Each `## Re-apply audit` row marked `not read` | The row carries a verdict with its deciding symbol; a handler that tears down on an unchanged config is fixed in this spec under the same contract, with a unit test red before and green after, and its own AC added here | A handler that reconciles by difference stays as it is, because it already meets the contract |
| AC-12 | A probe announced its watchdog group and the command succeeded. A reload leaves the probe unchanged and adds that group, with `withdraw true`, to a second peer. Cases: UP with `debounce true`; `interval 0` after END; `disable true` in metric mode | The second peer receives the route with the MED of the probe's state, with no state change and no `clear bgp healthcheck`, whichever of bgp-healthcheck and bgp-watchdog applies first. The probe is not restarted, and a peer whose group the reload did not change receives no UPDATE | An entry no probe drives keeps its configured state, because no command stands for it |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestNTPApplyUnchangedConfigKeepsWorker` (`internal/plugins/ntp`) | AC-1: verify then apply of an equal `environment` section calls the installer zero times; red today | |
| `TestNTPApplyChangedConfigRestartsWorker` | AC-2: one install with the new config | |
| `TestNTPRollbackRestoresPreviousConfig` | AC-3: rollback installs the replaced config; red today | |
| `TestNTPApplyWithoutVerifyRefused` | AC-4; replaces the test of `errApplyWithoutVerify` and proves the same refusal | |
| `TestRPKIApplyUnchangedConfigKeepsSessions` (`internal/component/bgp/plugins/rpki`, `ze_bgp`) | AC-5: same session slice and stop channel, channel not closed; red today | |
| `TestRPKIApplyChangedTransportRestartsSessions` | AC-6: one case per transport field and for the PKI material | |
| `TestRadiusApplyUnchangedConfigKeepsClientsAndCoA` (`internal/component/l2tp/plugins/authradius`) | AC-7; red today | |
| `TestRadiusApplyChangedConfigReplacesClients` | AC-8 | |
| `TestRadiusRollbackAfterUnchangedApplyDoesNothing` | AC-9 | |
| `TestRPKIConfigEqualityCoversEveryField`, `TestRadiusConfigEqualityCoversEveryField` | AC-10 | |
| `TestStandingCommandReachesEntryAddedByReload` (`bgp/plugins/healthcheck` or `bgp/plugins/watchdog`, by the open question; `ze_bgp`) | AC-12: each case, in both apply orders; red today | |

A test that replaces an existing one (`errApplyWithoutVerify`, `applyStagedConfig`) goes to `ze-test-judge` before it lands.

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ntp-unrelated-environment-edit` | `test/reload/ntp-unrelated-environment-edit.ci` | NTP enabled, operator edits another `environment` leaf and reloads; the reload completes, the log holds one worker start, `show system ntp` still answers | |
| `rpki-unrelated-bgp-edit` | `test/reload/rpki-unrelated-bgp-edit.ci` | RPKI cache configured, operator edits a peer description and reloads; the log holds one `rpki: configured RTR cache server` line per server | |
| `radius-unrelated-l2tp-edit` | `test/reload/radius-unrelated-l2tp-edit.ci` | RADIUS configured, operator edits the shaper rate and reloads; the log holds one `l2tp-auth-radius: configured` line | |
| `bgp-healthcheck-group-added-to-second-peer` | `test/reload/bgp-healthcheck-group-added-to-second-peer.ci` | A probe with `debounce true` is UP and its route is at peer 1; the operator adds the group to peer 2 and reloads; peer 2 receives the route with the probe's MED, and peer 1 receives no further UPDATE (AC-12) | |

Each `.ci` waits on the reload generation, never on time, and is written through `ze-test`.

## Subsystems changed
- `internal/plugins/ntp` - the config transaction becomes a `sdk.ConfigTx` over `ntpConfig`; the hand-written staging is deleted
- `internal/component/bgp/plugins/rpki` - an apply whose candidate equals the running config in policy and transport keeps the sessions
- `internal/component/l2tp/plugins/authradius` - an apply whose candidate equals the running config changes nothing and clears the undo state
- `internal/component/bgp/plugins/healthcheck` - the standing command of an unchanged probe reaches an entry the same reload added (AC-12)
- `internal/component/bgp/plugins/watchdog` - the other side of AC-12: which of the two plugins carries the change is the open question

### Integration Checklist
- [ ] YANG, CLI grammar, completion, env var, doctor check, metrics: N-A, the fix adds no config, command, dependency or message

### Documentation Update Checklist
- [ ] `docs/architecture/config/transaction-protocol.md`, "Phase 3: Rollback (conditional)": state that a participant on a shared or read root answers an unchanged config with a no-op, by `ConfigTx` or by its own comparison, and name RPKI and RADIUS as the hand-written cases
- [ ] `docs/guide/rpki.md` (the `// Design:` page of the reload code): an edit outside the RPKI config keeps the cache sessions
- [ ] `docs/architecture/bgp/healthcheck-plugin.md`, "The decisions": what an unchanged probe owes an entry a reload adds (AC-12), and `docs/architecture/rib-transition.md` if the chosen candidate changes it
- [ ] Other pages verified through `./le spec citation anchors spec <path>` in the phase that edits the code

## Design presentation

### What changes
- An edit elsewhere in `environment`, `bgp` or `l2tp` no longer restarts NTP's sync worker, RPKI's cache sessions, or the subscriber RADIUS clients and CoA listener.
- A rolled-back commit leaves NTP on the config it ran before the commit.
- A peer added to a health-checked watchdog group gets the route at that commit, not at the next state change of the probe. The mechanism is not chosen yet (`## Open design question`), so this design is not ready to present.

### Before and after
- **Before:** an operator sets `environment { web { ... } }` and commits. NTP logs `ntp: sync worker started` again and its status answers unknown until the new worker publishes. An operator edits a peer description: every RPKI cache connection is closed and reopened. An operator edits the L2TP shaper rate: the RADIUS clients are rebuilt and the CoA port is closed and bound again, so a Disconnect-Request sent in that window is lost.
- **After:** the same three commits succeed and none of those lines or reconnects appear. Changing an NTP server, a cache server or a RADIUS server behaves as before.

### Alternatives set aside
- **Narrow NTP's declared root to `environment/ntp`.** It would stop the enrolment for a sibling edit, but an edit whose diff key is the `environment` container still enrolls NTP, and it leaves the missing rollback. It also changes what is delivered, which the Task keeps out of scope.
- **Move RPKI and RADIUS onto `sdk.ConfigTx`.** RPKI's parse composes over the running config and its install needs the previous config to decide revalidation; RADIUS's apply is tied to a nil config and the reload-acceptance state. `ConfigParser` and `ConfigInstaller` carry neither, so the move would widen a published SDK type for two users.
- **Compare in the coordinator against what each plugin last applied.** The engine would have to know what part of a root each plugin reads, which is the plugin's own knowledge, and a plugin that failed an install would be skipped by a comparison it does not control.

### Documents departed from
none

### Choices for Thomas
- **Where the restart trigger goes.** The July skeleton also asked that a daemon restart against dataplane objects a previous run left (interfaces, routes, nft tables, tc, ip rules) neither errors nor duplicates. It is not researched or designed here: it is Linux-only, per backend, and proven only in QEMU. Example: `systemctl restart ze` on a router with tunnels and static routes must come back with one of each and no `file exists`. (a) It goes to the `single-owner-reload-reconcile` family, whose child 1 plans a restart step for every participant that owns a root and whose child 3 (post-release) covers firewall tables a previous process left; this spec closes on re-apply alone. (b) It stays here as a second phase with its own research. Recommendation: (a), with child 1's restart step checked against kernel objects for interfaces, routes, tc and ip rules, which this agent did not verify.

## Implementation Steps

1. **Phase: NTP** -- write the four NTP unit tests and the `.ci` (red: worker restarts, rollback keeps the new config); replace the staging with a `ConfigTx` whose parse reports the `environment` section present and whose unconfigured value is the disabled default; delete `pendingNTPConfig`, `applyStagedConfig` and `errApplyWithoutVerify`; update the comments that describe them.
2. **Phase: RPKI** -- read `cacheGroup.Run` (A-2); write the RPKI tests and `.ci`; add the whole-value comparison ahead of `startSessions` in the equal-policy branch of `replaceConfig`.
3. **Phase: RADIUS** -- read the handler from verify to the acceptance subscriber; write the RADIUS tests and `.ci`; an equal apply returns after clearing the undo state and before `replaceConfig`.
4. **Phase: Audit** -- resolve the root constants, read each `not read` row to its deciding symbol, fill the verdict, and fix what tears down (AC-11).
5. **Phase: Healthcheck** -- only after `## Open design question` is settled in this spec: write the AC-12 tests (red: the second peer receives nothing), then the chosen candidate.
6. **Phase: Pages** -- the documentation rows above, each in the phase whose code makes it true.

Each phase hands the main thread its owed commands: the scoped package test (`-tags ze_bgp` for RPKI), `./le go lint run scope "<pkg>"`, and the named `.ci`.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `announced-state-never-replayed.md` | 2026-12-21 | bgp-healthcheck `runProbe` sends nothing for a group a reload adds to a second peer (AC-12) |

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-07 |
| Checked at | `66c0849ac7` |
| Verdict | REWORK |
| Evidence | `startWorker` (`internal/plugins/ntp/register.go`) still restarts on any staged candidate: the seed defect occurs at HEAD |
| Evidence | `sdk.ConfigTx` landed in `4843ed8c3f` (2026-10-14) and answers the skeleton's open question, per-handler compare or a shared last-applied comparison: 29 packages use it |
| Evidence | The skeleton's line references and its `filterDiffs` name are gone; delivery is now `reloadConfigSections` and `Participant.FilterDiffs` |
| Evidence | The audit found two more instances, RPKI and subscriber RADIUS |
| Evidence | The restart half overlaps `spec-single-owner-reload-reconcile` and its children |

The goal holds and the defect is live, so the spec is neither superseded nor
obsolete. Its design did not fit: it treated the durable shape as undecided
and the scope as unknown, while `main` now has the mechanism and the audit
names three defects. The spec was rewritten on that ground.

## Work Inherited From a Deferral Row

### From `startup-resilience.md`, 2026-07-10

Deferred by spec-startup-resilience (Known Limitations): re-apply idempotency
(osvbng's sibling theme). This spec is that work.

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path <dir>/` and `./le go lint run scope "<dir>"`
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove <spec-path>`)
