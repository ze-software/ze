# Spec: fleet-2 -- Config Templates and Group Assignment

| Field | Value |
|-------|-------|
| Status | in-progress |
| Priority | P3 |
| Subsystem | fleet |
| Release reason | Adds a capability absent from the supported release; existing supported behavior and its obligations remain required. |
| Depends | spec-fleet-1-device-registry (closed 2026-11-25; documented in `docs/architecture/fleet-config.md`, "Device registry"). Package 11 alone also needs spec-fleet-ui-2-estate-tree-and-device-tables (closed 2026-12-29; documented in `docs/architecture/fleet-interface.md` and `docs/guide/fleet-interface.md`), which creates the registration slots of the three web parts |
| Phase | 2/10 of plan/post-release/features/spec-fleet-0-umbrella.md |
| Updated | 2026-12-30 |

## Post-Compaction Recovery

**Re-read these after context compaction:**
1. This spec file (you're reading it now)
2. `ai/rules/planning.md` -- workflow rules
3. `docs/architecture/fleet-config.md` -- existing fleet config architecture, the device registry, the hash chain and the hold
4. `internal/component/managed/hub/managed.go` -- `ManagedConfigService`, `HandleConfigFetch`, `BuildConfigChanged`
5. `plan/post-release/features/spec-fleet-0-umbrella.md` -- umbrella design decisions
6. `ai/rules/config.md` -- the two permitted ways to build config content

## Task

Add config templates with variable substitution and group-based assignment. Instead of
maintaining N separate config blobs (one per managed device), operators define named
templates with variables (e.g., `{{.DeviceName}}`, `{{.Labels.site}}`). Groups map to
templates. When a device in a group does a config-fetch, the hub renders the template
with that device's variables and returns the result.

Currently each client's config is a separate opaque blob in the hub's ZeFS. Managing
100 devices means maintaining 100 individual files. This spec eliminates that duplication. It also owns the dispatcher-backed `AssignmentPart`, `DeviceConfigPart` and `TemplatePart` defined in fleet-ui-2: the UI reads the same effective configuration bytes and template usage that the hub serves.

The client receives a fully rendered config and never sees templates. The client protocol
gains one answer to a fetch: the hub has no configuration for this device now, and says why.
The device then stays connected and keeps the configuration it runs. The section "The answer
when there is no configuration" owns that answer, and fleet-5 uses it too.

One hub-side resolver answers the effective configuration of a device. Fetch, change notification, registry version, hash chain, diff base, divergence, doctor and commands all read it, so no two of them can disagree about what the hub serves.

### Key Design Decisions

| Decision | Detail |
|----------|--------|
| Templates rendered hub-side | The client receives the final configuration, in the same answers as today |
| No configuration to give | An answer and not an error. The hub sends a reason and a fixed text. The client keeps its session and its configuration, reports, uploads an edit it holds, tells its own operator, and fetches again at the next notice. A device with no direct file and no template gets the same answer, with a reason of its own |
| Placeholder syntax | `{{.DeviceName}}`, `{{.Group}}` and `{{.Labels.<key>}}`, and nothing else. AC-2 and AC-3 fix the spelling |
| Rendering | The config parser renders, not `text/template`. The parser reads the template with the hub's schema, puts each value inside the token that holds its placeholder, builds the configuration tree, and the existing serializer prints the tree. `ai/rules/config.md` permits only a parsed tree or `set` lines, and Q-10 of `plan/post-release/features/spec-netbox-0-umbrella.md` (approved as D-16) records that fleet-2 is redesigned as tree composition |
| Placeholder position | A leaf value or a list key, bare or quoted. A placeholder in the name of a statement is refused |
| Variable sources | Device name, device labels, group name. No external data sources |
| Assignment model | Group -> template mapping in YANG config. A device's group determines its template |
| Per-device override | Device can still have a direct config blob; overrides template assignment |
| Secrets in a template | A `ze:sensitive` leaf in a template holds its `$9$` form and no placeholder. A clear value is refused, because `secret.Encode` picks a random salt and the version would change at each render. A `ze:bcrypt` leaf holds its hash and no placeholder |
| Secrets on a display | One function masks the secrets inside a template source and leaves the rest of the text as written. A schema mark on the leaf selects it, never the leaf's name, so no other leaf called `source` is touched. "Every surface that prints a template" states what each surface shows |
| What a template can carry | Statements the running hub's schema knows. A device that needs a section the hub has no schema for keeps a direct configuration. A `ze:ephemeral` leaf, such as `plaintext-password`, is refused, because the serializer would drop it without a word. A nested template source is refused, because its placeholders would have two readers |
| One device that cannot be rendered | It is that device's problem alone. Every read of the whole estate still answers, and names the template, the reason and the fix for that device |
| A refused template at start | The hub starts with every other service. Only that template serves nothing, and each device that uses it has a `problem` and keeps the configuration it runs. Validate, commit and reload still refuse the whole text until it is corrected, and so does the automatic revert of a confirmed commit that corrects it. "At start" gives each case, the limit and the way out |
| Overrides from the environment or the command line | Refused for the template list and the group list. A value that holds a secret is hidden wherever Ze reports an override. "Overrides" gives the reason |
| Change propagation | A hub commit changes the desired configuration of declared clients that use the template, including offline clients. The hub notifies connected clients whose effective configuration changed. An offline client fetches it on connect. |
| Protection of a local edit | A device that edited its own configuration since the last hub baseline holds that edit on reconnect. The operator can inspect and resolve the difference through the existing adopt or revert commands. A clean device can apply its newly rendered configuration on the first fetch. See the 2026-11-19 ruling in `plan/post-release/features/spec-fleet-0-umbrella.md`. |
| Meaning of adopt | Adopt gives that one device a direct configuration holding the device's bytes. The device keeps its group, the template is unchanged, and the device stops following the template until its direct configuration is removed |

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/fleet-config.md` -- config fetch protocol, version hashing, hash chain, hold, registry
  -> Constraint: the version hash covers the rendered output, never the template source
  -> Constraint: a diff is served only when the hub can supply the base bytes the device names; otherwise the hub serves a full replay
- [ ] `ai/rules/config.md` -- config content is manipulated through a parsed tree or `set` lines only
  -> Decision: placeholders are resolved inside parser tokens, and the tree is serialized
- [ ] `docs/architecture/api/commands.md` -- the pipe rulings
  -> Decision: the device, group or template is chosen with `| limit name <name>`; subjects are singular
- [ ] `docs/features/ai-first.md` -- "Structured Diagnostics", the page the doctor registry files name
  -> Constraint: the package that owns the dependency declares the new doctor code in the shared table, so `ze show diagnostic <code>` explains it
  -> Constraint: `fix` holds only the command or config statement the operator runs, with no label
- [ ] `docs/architecture/config/environment.md` -- how an environment variable or an option overrides a configuration path
  -> Constraint: a variable that cannot override a setting gives a warning at start and is never ignored in silence
- [ ] `docs/architecture/system-architecture.md` -- the page `cmd/ze/ze_core_dispatch.go` names. It is a legacy page about separate plugin processes, and nothing in it binds this design
- [ ] `docs/architecture/appliance/remote-operations.md` -- "Live configuration upload", the page `cmd/ze/hub/config_upload.go` names
  -> Constraint: the upload is authorized for the identity the SSH connection accepted, so that identity is the account of its commit
- [ ] `docs/guide/config-editor.md` -- the surfaces that reach the editor of a running daemon: SSH, the web and the attached console
  -> Constraint: a commit from each of them reloads the daemon, so each passes its account

### Source Files
- [ ] `internal/component/managed/hub/managed.go` -- `ConfigReader`, `HandleConfigFetch`, `ExpectedChainHash`, `BuildConfigChanged`
  -> Constraint: a direct configuration that is absent must be told from one that cannot be read. `startManagedServerWithSourceAccess` in `cmd/ze/hub/managed_server.go` supplies `store.ReadFile`, whose miss is a wrapped `fs.ErrNotExist`; the resolver answers `ErrClientConfigNotFound` only when neither a direct file nor a template serves the device, and `handleRequest` turns that result into the answer without a configuration
- [ ] `internal/component/config/tokenizer.go`, `internal/component/config/parser.go` -- tokens and the parser
  -> Constraint: `{` and `}` end a bare word today, so a placeholder must be read as part of its word
- [ ] `internal/component/config/secret_text.go` -- `encodeSecretLeaf`
  -> Constraint: a leaf read as `$9$` prints the text it was read from; a clear one is encoded with a random salt

**Key insights:**
- The version is a hash of bytes, so rendering must be deterministic across renders and hub restarts
- Label values can hold quotes, braces and semicolons (any printable text up to 128 characters), so text substitution would let a label add configuration statements
- Everything that reads `client-<name>.conf` as "what the hub serves" must read the resolver

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/managed/hub/managed.go` -- `HandleConfigFetch` hands the request to `handleConfigFetchWithReason`, which calls `s.readConfig(clientName)`, hashes the bytes with `fleet.VersionHash` and answers current, diff or full
  -> Constraint: the reader interface accommodates rendering transparently
- [ ] `pkg/fleet/envelope.go` -- `ConfigFetchResponse`
  -> Constraint: the answers that carry a configuration, and the answer `current`, keep their fields. The answer without a configuration is a new status
- [ ] `internal/component/managed/client.go`, `internal/component/managed/reconnect.go` -- `runConnection` resets the backoff at login. When the first fetch fails it ends the session before it starts reports, sampling and the heartbeat, so a device whose fetch the hub refuses reconnects about once a second, uploads nothing and reports nothing
  -> Constraint: `fetchFullReplayFallback` reads an empty configuration as a failure, and `fetchAgainstBaselineWithMode` does so only for `resync: full`: any other fetch logs it at debug level and does nothing. Both must know the new answer
- [ ] `internal/component/managed/hub/managed_serve.go` -- `handleRequest` counts and audits every answer that is not `current` as served, and `recordFetch` stores it as served
  -> Constraint: the new answer needs its own branch in both
- [ ] `cmd/ze/ze_core_start.go` -- `fetchInitialConfig` fetches once, and `cmdStartManaged` exits when it gets no configuration. `cmdStart` skips an option it does not know, and `startConfigPath` then takes the next word as the configuration path
- [ ] `internal/component/cli/editor_mask.go` -- `changedSecretAtLeaf` asks only `LeafHoldsSecret`, so a compare at the template leaf itself would say nothing about a hidden change
- [ ] `internal/component/web/input_text.templ`, `internal/component/web/config_leaf_input.templ`, `internal/component/web/component_add_form_overlay.templ` -- every text setting is a one-line `input`. A browser removes the line breaks from its value, so an untouched template would come back on one line and replace the stored one. The set, form and add handlers stop at a body of 65,536 bytes, which a 64 KiB source exceeds once encoded
- [ ] `internal/plugins/crashes/readiness.go`, `internal/component/config/system/crashdump.go` -- `HarvestAtBoot` reads `system crash-dump` with the strict loader after it has collected the crash records
- [ ] `internal/component/managed/hub/managed_chain.go` -- `NewStoreBaseVersionReader` finds a diff base only among the dated versions of `client-<name>.conf`
- [ ] `internal/component/managed/hub/managed_registry_versions.go` -- the version reader beside `MarkManagedConfigChanged` uses its cache only when `store.Exists(ClientConfigKey(name))` holds
- [ ] `internal/component/managed/hub/managed_registry.go` -- fleet-1's `ManagedRegistrySnapshot` lists declared clients and their labels
- [ ] `internal/component/managed/hub/managed_apply.go` -- `ManagedListenerPlan`, `ApplyManagedListeners`
- [ ] `internal/component/managed/cmd_divergence.go`, `internal/component/managed/cmd_divergence_show.go`, `internal/component/managed/doctor.go` -- `revertHeldLocked`, `readServedConfig` and `hubVersionOf` read the client file directly
- [ ] `cmd/ze/hub/managed_server.go`, `cmd/ze/hub/main_reload.go` -- the reader is installed at start; `prepareManagedReload` runs before consumers apply and `ApplyManagedListeners` after acceptance
- [ ] `internal/component/config/loader_extract.go` -- `ExtractHubConfig` receives the parsed tree and no schema. Ten non-test callers: `cmd/ze/hub/main.go`, `cmd/ze/hub/managed_server.go`, `internal/component/bgp/config/loader_create.go`, `internal/component/config/cli/cmd_validate.go`, `internal/component/config/first_pass.go`, `internal/component/config/validate_semantic.go`, `internal/component/plugin/doctor/check_managed_listener.go`, and three checks in `internal/component/managed/doctor.go`
- [ ] `internal/component/config/mask.go` -- `RejectMaskedSecretLeaves` receives the tree and the schema that parsed it. `loadConfig`, `ze config validate`, the editor's validator and the four commit paths of the editor call it. The fourth is in `internal/component/cli/editor_delta.go`, and REST, gRPC and gNMI commit through it
  -> Constraint: `loadConfig` calls this guard at start too, and a refusal there ends the start. What the guard refuses inside a template must therefore not be asked by a load. The source check refuses the same source there, at its block
- [ ] `internal/component/config/yang_schema.go`, `internal/component/config/loader.go` -- `YANGSchema` answers the one schema of the process, joined with the modules of external plugins. `parseTreeWithYANG` in `loader.go` parses with that schema when the caller names none
- [ ] `internal/component/config/service_blocks.go`, `internal/component/config/tree_validators_located.go` -- a registered validator can name the block it refuses. A strict load refuses the text; a start load leaves that block out, or keeps it as a closed block when its owner registered it with `RegisterClosedBlock`
  -> Constraint: `internal/component/managed/register.go` registers `bus/hub/server[*]` as a service block, so a client that names a missing group would today take its whole server block down at start
- [ ] `cmd/ze/hub/main.go`, `cmd/ze/hub/service_not_started.go` -- a start reports each block left out under `doctor-service-not-started`. An error of `ExtractHubConfig` ends the start of that configuration
  -> Constraint: `ExtractHubConfig` must return no error for a template, a group or a group reference
- [ ] `internal/component/config/config_path_override.go`, `internal/core/env/cli_layer.go`, `cmd/ze/ze_core_dispatch.go` -- an environment variable or an option can replace a whole list. `isSecretSchemaNode` answers false for a list, and the log line, the findings and the option refusals then print the value
  -> Constraint: at boot `ApplyConfigPathOverrides` runs after the validators and after `ExtractHubConfig`; in a reload it runs inside the load
- [ ] `internal/component/support/sanitize.go`, `internal/component/support/support.go` -- `sanitizeConfig` masks 14 fixed leaf names over a map and asks no schema, so a secret inside a template source would be written to the bundle in its reversible form
- [ ] `internal/component/config/cli/cmd_dump.go`, `internal/component/config/cli/running_rpc.go`, `internal/component/config/infra/diff.go` -- the dump masks by `SensitiveKeys`; `show config running` and the diff mask by `SecretKeys`. Both sets are leaf names
  -> Constraint: a name set cannot hold `source`: the interface module has an unrelated leaf of that name
- [ ] `internal/component/managed/hub/managed_registry_versions.go` -- `registrySnapshot` returns the error of one device in place of the answer for every device

**Behavior to preserve:**
- Devices with direct config blobs (no template) work exactly as today: same bytes, same version
- The config-fetch answers that carry a configuration, and the answer `current`, unchanged
- Version hash semantics unchanged (hash of what client receives)
- The hash chain, the full-replay fallback, the hold, adopt and revert unchanged

**Behavior to change:**
- Fetch and change notification read the same effective configuration. A direct blob takes precedence even for a group member.
- When the direct blob is absent, render the group's assigned template with this device's variables.
- Template or group config change triggers config-changed for affected devices
- YANG schema extended with template and group-to-template mapping
- A template device gets a diff when the hub still holds the previous catalogue, and the existing full replay otherwise
- A device whose template cannot be rendered, and a device with no direct file and no template, get an answer with the reason, on a session that stays open. Today the second one gets an error and connects again about once a second
- The client's backoff resets when a session's first fetch is answered, no longer at login
- A first start that gets that answer waits in the session instead of exiting

## Existing Mechanisms

| Mechanism | Source | Use in this design |
|-----------|--------|--------------------|
| Desired configuration reader | `internal/component/managed/hub/managed.go`, `ConfigReader`, `HandleConfigFetch`, `BuildConfigChanged`, `ExpectedChainHash` | All three hash the bytes one reader supplies. The resolver is that reader. |
| Config tokenizer and parser | `internal/component/config/tokenizer.go`, `tokenizer.scanToken`; `internal/component/config/parser.go`, `Parser`; `internal/component/config/parser_record.go`, `Parser.KeepRefusedValues` | Add a placeholder option to the tokenizer and parser. No second parser. `KeepRefusedValues` still refuses a list key, so the placeholder option covers list keys itself. |
| Serializer | `internal/component/config/serialize.go`, `Serialize` | Prints the rendered tree. `SerializeStamped` is not used: its stamp names the hub's release and would change every version at a hub upgrade. |
| Secret text | `internal/component/config/secret_text.go`, `encodeSecretLeaf`; `internal/component/config/cli/cmd_secret.go` (`ze secret encode`) | A `$9$` value keeps its text through parse and print. The refusal of a clear secret names `ze secret encode`. |
| Display mask | `internal/component/config/mask.go`, `maskWalk`, `MaskSecrets`, `MaskSecretsInPlace`, `MaskBcrypt`, `SecretDataPlaceholder` | The walk also calls the template mask on a leaf the schema marks `ze:config-template`. `LeafHoldsSecret` does not change. |
| Mask by path, refusals and command echo | `internal/component/config/mask.go`, `DisplayValueAtPath`, `DisplayMessageAtPath`, `DisplayCommandWithSchema`, `maskStatedSecrets`; `internal/component/config/leaf_value.go`, `leafSubject` | A value echoed at a path gets the template mask. A refusal and a command line hide the source whole. |
| Mask by leaf name | `internal/component/config/schema.go`, `SensitiveKeys`; `internal/component/config/mask.go`, `SecretKeys` | Both sets stay as they are. A template source is found through the schema before or beside the name pass. |
| Commit guard | `internal/component/config/mask.go`, `RejectMaskedSecretLeaves`, and its callers | A second function beside it refuses a source that holds a display placeholder in a secret leaf. The editor's validator, its commits and `ze config validate` call both. Every load and `RecoverableTree` call the first one only, as today. |
| Validators that name the refused block | `internal/component/config/tree_validators_located.go`, `RegisterLocatedTreeValidator`; `internal/component/config/validate_sections.go`, `ValidateCustomSections` | The source check and the model check are two located validators. Every entry point that validates a configuration runs them already. |
| Start without a refused block | `internal/component/config/service_blocks.go`, `RegisterClosedBlock`, `excludeInvalidServiceBlocks`; `cmd/ze/hub/service_not_started.go`, `excludedBlockReport`, `checkServicesNotStarted`, `clearKeptServicesNotStarted` | A template, a group, the template reference of a group and the group reference of a client are registered as closed blocks. The report, the doctor code and the clearing by an accepted reload are the existing ones. |
| Overrides of a configuration path | `internal/component/config/config_path_override.go`, `isOverridableSchemaNode`, `isSecretSchemaNode`, `recordAndLogConfigOverride`, `LookupCLIConfigFlag`, `resolveSchemaSuffix`; `cmd/ze/ze_core_dispatch.go`, `applyDerivedCLIArg`, `unknownRootWord`, `lookupCLIEnvOrConfigFlag`; `cmd/ze/ze_core_start.go`, `cmdStart`, `startConfigPath`; `cmd/ze/ze_core_start_drop.go`, `shouldDeferCrashlogForRootStart`; `internal/core/env/cli_layer.go`, `SetCLI` | The existing `doctor-env-non-overridable` finding covers the two lists and everything below them. The option lookup answers a refusal for them, which it cannot do today, and its three callers handle that answer. The question "is this secret" also looks inside a list. |
| Changed secret report | `internal/component/config/mask.go`, `ChangedSecretPaths`; `internal/component/cli/editor_mask.go`, `changedSecretsBetween`, `changedSecretAtLeaf` | Two sources that differ only in a hidden secret are reported as a changed secret, as a secret leaf is. |
| Stored form of a secret for gNMI | `internal/component/config/secret_text.go`, `EncodeSecrets`, `SecretValueAtPath` | A source keeps its `$9$` text there, as every sensitive leaf does on gNMI. A clear secret or a hash inside it is hidden, also when `encodeSecrets` finds nothing to encode and returns early. The printers `Serialize`, `SerializeSet` and `SerializeSetWithMeta`, which call `EncodeSecrets` today, move to the step without the template mask. |
| Revert of a confirmed commit | `internal/component/config/confirm/store.go`, `StagedReloadRevert`; `cmd/ze/hub/confirm_window.go`, `confirmRevert`, `restoreConfirmOnStart` | Not changed. "A confirmed commit that corrects it" states its limit, which item 7 of `plan/release/fixes/spec-daemon-runtime-one-off-defects-4-hub-runtime.md` owns. |
| Configuration dump and its daemon route | `internal/component/config/cli/cmd_dump.go`, `resolveDumpBytes`; `internal/component/config/cli/inspect_route.go`, `daemonDump` | The dump masks sources on its tree clone in the mode asked. The route prints the document the daemon already masked. |
| Running configuration and diff | `internal/component/config/cli/running_rpc.go`, `runningConfigView`; `internal/component/config/infra/diff.go`, `maskDiffSecrets` | A source is found by its path in the schema, and the name pass still runs. |
| Support bundle | `internal/component/support/support.go`, `collectConfig`; `internal/component/support/sanitize.go`, `sanitizeConfig` | `MaskSecrets` with the process schema runs first, then the existing name pass, so nothing masked today is lost. |
| Web forms | `internal/component/web/secret.go`, `internal/component/web/editor.go`, `internal/component/web/handler_config_form.go`, `internal/component/web/handler_config_entry.go` | A form that returns the masked source unchanged leaves the stored one alone, as it does for a masked secret. |
| Web field for one setting | `internal/component/web/field_input.go`, `fieldInputs`; `internal/component/web/fragment.go`, `buildFieldMeta`; `internal/component/web/handler_config_leaf.go`, `leafInputType` | A marked leaf selects a multi-line field through the same registry. `internal/component/web/page_backup_workspace.templ` is the precedent for such a field. |
| Fetch answer | `pkg/fleet/envelope.go`, `ConfigFetchResponse`; `internal/component/managed/hub/managed_serve.go`, `handleRequest`; `internal/component/managed/hub/managed_registry.go`, `recordFetch`, `ManagedDeviceRecord` | One more status, one more recorded result, and the last reason in the stored device record. |
| Client session | `internal/component/managed/client.go`, `RunManagedClient`, `runConnection`, `fetchAgainstBaselineWithMode`, `fetchFullReplayFallback`, `uploadHeld`; `internal/component/managed/reconnect.go`, `newBackoff` | The session goes on after the new answer. The reset moves behind the first answered fetch. |
| Client report to its own operator | `internal/component/managed/handler.go`, `ValidateRawConfig`, `clearConfigRefused`; `internal/component/managed/register_doctor_codes.go` | One more warning, raised and cleared in the same way. |
| First start of a device | `cmd/ze/ze_core_start.go`, `cmdStartManaged`, `fetchInitialConfig`, `keepHubRoot` | The one session it opens today stays open while the hub has nothing for it. |
| Change delivery | `internal/component/managed/hub/managed_serve.go`, `NotifyConfigChanged`, `takePending`, `pushConfigChanged` | Schedule an existing push for each connected client whose effective configuration changed. Reconnection already fetches the current desired bytes. |
| Direct file writes | `internal/component/managed/hub/managed_serve.go`, `observeClientConfigWrite`, `ClientConfigKey` | A write of a direct file already invalidates and notifies that client. The behavior stays; the version it announces comes from the resolver. |
| Declared clients and labels | `internal/component/managed/hub/managed_registry.go`, `ManagedRegistrySnapshot`; `internal/component/config/loader_extract.go`, `readManagedClientLabels` | Labels come from the same promoted configuration as the templates. The label agreement check across server blocks is extended to the group. |
| Hash chain and diff | `internal/component/managed/hub/managed_chain.go`, `NewStoreBaseVersionReader`; `pkg/fleet`, `FoldFull`, `FoldDiff`, `ComputeDiff` | The chain folds bytes and needs no change. The base reader also asks the resolver. |
| Local edit protection | `internal/component/managed/client.go`, `holdFetched` | The device keeps a local change when offered a rendered configuration just as it does for a direct blob. |
| Model extraction and promotion | `internal/component/config/loader_extract.go`, `ExtractHubConfig` and `extractHubServerConfig`; `cmd/ze/hub/managed_server.go`, `prepareManagedReload`; `internal/component/managed/hub/managed_apply.go`, `PrepareManagedListenersWithHistoryAlarmsAndAudit` and `ApplyManagedListeners` | The plan also carries an immutable catalogue. A rejected candidate sends no notification and leaves the previous catalogue active. |
| Divergence inspection, revert and adopt | `internal/component/managed/cmd_divergence_show.go`, `readServedConfig`; `internal/component/managed/cmd_divergence.go`, `revertHeldLocked` and `adoptHeldLocked` | Compare the held blob with the resolved effective bytes. A revert pins the checked version. Adopt writes a direct override only for that device. Keep candidate, freeze, held-hash and authorization checks. |
| Cached desired version | `internal/component/managed/hub/managed_registry_versions.go`, `MarkManagedConfigChanged` and the version reader beside it | Invalidate affected client generations with the new catalogue. The cache condition covers a device with no direct file, and the cache also keeps why a device has no version. |
| Registry reads of the estate | `internal/component/managed/hub/managed_registry_versions.go`, `registrySnapshot`, `registryDevice`; `internal/component/managed/cmd_devices.go`, `rowForDevice`, `deviceConfigState` | A render failure becomes a `problem` on that device. A storage failure still refuses the read, as today. |
| Held row that cannot be read | `internal/component/managed/cmd_divergence_show.go`, `unservedDivergenceRow`, `readDivergenceDetail` | The list keeps its `unreadable` cell and the detail its `diff-unavailable` field; both now also carry a render failure. |
| Notice that cannot be built | `internal/component/managed/hub/managed_serve.go`, `pushConfigChanged`, `notifyDropped` | Unchanged: the failure of one client is recorded for that client, and the workers go on with the others. |
| Doctor | `internal/component/managed/doctor.go`, `hubVersionOf`; `internal/component/managed/hub/doctor_codes.go` | `hubVersionOf` reads the resolver. One new code reports each device whose template does not render. |
| Audit trail | `internal/component/managed/hub/audit.go`, `ManagedAuditStore`, `ValidFleetAuditEventType`, `auditEntryAuthorized` | The store accepts further producers. A published template change adds one entry, and the push and the fetch of a device served from a template name the same template and text ("Who changed what a device was sent"). An entry that names no device is shown only to a caller who may see every device. |
| Account of a commit | `internal/core/sourceaccess/commit_guard.go`, `CommitOrigin`, `RemoteCommitOrigin`, `WithCommitOrigin` and `CommitOriginFromContext` | It reaches the reload with the surface and the addresses of the commit, and holds no account today. This spec extends it with the authenticated account. A second carrier beside it could disagree with it about who commits. |
| Device visibility | `internal/component/managed/hub/fleet_visibility.go`, `ResolveFleetDeviceScope`, `FleetDeviceScope.AllowsDevice` | Every row, count and single answer is filtered through it. No new authorization check. |
| Command declaration | `internal/component/managed/register.go`, `internal/component/managed/limit_keys.go`, `internal/component/managed/yang/ze-managed-cmd.yang` | The new reads register as the existing fleet commands do: `RegisterRPCs`, a `limit` pipe filter with a `name` key of kind `ValueKindName`, and a default selector. |
| Target permission for raw bytes | `internal/component/cli/config_permission.go`; `internal/component/plugin/dispatch/handler.go`, `RPCRegistration.NotReadOnly` | The raw-text command requires edit authorization for itself and the `config set` permission for the named client file. |
| One composition point | `plan/post-release/features/spec-netbox-0-umbrella.md`, R-9 and "Served-config provider" (not built) | There is one served-config provider slot, and this spec registers nothing in it. When NetBox is built, the function installed as `ReadConfig` in `cmd/ze/hub/managed_server.go` asks the provider first, and the resolver of this spec answers when the provider declines the device or none is registered. |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "A command is declared once and reaches every interface." | agrees | The managed component declares each read once. The web parts dispatch the same commands. |
| `docs/architecture/fleet-config.md` | Config Storage (Hub Side) | the // Design: page of internal/component/managed/hub/managed.go | "The hub may write the configuration of a declared client at any time, and a client that is away fetches it when it connects." | agrees | An offline template device fetches its new rendered bytes when it connects. |
| `docs/architecture/api/commands.md` | Transport Request Metadata | anchored to internal/component/managed/register.go | "Caller identity is injected only by trusted transport wiring." | agrees | Visibility is resolved from the command context. A device name in a pipe selects data and proves nothing about the caller. |
| `docs/architecture/cli/error-surface.md` | The operator error | anchored to internal/component/plugin/types.go | "A refusal an operator reads is an `opererr.Error`" | agrees | Catalogue refusals and render failures name the problem, the reason and the fix, and never quote a secret or the rendered text. |
| `docs/architecture/config/transaction-protocol.md` | 1. Design Principles | anchored to internal/component/plugin/types.go | "The hub promotes a candidate after runtime reload succeeds." | agrees | The catalogue is prepared with the listener plan and published only when the reload is accepted. |
| `docs/architecture/fleet-interface.md` | A source answers facts, the package derives | the page of the web parts this spec implements | "A source answers facts only" | agrees | The three parts map command answers to typed rows and derive nothing. |
| `ai/rules/repo-maintenance.md` | Directives | the // Design: page of internal/component/managed/register.go | "Update canonical discovery sources in the same change" | agrees | Each package updates the pages it makes wrong, and package 10 updates the feature entry; each new file carries its `// Design:` header. |
| `docs/architecture/doctor-and-health-checks.md` | The runtime phase: checks only the daemon runs | anchored to internal/component/managed/doctor.go | "through the same `diagnostic.RegisterDoctorCheck` every other check uses" | agrees | The existing managed check, registered that way, reports the new code. It reads the stored configuration, so it needs no runtime phase. |
| `docs/features/ai-first.md` | Structured Diagnostics | the // Design: page of internal/core/diagnostic/doctor_registry.go | "operator runs to clear the problem, held alone with no label of its own" | agrees | The managed hub package declares the new code in the shared table, and the finding's `fix` holds only the statement the operator runs. |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Decisions | anchored to internal/component/config/mask.go | "Masking happens on a display CLONE, never in the shared serializers." | agrees | The template source is masked in `maskWalk` on the clone. `Serialize`, which prints rendered bytes, never masks. |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Decisions | anchored to internal/component/config/mask.go | "Map-shaped data is masked by leaf NAME." | agrees | The name sets and their passes stay. The reason for names is that a flattened BGP path addresses no schema node. A template source is under `bus hub`, which nothing flattens, so it is masked on the tree or by its path. Package 3 adds that sentence to the page. |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Decisions | anchored to internal/component/config/mask.go | "What a command echoes back is masked by PATH." | agrees | `DisplayValueAtPath` answers the masked source at a marked path. `DisplayMessageAtPath` hides it whole. |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Decisions | anchored to internal/component/config/mask.go | "The path mask fails CLOSED." | agrees | A nil schema or an unknown path answers the placeholder as today. A source the mask cannot read is hidden whole. |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Decisions | anchored to internal/component/config/mask.go | "The commit guard fails closed." | agrees | A function beside `RejectMaskedSecretLeaves` refuses a source that holds either placeholder in a secret leaf, wherever an edit is accepted. At a reload and at start the source check refuses the same source, because a placeholder is neither `$9$` text nor a hash. No path stores a placeholder as a secret. |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Decisions | anchored to internal/component/config/mask.go | "so a misspelled verb (`sett`) leaves a secret after a" | agrees | A misspelled line that carries a template source leaves its secrets in the record in the same way. This design neither widens nor closes that recorded limit, and says so under "Records of a typed line". |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Traps this code exists to avoid | anchored to internal/component/config/mask.go | "Masking must be line-preserving." | agrees | The template mask replaces values only and keeps every line of the source. |
| `docs/architecture/resolve.md` | Design decisions | Decision of 2026-12-14 | "Ze itself never reads or uses `resolv.conf` at runtime on any platform" | agrees | Name resolution is not touched. |
| `docs/architecture/resolve.md` | Design decisions | Decision of 2026-12-24 | "Ze CLI commands obtain their DNS servers from the local Ze configuration" | agrees | Name resolution is not touched. |
| `docs/architecture/resolve.md` | Design decisions | Decision of 2026-12-24 | "D1 is a standard ze.conf." | agrees | Name resolution is not touched. |
| `docs/architecture/storage-backends.md` | Design decisions | Decision of 2026-12-01 | "Configuration restore uses the active saved filter records in an existing backup." | agrees | Restore is not touched. |
| `docs/architecture/storage-backends.md` | Design decisions | Decision of 2026-12-01 | "refuse a managed restore that requires saved filter inputs before staging" | agrees | Managed delivery still carries only configuration text, and that refusal stays. |
| `docs/architecture/storage-backends.md` | Design decisions | Decision of 2026-12-01 | "Keep the BGP graceful-restart marker beside the database" | agrees | The marker is not touched. |
| `docs/architecture/cli/command-completion.md` | Design decisions | Decision of 2026-12-10 | "completes its value from that declaration" | agrees | The `name` keys use the existing name kind, which enumerates nothing, so Tab never offers a device the caller may not see. |
| `docs/architecture/address-group-owner.md` | Design decisions | Decision of 2026-12-11 | "Replace `firewall domain-group` with an address group" | agrees | Address groups are not touched. A fleet group names devices. |
| `docs/architecture/address-group-owner.md` | Design decisions | Decision of 2026-12-14 | "Move the bounded change log for sourced address groups" | agrees | Address-group history is not touched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Decision of 2026-11-23 | "Every engine operation names the message it carries or `none` with a reason" | agrees | No plugin engine operation is added. The managed channel, which is not the plugin channel, keeps its messages, and one of its answers gains a status. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No plugin event queue is touched. The managed notice stays a coalesced per-device push. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Decision of 2026-11-28 | "a plugin that only an optional dependency edge loads" | agrees | No plugin dependency or start policy changes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Decision of 2026-12-06 | "mints one internal, non-wire boolean grant" | agrees | No process grant is added or read. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops" | agrees | A device, group or template is chosen with `\| limit name <name>`, never by a word in the path. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-11-30 | "it never changes what the command does" | agrees | Pipes narrow and present the answers. An assignment changes only through a configuration commit. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | The graceful-restart marker is not touched. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-06 | "a list holding a single object renders vertically as key-value rows" | agrees | The answers are rows and use the generic text and table renderers unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-08 | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | No BGP command changes. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-06 | "no `request interface` command (`migrate`, `up`, `down`, `mtu`, `mac`) exists" | agrees | No interface command is added. Assignment is declarative configuration too. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-08 | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | The shell interface commands are not touched. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-07 | "Each operational subject owns one rich, logically nested data tree." | agrees | Templates and groups are configured objects of their own. The assignment is the hub's decision for a device, including one that never reported, and stands beside `show fleet device` as `show fleet divergence` and `show fleet alarm` do. No view of one subject is split off. `show fleet device config` sits beside the existing `inventory` and `health` children. It is a command of its own because its text needs edit authorization, which a registration declares for a whole command and not for a branch of an answer. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-07 | "Server-side indexed narrowing uses `\| limit <key> <value>`" | agrees | `\| limit name` narrows in the daemon. Other filtering uses the generic pipes. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-07 | "fits the terminal horizontally" | agrees | The generic renderer lays out the rows. No private layout is added. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-08 | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze" | agrees | Templates, groups and assignments answer lists of rows with a `name` field. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-11-24 | "field names across all five `show bgp` peer-row commands" | agrees | No BGP peer row changes. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-17 | "Uniform route payload shape and pipe lookup" | agrees | No route row is produced. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-09 | "declares one default selector: one of its `\| limit` keys" | agrees | Each new command declares `name` as its default selector, so `show fleet template edge-default` works. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-09 | "names a view that command registers" | agrees | The new commands register no view. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-09 | "A word left over after a command's declared grammar" | agrees | A second word after a selector gets the dispatcher's ordinary refusal. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-10 | "declares, for each of its `\| limit` keys, the type of the key's value" | agrees | Every `name` key declares its kind in the pipe filter that registers it. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-10 | "the address-family registry lookup with no shorthand expansion" | agrees | No address-family key is declared. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-13 | "Ze owes no backward compatibility to its own earlier command spellings" | agrees | The plural spellings of the first draft of this spec were never built and get the ordinary unknown-word refusal. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-10 | "A command may not register a view" | agrees | `config` is registered as a child of `show fleet device` and no view of that name exists there. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-11 | "A configured object whose name is the word of a child command" | agrees | A device named `config` is reached with `show fleet device \| limit name config`, as one named `health` is today. The warning derives from the registry and covers the new child. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-12 | "The one word typed after `show bgp rib` is an IP form" | agrees | `show bgp rib` is not touched. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-12 | "`\| limit` is pre-processing" | agrees | The daemon narrows to one device before it renders, so a query for one device renders one configuration. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-14 | "singular as every command is" | agrees | The subjects are `show fleet template`, `show fleet group` and `show fleet assignment`. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-14 | "answers the peer rows themselves, a list, not the overview record" | agrees | The three list commands answer the rows themselves. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-14 | "answers the BGP summary as the summary command of the other NOSes does" | agrees | The BGP summary is not touched. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-14 | "damped always 0 because Ze does no route flap damping" | agrees | The BGP state cell is not touched. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-15 | "A transition row of `show bgp peer \| history` names the configured peer in `name`" | agrees | BGP history is not touched. The fleet rows also use `name` for the object they list. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-17 | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | Fields are `name`, `template`, `group`, `groups`, `devices`, `source`, `version`, `last-change`, `actor`, `problem` and `text`. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-19 | "When you have a list of peers you index them by peer name" | agrees | Fleet lists are indexed by `name` as well. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-19 | "we also want to be able to filter per the destination ip (ip)" | agrees | The BGP peer keys are not touched. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-19 | "selects peers in remote AS 65001" | agrees | The BGP peer keys are not touched. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-19 | "`name` selects a configured name only" | agrees | The fleet `name` key also takes a configured name and nothing else. |
| `docs/architecture/api/commands.md` | Design decisions | Decision of 2026-12-21 | "A named commit holds announcements through its own action" | agrees | BGP named commits are not touched. |
| `docs/architecture/hub-architecture.md` | Design decisions | Decision of 2026-12-13 | "Start interfaces first, then configured SSH independently of BGP" | agrees | The catalogue is prepared with the managed listener, whose place in the start order stays. |
| `docs/architecture/hub-architecture.md` | Design decisions | Decision of 2026-12-13 | "Start eligible routing protocols in ascending order" | agrees | Protocol order is not touched. |
| `docs/architecture/hub-architecture.md` | Design decisions | Decision of 2026-12-13 | "Start configured SSH without waiting for VPP firewall programming." | agrees | SSH start is not touched. |
| `docs/architecture/hub-architecture.md` | Design decisions | Decision of 2026-12-13 | "Stagger eligible routing protocol starts by one second" | agrees | Protocol starts are not touched. |
| `docs/architecture/hub-architecture.md` | Design decisions | Decision of 2026-12-14 | "govern configuration apply order on boot, recovery and live commits" | agrees | The catalogue is published where `ApplyManagedListeners` runs today, after acceptance. The order of interfaces, SSH and routing stays. |
| `docs/architecture/hub-architecture.md` | Design decisions | Decision of 2026-12-14 | "Order BGP in the routing configuration apply sequence" | agrees | BGP order is not touched. |
| `docs/architecture/fleet-alarms.md` | Design decisions | Decision of 2026-11-25 | "After the configured offline grace period from declaration" | agrees | A group or template changes neither the declaration time nor the offline timer of a device. |
| `docs/architecture/fleet-interface.md` | Design decisions | Decision of 2026-11-25 | "A missing relay grant stays visible while the device is offline." | agrees | Alarm defaults and causes are not touched. |
| `docs/architecture/fleet-interface.md` | Design decisions | Decision of 2026-11-25 | "End the old occurrence. Show a new alarm only if fresh samples qualify." | agrees | Resource alarms are not touched. A device that waits stays connected and sends its samples. |
| `docs/architecture/fleet-interface.md` | Design decisions | Decision of 2026-11-25 | "When a critical alarm becomes visible again after its cause clears" | agrees | Alarm toasts are not touched. |
| `docs/architecture/fleet-interface.md` | Design decisions | Decision of 2026-11-25 | "Leave unstarted devices on their prior version" | agrees | This spec builds no rollout. fleet-5 decides which version is released, at the point named in "Resolver and catalogue". |
| `docs/architecture/fleet-interface.md` | Design decisions | Decision of 2026-11-25 | "Add the device Alarms tab" | agrees | The Alarms tab is not touched. |
| `docs/architecture/fleet-interface.md` | Design decisions | Decision of 2026-12-07 | "Do not build the fleet interface in ze by default" | agrees | The three web parts are built under the existing opt-in fleet web tags only. |
| `docs/architecture/fleet-config.md` | Design decisions | Decision of 2026-11-23 | "Keep the certificate in the configuration." | agrees | The catalogue joins the same reload plan. The certificate swap, the socket and open sessions are unchanged. |
| `docs/architecture/fleet-config.md` | Design decisions | Decision of 2026-11-25 | "Allow first provisioning and later edits from the device’s web Config tab" | agrees | A first commit from the Config tab creates the device's direct configuration, which then takes precedence over its template. |
| `docs/architecture/config/syntax.md` | Design decisions | Decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only." | agrees | Rendered bytes use the file form of `Serialize`, never the screen form. |
| `docs/architecture/config/syntax.md` | Design decisions | Decision of 2026-12-04 | "A list the printer groups into one multi-entry block" | agrees | Rendered bytes keep the block, as every saved form does. |
| `docs/architecture/config/syntax.md` | Design decisions | Decision of 2026-12-05 | "A validation hint whose line is the line that opens a context" | agrees | Editor hints are not touched. |
| `docs/architecture/config/syntax.md` | Design decisions | Decision of 2026-12-05 | "A deactivated list entry never shares its key with another entry of the same list." | agrees | The parser applies this check to rendered keys too, so a value that produces such a pair fails that device's render. |
| `docs/architecture/config/syntax.md` | Design decisions | Decision of 2026-12-08 | "`ze config edit -f` refuses a config name the folder's store holds" | agrees | The editor's file rules are not touched. |
| `docs/architecture/config/syntax.md` | Design decisions | Decision of 2026-12-18 | "holds `password` alone" | agrees | The BGP password model is not touched. A template writes it in `$9$` form like any secret. |
| `docs/architecture/config/syntax.md` | Design decisions | Decision of 2026-12-23 | "We should never allow a single peer within a peer group" | agrees | BGP validation is not touched. The device still applies it to the rendered configuration. |
| `docs/architecture/config/syntax.md` | Design decisions | Decision of 2026-12-25 | "leaves down only the peers that route reaches" | agrees | Watchdog routes are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-11-23 | "it keeps the line intact and places an inline" | agrees | Implied annotations are not touched, and rendered bytes carry none. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path." | agrees | No bus participant is added. The `bus hub` block holds the hub's own settings. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-11-23 | "replaces the destinations its messages have by registration" | agrees | Bus routing is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-11-23 | "list limits who may address a participant" | agrees | Bus routing is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-11-23 | "A send and a receive allow-list of message names" | agrees | Bus allow-lists are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-11-23 | "compile into one filter per participant" | agrees | Bus filters are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-11-23 | "The bus does not arbitrate between participants" | agrees | No bus role is added. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote" | agrees | The bus display is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | Listener rules are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-12-22 | "give no access to a caller that did not log in" | agrees | The new reads are ordinary commands behind the same login on every API. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-12-04 | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | Route distribution is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-12-08 | "An origin NLRI that carries an explicit `path-information`" | agrees | Route distribution is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-12-08 | "The dissemination role graph is compiled once per input generation" | agrees | The role graph is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | Decision of 2026-12-14 | "An API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | Templates and groups are ordinary configuration, committed as a delta by any session. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-01 | "store the hash of the yang we pre-compiled" | agrees | The edited modules go through the existing generator, which owns the hash. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build." | agrees | Only the YANG source is edited by hand. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-02 | "follow shell key conventions" | agrees | Editor keys are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-10-12 | "The client module MUST NOT define X's settings itself." | agrees | Templates and groups are the hub's own settings. They sit in `ze-plugin-conf.yang` beside the client list, history, alarms and audit of the same always-built hub. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-11-24 | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | BFD settings are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-11-24 | "Standardize all BFD clients on the BGP form" | agrees | BFD settings are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-08 | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | Session adoption is not touched. It is a different act from adopting a device's held configuration. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-08 | "The adoption offer is by identity (account and origin)." | agrees | Session adoption is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-08 | "Adopting requires the `config set` permission" | agrees | Session adoption is not touched. The raw-text read uses the same `config set` permission for its client file. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-08 | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | Session adoption is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-09 | "The config editor's session verbs are verb first" | agrees | Editor session verbs are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-11 | "The allow and deny source lists of a service are checked by the service itself" | agrees | The managed listener keeps its source checks. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-11 | "WireGuard, whose socket the kernel holds" | agrees | WireGuard is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-11 | "is Ze's one named list of addresses and prefixes" | agrees | A fleet group names a set of devices and holds no address, so it is not an address list. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-11 | "rule that names an empty address group is refused at commit" | agrees | Address groups are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-11 | "we shoud have an special keyword for the list meaning" | agrees | Address lists are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-11 | "whose own address list is the literal `[ none ]`" | agrees | Address lists are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-11 | "it must be accepted" | agrees | Address lists are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "Every named definition a config references by `@name` lives under `policy`" | agrees | A client names its group by a plain leaf under `bus hub`, not by `@name`. It is not a traffic definition. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "can you use cidr for address and dns for hostname" | agrees | Address groups are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "A list may name a defined empty group alongside other members." | agrees | Address groups are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "`mac-group` with `mac` under `policy`" | agrees | No policy group type is added. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "A nonempty group with no address of the table’s family is refused" | agrees | Address groups are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "The longest matching prefix wins across service" | agrees | Service access lists are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "Equal-length matches on both service lists deny access." | agrees | Service access lists are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "lock out the committing session requires a confirmed commit" | agrees | A template, a group or a group reference is no access rule, so no commit of one needs a confirmed commit. The row relies on the automatic rollback, and that rollback fails when the earlier text holds a block a start left out. A refused template is one more such block. Item 7 of `plan/release/fixes/spec-daemon-runtime-one-off-defects-4-hub-runtime.md` owns the repair. "A confirmed commit that corrects it" states the limit, the way out and what item 7 must do for these blocks. It also tells the operator to correct a template in a commit of its own, never with a change of hub access. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "Refuse startup if that pruning would change policy." | agrees | Start pruning is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "Investigate chained set lookups and XFRM marks" | agrees | IPsec policy is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "An address group has at most one membership source" | agrees | Address groups are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "accepts HTTP and HTTPS without a scheme warning" | agrees | Address groups are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "Use the group-level `invert yes` modifier" | agrees | Address groups are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-12 | "Empty or unavailable source data must never yield a universal match." | agrees | Address groups are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-14 | "matches every packet on an empty set" | agrees | Address groups are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-18 | "2-tuples stay separate from unary `address-group`" | agrees | Address groups are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-18 | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | Address groups are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-20 | "PIPAPO concatenated pair lowering/readback" | agrees | Address groups are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-21 | "make sure we use import if we have to define the same yang in two places" | agrees | The group reference of a client is one leaf in the one client list. No structure is written twice. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-21 | "Use `tcp-mss` for the fixed MSS" | agrees | These leaves are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-22 | "Every service that contacts a configured server states the source address" | agrees | The hub contacts no new server. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-22 | "yes when they INITITATE the connection" | agrees | The hub opens no new connection. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-22 | "Ze has no built-in server." | agrees | Rendering reads no external source. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-22 | "An IPsec peer that Ze connects to follows the source address rule" | agrees | IPsec is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-22 | "Completion lists the well-known public DNS servers" | agrees | Service completion is not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-24 | "also accepts `listener` to send from the listener's binding address" | agrees | Source addresses are not touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Decision of 2026-12-24 | "startup never cuts or prunes `policy`" | agrees | A template refused at start stays in the tree and serves nothing. Nothing under `policy` is cut, and no other part of the configuration is pruned. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Decision of 2026-11-23 | "We should allow the looking glass to be HTTP." | agrees | The looking glass is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Decision of 2026-11-23 | "The web and looking glass use the shared `listenerTLSMaterial` precedence." | agrees | The managed certificate keeps `managedCertificate`. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Decision of 2026-11-26 | "A certificate that cannot be presented never stops ze from starting." | agrees | Certificate handling is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Decision of 2026-11-30 | "the people calling it choose which to use" | agrees | The looking glass API is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | The hub does not run the rendered configuration. The device applies this check when it receives it. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-23 | "by one verdict that is the same at each" | agrees | One function checks a template source and one checks the model. Both are registered validators, so validate, commit, reload and start reach the same verdict. Only what follows differs: a start leaves out what was refused, and every other entry point refuses the text. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation" | agrees | Firewall checks are not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | Data-plane selectors are not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | BGP policy is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-12-04 | "next-hop intent exposed in two authoring forms" | agrees | BGP policy is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-23 | "are BGP engine steps compiled into `policychain.Chain`" | agrees | BGP policy is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-23 | "use standard last-write-wins folding" | agrees | BGP policy is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-12-04 | "are refused on import chains at config load" | agrees | BGP policy is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | BGP policy is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-23 | "is published through one queryable implied-filter seam" | agrees | BGP policy is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-26 | "Ze always starts." | agrees | The hub is an additional service, so nothing in a template, a group or a group reference stops Ze or the hub. Only the refused template serves nothing. An error line in the log and `ze doctor` report it with its fix, under `doctor-service-not-started`. A reload of the same text stays refused as a whole, the reload of an automatic revert included, which is the limit "A confirmed commit that corrects it" states. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-26 | "is superseded for the start: ze starts, that feature stays off" | agrees | Data-plane mismatches are not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-29 | "interface and firewall must always run." | agrees | No essential service depends on a template, so leaving one out never touches the interfaces, the firewall or the routing of the hub. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-30 | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | No plugin is added. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-30 | "ze keeps only the management plane running" | agrees | Boot failure handling is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-12-14 | "Keep existing plugin failure handling." | agrees | Plugin failure handling is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-30 | "reaches the peers without the reactor lock `r.mu`" | agrees | The BGP reactor is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-12-18 | "yes we should allow the best parallelism" | agrees | The BGP reactor is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family" | agrees | BGP start is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour" | agrees | BGP reload is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-12-04 | "I agree list of value is the right way" | agrees | Firewall terms are not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-11-28 | "rather than bypassing system-RIB arbitration" | agrees | MPLS is not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-12-09 | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | `read-only` sees the lists and is refused the raw text. `admin` sees both. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-12-11 | "A prefix-list stays the route-filter concept" | agrees | Prefix-lists are not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-12-22 | "raises the warning `doctor-bgp-router-id-shared`" | agrees | BGP sessions are not touched. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-12-23 | "not starting is not right. but changing the traffic is not right neither." | agrees | Policy routes are not touched. A policy route left out would send the router's own traffic elsewhere. A template left out changes no traffic: its devices keep the configuration they run. |
| `docs/architecture/core-design.md` | Design decisions | Decision of 2026-12-24 | "runs the last configuration that ran on this router whole" | agrees | The row keeps two cases apart. A service that fails a check after the parse is left out alone, and every refusal about a template or a group is such a check. Only a text the parser refuses runs the earlier configuration, and this design adds no such refusal. |
| `docs/architecture/web-components.md` | Design Principles | the // Design: page of internal/component/web/field_input.go | "Adding a new input type means adding one file and one line in the `fieldInputs` registry." | agrees | The multi-line field is one new `.templ` file and one line in that registry. |
| `docs/architecture/web-interface.md` | Design decisions | Decision of 2026-11-24 | "No default: refuse to start Looking Glass unless auth-mode" | agrees | The looking glass is not touched. |
| `docs/architecture/web-interface.md` | Design decisions | Decision of 2026-11-24 | "Login form + session cookie" | agrees | The looking glass is not touched. |
| `docs/architecture/web-interface.md` | Design decisions | Decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | The looking glass is not touched. |
| `docs/architecture/web-interface.md` | Design decisions | Decision of 2026-11-24 | "Enforce each authenticated user's RBAC profile" | agrees | The looking glass is not touched. The fleet parts dispatch as the logged-in user too. |
| `docs/architecture/web-interface.md` | Design decisions | Decision of 2026-11-30 | "The UI to control the router MUST be protected." | agrees | The parts add no route and no way around login. |
| `docs/architecture/web-interface.md` | Design decisions | Decision of 2026-11-30 | "bearer and token are both bad words" | agrees | No authentication mode is added. |
| `docs/architecture/web-interface.md` | Design decisions | Decision of 2026-11-30 | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | The looking glass is not touched. |
| `docs/architecture/web-interface.md` | Design decisions | Decision of 2026-11-30 | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | The looking glass is not touched. |
| `docs/architecture/aaa-tacacs.md` | Design decisions | Decision of 2026-12-22 | "is handled as Nokia SR OS handles it" | agrees | Login servers are not touched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | Decision of 2026-12-04 | "answers a route refresh the way ExaBGP does" | agrees | The bridge is not touched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | Decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection." | agrees | The bridge is not touched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | Decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | The bridge is not touched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | Decision of 2026-12-05 | "The routes of a migrated ExaBGP script skip the RIB" | agrees | The bridge is not touched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | Decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64`" | agrees | The bridge is not touched. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | Decision of 2026-12-01 | "starts each declared external program in query mode" | agrees | The template check uses `YANGSchema()`, which the load has already joined with the declared programs, so it starts no program of its own. A command on a stopped hub reads the hub configuration through the existing load, which starts declared programs in query mode as that row says. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | Decision of 2026-12-25 | "runs as one VRF-aware process serving all network instances" | agrees | Routing plugins are not touched. |
| `docs/architecture/route-selection.md` | Design decisions | Decision of 2026-11-28 | "The BGP RIB resolves next hops against directly connected networks" | agrees | The BGP RIB and its dependencies are not touched. |
| `docs/architecture/config/environment.md` | Design decisions | Decision of 2026-12-24 | "Every registered environment setting automatically exposes a matching GNU" | agrees | The order of the three layers stays, and so does the derived option of each registered setting. The template list and the group list are configuration paths and no registered setting, and neither an environment variable nor an option can replace them. The option derived from either list, or from anything below it, is recognized only to refuse it. |
| `docs/architecture/config/environment.md` | Design decisions | Decision of 2026-12-24 | "or cannot override a setting so an operator is never silently misled" | agrees | The row foresees a variable that cannot override a setting, and asks for a warning at start. A variable that names the template list or the group list gives that warning, which says where to write the setting. |
| `docs/architecture/config/environment.md` | Design decisions | Decision of 2026-12-24 | "Ze logs that at informational (`INFO`) level, never as a warning" | agrees | The line stays at that level and still names the path and both layers. Only a value that can hold a secret is hidden in it. |
| `docs/architecture/config/environment.md` | Design decisions | Decision of 2026-12-24 | "selects which configuration file Ze uses by default" | agrees | The choice of the configuration file is not touched. |
| `docs/architecture/config/environment.md` | Design decisions | Decision of 2026-12-24 | "Syslog accepts hostnames as well as addresses" | agrees | Syslog and the log buffer are not touched. |
| `docs/architecture/config/environment.md` | Design decisions | Decision of 2026-12-24 | "organized by output type (`stderr`, `stdout`, `kmsg`, `syslog`)" | agrees | The logging configuration is not touched. |
| `docs/architecture/config/environment.md` | Design decisions | Decision of 2026-12-24 | "supports multiple syslog hosts" | agrees | The logging configuration is not touched. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | Decision of 2026-12-08 | "The token-position rule for operational commands stays unchanged." | agrees | The new reads take a device, group or template through `limit name`, and no BGP command changes. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | Decision of 2026-12-01 | "link-state exporter configuration paths are `bgp epe` and `bgp ls-export`" | agrees | No BGP configuration path changes. |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | Decision of 2026-12-19 | "`ze_exabgp` is a dependent gate of `ze_bgp`" | agrees | No gate changes, and no ExaBGP package is touched. |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | Decision of 2026-12-21 | "Every shipped optional feature is default-on and compile-out-able" | agrees | Templates are settings of the hub, which every build holds, and no optional feature is added. The three web parts are built under the existing fleet web tags. |

## Data Flow (MANDATORY)

### Entry Point
- Operator configures `bus { hub { template edge-default { source "...config with {{.DeviceName}}..."; } } }`
- Operator configures `bus { hub { group region-west { template edge-default; } } }`
- Operator adds `group region-west` to a `bus hub server <listener> client <name>` entry
- Device in group region-west sends config-fetch

### Transformation Path
1. Device sends config-fetch with its current version hash.
2. The resolver reads the device's direct configuration. When it exists, its bytes are the answer. A storage failure other than absence is returned as an error and never falls through to the template.
3. When the direct configuration is absent, the resolver looks up the device's group and its template in the active catalogue. With neither, it answers the existing `ErrClientConfigNotFound`, and the hub answers the device that it has no configuration for it now, because nothing is assigned.
4. The parser renders the template with the device name, group and labels held by the same catalogue. When a label is missing, or the schema refuses a value in its place, the hub answers that it has no configuration for the device now, and why ("The answer when there is no configuration").
5. The selected bytes go through the existing version comparison, chain, diff and hold code.

### Rendering

| Rule | Detail |
|------|--------|
| Reading a placeholder | With the placeholder option on, the tokenizer reads `{{` to `}}` as part of the word or quoted string that holds it. Without the option, which is every other caller, tokens are read exactly as today |
| Substitution | The value replaces the placeholder inside the token, after quoting is decoded. The token stays one token, so a value holding a quote, a brace or a semicolon is only text in that value |
| Position | The parser refuses a token that carried a placeholder where a statement name is expected, naming the line |
| Known names | `.DeviceName`, `.Group` and `.Labels.<key>`, where the key follows the label key pattern. Any other text between the braces is refused when the hub configuration is checked |
| Validation of values | The parser checks each substituted value against the leaf's type, as it does for typed text. A refusal is that device's failure, not the template's |
| Comments | Text in a comment is not a value. A placeholder there is left as written |
| Output | `Serialize` prints the tree in file form, so the same inputs give the same bytes |
| Secrets | A `ze:sensitive` leaf must already be `$9$` text and hold no placeholder, and a `ze:bcrypt` leaf must hold its hash and no placeholder. Each then prints as it was read |
| Refused leaves | A `ze:ephemeral` leaf and a nested `ze:config-template` leaf are refused by the template check, so the output never lacks a statement the template holds |
| Bounds | Source at most 64 KiB, rendered output at most `HeldConfigMax` (1 MiB), which is what the hold can carry back |
| Hub upgrade | A release that changes the schema or the serializer can change a rendered version once. "Hub upgrade" below gives each case |

### Model

| Node | Rule |
|------|------|
| `bus hub template <name>` | Keyed list, at most 256 entries (`TemplatesMax` of the web contract). One mandatory leaf `source`, 1 byte to 64 KiB, carrying the new extension `ze:config-template` |
| `bus hub group <name>` | Keyed list, at most 1,024 entries. One optional `template` leafref. A group with no template gives its members no configuration |
| `bus hub server <listener> client <name> group` | Optional leafref. One group per device. Two server blocks that declare the same client must give it the same group, as they must give the same labels today |

The model check judges the list bounds, and the source check judges the source length. YANG `length` and `max-elements` do not state them, because the parser enforces those and a parser refusal at start refuses the whole text. When a list is over its bound, only the entries past the bound, in configuration order, are refused. Both lists carry the new extension `ze:no-override`, which "Overrides" explains.

A template name and a group name have 1 to 64 characters: letters, digits, `.`, `_` and `-`. The first is a letter or a digit. The model check judges this, for the same reason as the bounds. The names go into commands, audit entries and `{{.Group}}`, so they need no quoting anywhere.

A referenced template or group cannot be deleted while a reference remains in the candidate. The group is a configuration assignment and is independent of the tree levels the web interface builds from labels.

`ze:config-template` marks a leaf whose value is configuration text with placeholders. The schema build turns it into a flag on the leaf, beside the hidden and ephemeral flags. Three readers use the flag: the template check, the display mask, and the web form, which selects its multi-line field by it.

### Validation

Two functions check a hub configuration that holds templates. Both are registered with `RegisterLocatedTreeValidator` in `internal/component/config/register_bus.go`, beside the label agreement check, so each refusal names the block it is about.

| Check | What it judges |
|-------|----------------|
| Template source check, in `template_text.go` | The text and the length of every leaf marked `ze:config-template`. It finds the leaves and reads their text with `YANGSchema()` |
| Model check, in `loader_extract.go` | Names, list bounds, references, and group agreement between server blocks |

`ValidateCustomSections` runs both, so they run wherever a configuration is validated today:

| Entry point | After a refusal |
|-------------|-----------------|
| Reload, `ze config validate`, `ze doctor`, the support bundle and every other strict load | The whole text is refused |
| The editor's validator and its commits | The commit is refused |
| Daemon start | Only the refused block is left out. "At start" gives each case |
| `RecoverableTree` | It validates nothing, as today. An operator must be able to open a refused configuration to repair it |

`ExtractHubConfig` only reads the templates, the groups and the group of each client. It never refuses a configuration because of them, and its signature stays, so none of its ten callers changes. `FirstPass`, which parses with `PluginOnlySchema`, cannot judge a source and does not need to: the full load that follows does.

The masked-secret guard is a separate question. It gains a part for templates, a function of its own beside `RejectMaskedSecretLeaves`, which refuses a source that holds a display placeholder in a secret leaf. The editor's validator, its commits and `ze config validate` ask it. They read a deactivated template too, which no validator reads because it is pruned first.

No load asks the template part, at start or at reload. A load prunes deactivated blocks before the guard, and in an active template the source check already refuses a placeholder: it is neither `$9$` text nor a hash. That refusal names the template's block, while a refusal by the guard would refuse the whole text at start, and would stand in the way of a revert to it. `RecoverableTree` does not ask it either.

The source check parses each template with its placeholders left as text. A token that carries a placeholder is exempt from the value check, because its value is not known yet. Everything else is checked, and each refusal names the template, the line and the fix:

| Refused | Fix the refusal gives |
|---------|-----------------------|
| A statement the hub's schema does not know | A device that needs it keeps a direct configuration |
| A wrong structure, a wrong literal value, an unknown placeholder, or a placeholder where a statement name is expected | The correction, or the three known names |
| A `ze:sensitive` leaf that is not `$9$` text, or that holds a placeholder | `ze secret encode` |
| A `ze:bcrypt` leaf that does not hold a hash, or that holds a placeholder | The command that prints the hash |
| A `ze:ephemeral` leaf, such as `plaintext-password` | The leaf that stores the hash, such as `password` |
| A leaf that is itself marked `ze:config-template` | A device that is itself a hub with templates keeps a direct configuration |

A label missing on one device is not a refusal of the commit. That device's fetch is answered without a configuration (AC-8), and `show fleet assignment` and `ze doctor` name the device and the label before it fetches.

### At start

The managed hub is an additional service, so a refusal about templates or groups stops no service. Interfaces, firewall, routing, the hub, its server blocks, its other clients and every other service start. The table below names the only devices that lose a configuration.

The refused text also stays refused by every strict load until it is corrected, and that reaches further than those devices:

- Every commit that keeps the refused block, and every reload of that text, is refused, whatever else it changes.
- A confirmed commit that corrects the block cannot be reverted by the running Ze ("A confirmed commit that corrects it").
- `show crashes` cannot read the crash-dump settings (the last paragraph before the next heading).

| Refused at start | Devices that get no configuration from a template |
|------------------|---------------------------------------------------|
| A template source, for any reason the source check gives | The devices whose group names that template |
| A group that names a missing template | The devices of that group |
| A client that names a missing group | That device |
| Two server blocks that give one client different groups | That device. The refusal is at the group of the later block |
| Templates or groups past a list bound | The devices that use those entries |
| A template whose name breaks the name rule | The devices whose group names that template |
| A group whose name breaks the name rule | The devices of that group |

For each device concerned:

- It has a `problem` that names the template or the reference, the reason and the fix. "One device that cannot be rendered" states what each command shows.
- The hub answers its fetch with "no configuration for you now" and the reason. A device already running keeps its session and its configuration ("The answer when there is no configuration").
- When it has a direct configuration, it is still served that one.

The mechanism is the existing one for a block a start leaves out. `internal/component/managed/register.go` registers four closed blocks: `bus/hub/template[*]`, `bus/hub/group[*]`, `bus/hub/group[*]/template` and `bus/hub/server[*]/client[*]/group`. A refused group name and a group past its bound are refused at the group itself, which is why the group is one of them. The longest match wins, so a missing group no longer takes its server block down. A closed block stays in the tree and is not removed: the assignment stays visible, and removing a template would make each group that names it fail in turn. The catalogue calls the same two check functions when it is built, so it and the start cannot disagree.

The report is the existing one too. Each refused template or reference gives one error line in the log and one row in `ze doctor` on the running hub, both under `doctor-service-not-started`, with the fix. An accepted reload clears it, and each device that gains a version is notified. As for any block a start leaves out, the configuration on disk is not rewritten. With the hub stopped, `ze doctor` reports that the text is refused, and why.

The start with the earlier configuration, under `doctor-config-rescue`, is a different case. It is taken for a text the parser refuses, and for an existing check that names no block. No refusal about a template, a group or a group reference takes it. Two server blocks that give one client different labels do so today, and this design does not change that.

Boot reads `system crash-dump` a second time with the strict loader (`HarvestAtBoot`, `ParseCrashDumpIntent`). Any block a start leaves out makes that read fail today, and a refused template does too. No crash record is lost: they are collected before that read, and the kernel's reservation is a boot argument. Until the configuration is corrected, `show crashes` gives the refusal as the reason and calls the capture not configured, and the start does not warn that it is configured but not armed. This design does not change that.

#### A confirmed commit that corrects it

An operator can correct the refused block with `commit confirmed`. When nobody accepts that commit in time, or the operator types `commit abort`, Ze goes back to the earlier text through the reload that every commit uses. That reload refuses the earlier text, as every strict load does.

| Question | Answer from the code today |
|----------|----------------------------|
| What runs | The correction, although nobody accepted it |
| The confirm window | It stays open. Ze tries the revert eight times over about two minutes, then waits for the owner of the window |
| Other commits | Refused while the window is open, unless the owner forces a new `commit confirmed` |
| Way out, keep the correction | The owner types `commit accept`. The window closes. The reload of the confirmed commit already published the correction and notified the devices, so the accept notifies nobody |
| Way out, go back | Restart Ze. The start publishes the earlier text without a reload. It then leaves the block out again and reports it, as the first start did. The devices concerned have their `problem` again. One that took a configuration while the window was open keeps running it, because the hub sends nothing back |

This is an existing defect of every block a start leaves out. Item 7 of `plan/release/fixes/spec-daemon-runtime-one-off-defects-4-hub-runtime.md` owns it (its AC-7, and the row of 2026-12-18 in `plan/journal/conflicting-feature-contracts.md`), and how to repair it is an open choice for Thomas. This spec chooses no remedy.

Advice the published pages give: correct a refused template or group in a plain `commit` of its own. Do not put the correction in the same commit as a change of access to the hub, because such a change relies on the automatic revert.

**What item 7 must do for these blocks.** Take a hub that started on a text whose refusals are all at the four closed blocks: `bus/hub/template[*]`, `bus/hub/group[*]`, `bus/hub/group[*]/template` and `bus/hub/server[*]/client[*]/group`. A confirmed commit corrected them, and the window ends without an accept. Then:

1. the revert succeeds and the window closes;
2. the same blocks are reported under `doctor-service-not-started` as before the confirmed commit;
3. the same devices have the same `problem` as before it, and the hub again serves every other device what it served before it. A device with a `problem` keeps the configuration it runs, also one it took while the window was open;
4. an ordinary commit or reload of that text is still refused.

`TestRevertToRefusedTemplate` in `cmd/ze/hub/confirm_window_test.go` checks the four points. The change that lands second adds it: item 7 when package 7 of this spec is done, and package 7 when item 7 is done. The catalogue can be built from such a text on a running hub too, because it calls the two check functions itself and never needs a text without refusals.

**Why this spec adds no other case.** The revert goes back to a text that a commit accepted, or that a start ran. The verdict of the two checks depends on the text and on the schema alone. The schema is fixed for the life of a process, because Ze publishes the modules of external plugins once (`PublishExternalModules`). Labels, direct files, renders and overrides give a `problem` and never a refusal. A text that this process accepted is therefore accepted again. A text that an earlier process accepted, with another build or another set of external modules, can be refused by this one. The start then left the block out, which is the case above.

### Overrides

An environment variable or a command-line option can replace a whole list of the configuration. At boot, Ze applies these overrides after it has validated the configuration and after it has read the hub block. A template given that way would be neither checked nor served until a reload.

An override of the template list or of the group list is therefore refused. `ze:no-override` marks the two lists, and `isOverridableSchemaNode` reads it.

`resolveSchemaSuffix` stops at a list today, so `LookupCLIConfigFlag` answers "not found" for these names, and Ze then prints the whole word. The lookup gets a third answer, "refused". It gives it for a name that is a marked list, or that starts with the name of a marked list and a separator. That covers one entry, a leaf of an entry, and the `--no-` form. It asks this only after the ordinary lookup found nothing. An environment variable is recognized by the same rule.

Three callers reach that lookup through `lookupCLIEnvOrConfigFlag` in `cmd/ze/ze_core_dispatch.go`, and each must know the third answer:

| Caller | On "refused" |
|--------|--------------|
| `applyDerivedCLIArg` | It gives the refusal of the table below |
| `startConfigPath` in `cmd/ze/ze_core_start.go` | It steps over the option, and over its value when the value is a separate word, so that word is never read as a configuration path |
| `shouldDeferCrashlogForRootStart` in `cmd/ze/ze_core_start_drop.go` | It steps over the option in the same way and goes on to `start`, as for a known text option. For an unknown option it answers false today, and root would then create the crash directory before Ze drops its privileges |

| Written | What Ze answers |
|---------|-----------------|
| An environment variable for either list, one entry, or a leaf of one | The existing warning `doctor-env-non-overridable`. The list of the configuration is used |
| `ze --bus-hub-template=<text> start` and `ze --bus-hub-template <text> start` | Refused, exit 1. The message holds the option, which is the name before `=`, and where to write the setting |
| `ze start --bus-hub-template=<text>` and `ze start --bus-hub-template <text>` | The same refusal, before the next word is read as a configuration path |
| An option for one entry, such as `--bus-hub-template-edge-default-source` | The same refusal, in each of the four forms |
| `ze --bus-hub-templat=<text> start`, a name that only looks like it | The unknown-word refusal, which prints the part before `=` only. With a separate value it prints the option only |
| `ze start --bus-hub-templat=<text>` | Skipped, as every unknown option after `start` is today. Nothing prints the text |
| `ze start --bus-hub-templat <text>` | The option is skipped and the text is read as the configuration path, as for every unknown option today, so the refusal to open that path prints it. This is the same limit as "Records of a typed line": no known name says that the text is a secret |

The warning and the refusal say to write the template or the group in the configuration, under `bus hub`.

This is simpler than serving such a template at start, which would need a second check, a second extraction and a second report. It is also safer: a template on a command line shows its secrets to every user who can list processes.

An override of `bus hub server` keeps today's behavior: the hub does not read it before a reload. A group reference that arrives that way is read at that reload, and one that names no group is that device's `problem`.

Ze also hides the value of any override that can hold a secret. A value is secret when its node is, or contains at any depth, a `ze:sensitive`, `ze:bcrypt` or `ze:config-template` leaf. The rule covers leaves, lists and containers, so it closes the same gap for every other list. No leaf-list can carry one of these marks today.

| Where an override is reported | Today | After |
|-------------------------------|-------|-------|
| The log line of an applied override, and its stored record | The value of a list is printed | Hidden |
| The finding for an invalid value: startup log, `ze doctor`, `ze config validate` | The value of a list, and a reason that quotes part of it | Both hidden. The finding names the path and the kind of error |
| The refusal of an option: `applyDerivedCLIArg` and `unknownRootWord` in `ze_core_dispatch.go`, `cmdStart` in `ze_core_start.go` | The value is quoted, even for a secret leaf | Hidden. The option is named |
| The record of an option that replaces an environment variable, in `SetCLI`, and in `SetCLISecret` for a path that holds a secret | Hidden only for a registered secret variable | Also hidden for a configuration path that holds a secret |
| The warning that a secret on a command line shows in a process listing | Not given for a list | Given for a list that holds a secret. Not given for the boolean of a presence container, which is no secret |

The findings for an unknown path, a refused path and an overlap print no value. Option help prints none either.

### Every surface that prints a template

One function in `template_text.go` masks a template source. It receives the source, the schema and a mode.

| Rule | Detail |
|------|--------|
| What it replaces | The value of each secret leaf inside the source, by the placeholder of the mode, and any other word that starts with `$9$`, in a comment too |
| What it keeps | Every other byte and every line of the source |
| A source it cannot read | Replaced whole by the placeholder |
| How a leaf is selected | By the schema flag, never by the name. No name joins `SecretKeys` or `SensitiveKeys`, so the `source` leaf of the interface module, and every other one, prints as today |
| Which schema | The one the surface already holds. A surface with only a map or a path uses `YANGSchema()`, which the parse used |

| Mode | `$9$` value inside the source | Clear value or bcrypt hash in a secret leaf |
|------|-------------------------------|---------------------------------------------|
| Display (default) | Placeholder | Placeholder |
| Encoded | Kept | Placeholder |
| Strip | Placeholder of the strip mode | Placeholder of the strip mode |

"Masked source" below means the source with only its secrets replaced.

| Surface | Function | Prints for a template that holds a secret |
|---------|----------|--------------------------------------------|
| Editor `show`, set view, blame, annotated view, search, diff and compare; SSH and web views of the tree | `MaskSecrets`, `MaskSecretsInPlace`, through `maskWalk` | Masked source. A changed hidden secret is reported by `ChangedSecretPaths`, and by `changedSecretAtLeaf` for a compare at the template leaf itself |
| Edit-authorized `show` and raw download | The stored text, as for every secret today | The source as stored |
| Pending changes, conflicts, change file, detached and command-line set | `DisplayValueAtPath` | Masked source |
| `ze config dump`, text form | `resolveDumpBytes` | No template: this form prints BGP and external plugins only |
| `ze config dump`, JSON, default | `resolveDumpBytes`, template mask on the tree clone before the map | Encoded mode |
| `ze config dump`, JSON, strip | The same | Strip mode |
| Offline inspection route | `daemonDump` in `inspect_route.go` | The document the daemon masked in the mode asked. It adds no reading of its own |
| `show config running` | `runningConfigView`, `runningConfigValue` | Masked source, found by its path in the schema |
| `ze config diff`, supplied diff, divergence diff | `DiffConfigs`, `maskDiffSecrets` | Masked source on both sides. When both masked texts are equal, the entry says that a secret changed |
| Support bundle | `collectConfig`: `MaskSecrets` with `YANGSchema()`, then `sanitizeConfig` | Masked source. The name pass still runs, so no name masked today is lost, and a `ze:sensitive` leaf the name list lacks is now masked. A configuration that does not parse gives `parse-error` and no tree, as today |
| Support bundle with `--sensitive` | None, by the operator's choice | The source as stored |
| Web tree, entry pages, workbench and forms | `maskSecretLeaf`, `DisplayValueAtPath` | Masked source. A submit equal to it leaves the stored source alone. One that still holds a placeholder but differs is refused. "Template in a web form" states how the text is compared |
| Web history, CLI history and command echo | `DisplayCommandWithSchema`, `DisplayCommand` | The value is hidden whole |
| gNMI Get, Subscribe and the echo of a Set | `EncodeSecrets`, `SecretValueAtPath` | Encoded mode: `$9$` is the documented form of a secret there. "The two uses of `EncodeSecrets`" states where the mask sits |
| Refusals on the CLI, the web and in `ze config validate` | `leafSubject`, `DisplayMessageAtPath`, `maskSecretInMessage` | The value is hidden whole. The template check writes the line number and the leaf, never the value |
| Accounting, audit, SSH exec log, transcript, dispatch and TACACS+ log lines | `DisplayCommand` | The value is hidden whole |
| AI audit record, confirmation text and other free text | `DisplayCommandAtPath`, `DisplayText` | Hidden from the marked leaf to the end of the text |
| Fleet audit entries, doctor, `problem` fields and daemon logs of a failed render | `managed_template.go` | Template, device, label or leaf name. Never a value |
| `show config history` and rollback lists, reload history, event ring | Their own rows | No source: revisions, roots, triggers and outcomes only |
| Overrides from the environment and the command line: log line, stored record, findings, `ze doctor`, option refusals | `recordAndLogConfigOverride`, `classifyAndApplySchemaNode`, `applyDerivedCLIArg`, `SetCLI` | No source: an override of the template list is refused and its value is never printed. The value of any other list that holds a secret is hidden |
| `show config graph` | Its own nodes | Names and references only |
| `show fleet template`, `show fleet group`, `show fleet assignment` | `cmd_templates.go` | No source |
| `show fleet device config` | `cmd_templates.go`, after two permission checks | The effective text as stored, because the operator needs the exact text |
| `ze config fmt`, migrate, archive, `ze data cat`, and the file on disk | `Serialize`, `SerializeSet`, `SerializeSetWithMeta`, or the stored bytes | The source as stored, as for every secret |
| A configuration that parses nowhere, shown by an editor | `displayTreeOf` falls back to the raw text | The raw text, which is the recorded behavior for every secret in such a text |

#### The two uses of `EncodeSecrets`

gNMI and the three printers of configuration text call `EncodeSecrets` today, and a template needs the opposite treatment in each. `encodeSecrets`, the step below it, also returns the tree unchanged when no leaf of the tree has the name of a sensitive leaf. A hub whose only secret is a hash inside a template takes that exit.

| Caller | What it calls | Template source |
|--------|---------------|-----------------|
| gNMI Get and Subscribe | `EncodeSecrets`. After `encodeSecrets` it masks every leaf marked `ze:config-template`, in the encoded mode, in a pass of its own that runs after the early exit too. When the tree came back uncopied and holds a marked leaf, the pass copies it first, so the running tree never changes | Hash and clear secret hidden, `$9$` kept |
| `Serialize`, `SerializeSet`, `SerializeSetWithMeta` | An unexported function that holds only today's step | As stored, byte for byte. A mask here would write the placeholder to the file |

#### Template in a web form

A browser removes the line breaks from a one-line field, so a marked leaf gets a multi-line field in the detail panel, the configuration view and the add form. Enter adds a line and saves nothing. The field saves when the operator leaves it. The page writes one extra line break first, because HTML drops the first one, as `page_backup_workspace.templ` does.

A browser sends the lines with CRLF. Ze reads them as LF before it compares or stores the text. The comparison with the masked source ignores blank space at both ends.

The set, form and add handlers accept a body of three times the source bound plus 64 KiB for such a leaf, so a source of 64 KiB fits when every byte is encoded.

#### Records of a typed line

A line whose verb the display code knows is read by the schema, and everything after the marked leaf is hidden. A line whose verb is misspelled goes to `redact.Command`, which knows password-family words and hash shapes and no schema. A template typed on such a line can leave a secret under a `key`-named leaf in the record, in the form it was typed. This is the limit `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` records for every leaf today. This design does not change it, because the line names no path that a schema could read.

### Resolver and catalogue

| Element | Rule |
|---------|------|
| Catalogue | Immutable: templates, groups, the schema, and for each declared client its group and labels, with the refusals the two checks gave ("Refused entries" below). Built from one accepted or started configuration. Rebuilt from the configuration at restart; no rendered bytes are stored |
| Resolver | Given a device name, answers bytes, version and source (`direct` or `template`), or why there are none. For the source `template` it also answers the template name and the hash of the template text. It is the `ConfigReader` of the managed service |
| Previous catalogue | The one replaced by the last publication is kept in memory, for diff bases only |
| Guarded use | `revertHeldLocked` reads the client file through the storage guard it holds. The resolver takes the direct-file read as an input, so revert passes the guard's read and every other caller passes the store's |
| Store-only use | A command that runs on a stopped hub loads the hub configuration through `ReadConfigForStart`, which joins the schemas of external plugins first, and builds the same resolver from it and the store. It therefore answers what a start would serve, a refused template included. When that configuration cannot be read, a device with a direct file is still answered, and each other device carries the problem |
| Open to a wrapper | The store-only resolver and the read of a held revert take their answer from a function they are given, so fleet-5 can wrap both |
| Composition point | The function installed as `ReadConfig` in `cmd/ze/hub/managed_server.go` is the only place that decides served bytes on a running hub, and today it calls the resolver. The NetBox provider, when built, is asked there first, and the resolver answers when the provider declines. The resolver never calls the provider. Rollout control (fleet-5) admits versions at the same place |

| Reader that must use the resolver | Reads today |
|-----------------------------------|-------------|
| `HandleConfigFetch`, `BuildConfigChanged`, `ExpectedChainHash` | `ManagedConfigService.readConfig` |
| The ACK handler of `managed_serve.go`, which anchors the hash chain again after a device confirms | `ManagedConfigService.readConfig` |
| The registry version reader beside `MarkManagedConfigChanged` | Client file, with a cache valid only when the file exists. The cache is keyed on the client generation instead |
| `NewStoreBaseVersionReader` | Dated versions of the client file |
| `readServedConfig` (list and detail, daemon and store-only) | Client file |
| `revertHeldLocked` | Client file, under its writer lock |
| `hubVersionOf` in doctor | Client file |

On a running hub each of these goes through the installed function, so a provider put in front of it later covers them all.

#### Refused entries

The catalogue keeps a refused entry in its place, with its refusal. It never drops one.

| Entry | What it holds |
|-------|---------------|
| Template | Its source, or the refusal of its source, its name or its place past the bound |
| Group | Its template name, and the refusal of the group itself or of its template reference |
| Client | Its group, its labels, and the refusal of its group reference. When two server blocks disagree, the refusal names both blocks and both groups |

A refusal holds the reason, the line inside the template when there is one, and the fix. It never holds a value. The `problem` of a device is the first refusal on its way: its client entry, its group, its template. With none on the way, it is the failure of its render. A group reference that arrives by an override and names no group is stored as a refused reference, although no check judged it.

So a refusal can end while the text of the entry stays the same: another entry is removed from a list past its bound, or the other server block is corrected. "Reload and concurrent changes" compares the refusals for that reason.

### One device that cannot be rendered

A render can fail for one device: a label is not set, a label value does not fit its leaf, or the result is over the size bound. The failure belongs to that device. It has no hub version, and it carries a `problem` that names the template, the reason and the fix. The problem holds no value. It is cached on the client generation like a version, and is never confused with "no configuration", which has no problem. A template or a reference refused at start gives each device concerned a problem of the same kind, with the reason the check gave, and the table below applies to it.

| Reader or loop | For the device that fails | For every other device |
|----------------|---------------------------|------------------------|
| `registrySnapshot`, `show fleet devices`, `show fleet device` | Empty hub version and the `problem`. `config-state` is never `in-sync` | Answered as today |
| `show fleet health` | Its health row, which uses no hub version | Answered as today |
| `show fleet assignment` | Source `none` and the `problem` | Answered |
| `show fleet divergence`, list | The existing `unreadable` cell holds the problem | Answered |
| `show fleet divergence` for one device | The held text, an empty hub version, and `diff-unavailable` with the problem | Not concerned |
| Revert | Refused, naming the problem: there is no hub version to go back to | Not concerned |
| Fetch | The answer "no configuration for you now", with the reason | Answered as today |
| Session, reports, samples and heartbeat | They go on, so its health stays current | Not concerned |
| Adopt | Works, because the device uploads the edit it holds after that answer. Adopt writes the held bytes and reads no served version, so it also repairs the device | Not concerned |
| Notice loop, `pushConfigChanged` | No notice. The failure is logged and counted for that client; its session stays. It is notified when it has a version again | Notified |
| Configuration alarm refresh | The alarm keeps its state, because no new version is known | Refreshed |
| Reload preparation | Affected, with no version, when its `problem` is new or changed. The reload goes on, its generation rises, and no notice is sent | Prepared |
| `ExpectedChainHash` | The stored chain state, as when no configuration can be read today | Not concerned |
| Doctor, daemon and stopped hub | One row with the new code, and other rows about that device say the version is unknown | Judged as today |

A storage failure is different: the hub cannot tell what it holds. It refuses the whole read, as today.

### The answer when there is no configuration

This section owns the answer. fleet-5 adds its own reason and changes nothing else.

What the hub sends:

| Field | Content |
|-------|---------|
| Status | `no-config` |
| Reason code | `template-not-rendered` for a device with a `problem`. `nothing-assigned` for a device with no direct file and no template. fleet-5 adds `awaiting-rollout` |
| Text | One fixed text for each reason, so an operator can read a reason his device's build does not know |
| Label | The name of the label that is not set, when that is the cause. Never its value |
| Held version and sample interval | As in every answer |

The answer never holds a configuration, a template name, a value, a version, a diff or a discard version.

Rules on the hub:

| Rule | Detail |
|------|--------|
| Who gets it | A device with a `problem`, and a device with nothing assigned. `handleRequest` turns `ErrClientConfigNotFound` into the second one. A storage failure stays an error |
| Counting | `handleRequest` has a branch of its own: no pending version, no pending chain and no served count. It counts under `ze_managed_config_fetch_total{result="no-config"}` |
| Device record | `recordFetch` stores the result `no-config`, the reason and the problem text. Only an answer that serves, or that says current, clears the reason and the text. An error in between, a reconnect or a hub restart does not |
| Audit | "Audit and doctor" states when an entry is added. `nothing-assigned` adds none, because it is a state and not a failure |
| Notice | The act that gives the device a version notifies it: a publication, a direct file or an adopt. When the notice cannot be delivered, the hub closes the connection, as today, and the device fetches when it reconnects |
| Changed reason | A change of the reason alone sends no notice, so the device's own report is as of its last fetch. `show fleet assignment` on the hub is always current |

Rules on a running client:

| Rule | Detail |
|------|--------|
| Session | It stays open. Receipts, reports, samples and the heartbeat start as after any fetch |
| Configuration | The active one stays. No acknowledgement is sent |
| Edit it holds | Uploaded with `uploadHeld`, unless the hub names that copy as held |
| Report to its operator | One log line and the warning `doctor-managed-config-waiting` when the reason or the label changes. They hold the text and the label, and the fix `ze show fleet assignment` to run on the hub. Any other fetch answer clears the warning, and so does the end of the session. The answer also clears `doctor-managed-config-refused`, because the hub no longer offers the configuration the device refused |
| Chain | While it waits, a chain mismatch starts no resync and records no drift |
| Next fetch | At the next notice. A notice that arrives while the fetch is open is not lost: the client fetches again after the answer. When that fetch gets no answer, the waiting client ends its session, and the reconnect fetches again, because its heartbeat starts no fetch |

The wait before a new connection resets when the session's first fetch is answered. One place in the client does this, where the answer arrives.

| Session | Backoff |
|---------|---------|
| The first fetch is answered: a configuration, `current` or `no-config` | Resets |
| The device holds its edit, or refuses the configuration it got | Resets. The session stays, as today |
| Two local commits race the fetch, or the hub address changes | Resets, because the fetch was answered. Same pace as today |
| The hub answers the fetch with an error | No reset, up to 60 seconds |
| The fetch passes its 30 seconds, or the connection is lost before the answer | No reset |
| The hub refuses a duplicate name | No reset |
| No fetch is sent, because the device cannot read its baseline (`refuseUncompared`) | No reset |

First start, when `ze start` has nothing to run:

| Rule | Detail |
|------|--------|
| While it waits | It prints the reason on standard error, stays in the session, sends the heartbeat pings itself, as a running client does (the hub only answers them), and fetches at each notice. It writes no configuration, starts no daemon and sends no report |
| When a configuration arrives | It starts as today |
| When the session ends | It connects again, with the same backoff |
| Root of the hub accepted at first use | Stored before the wait begins, so a second connection is no new first use. This is as strong as today: the hub has answered over the authenticated session at that point, as it has after a successful fetch |
| Stop signal | It ends the wait and the command |
| Every other failure of the first attempt | It ends the start, as today |

### Hub upgrade

A new hub build can change the schema, the serializer, or both. No template is edited.

| Case | What happens |
|------|--------------|
| Start | The catalogue is rebuilt from the configuration. Devices lose their session and keep their active configuration, as for every hub restart |
| Reconnect, same rendered bytes | The fetch answers that the device is current |
| Reconnect, other rendered bytes | The device takes one full replay, because the hub keeps no render of the old build. The resync alarm stays down |
| The new build refuses one device's rendered value | That device has a `problem`. It stays connected, gets the answer of "The answer when there is no configuration", and keeps its active configuration |
| The new build refuses a statement of a template | The hub and every other service start. That template serves nothing: each of its devices has a `problem`, gets the same answer, and keeps its active configuration and its session. The log and `ze doctor` name the template, the line and the fix, under `doctor-service-not-started`. A commit or a reload refuses the text until the template is corrected |
| Correcting that template | In a plain `commit` of its own. The old build accepted the earlier text and the new one refuses it, so the running Ze cannot revert a `commit confirmed` that corrects it. The owner accepts that commit, or restarts Ze to go back ("A confirmed commit that corrects it") |
| Before the upgrade | `ze config validate` run with the new build on the hub configuration shows the refusal |

### Hash chain and diff base

The chain folds the bytes a device applies and does not know where they came from, so `FoldFull`, `FoldDiff`, the stored chain state and the resync alarm are unchanged. What a template device lacks is a base for a diff. For a base version the hub looks, in order, at:

1. the stored versions of the direct file, as today;
2. the render of the active catalogue;
3. the render of the previous catalogue.

Bytes are used only when their hash is the version the device named. When none matches (a hub restart, a device two changes behind), the hub serves the existing full replay, whose fold both sides already share.

### Reload and concurrent changes

1. `prepareManagedReload` puts the candidate catalogue in the managed listener plan and finds the affected clients, as the two tables below state. A client whose candidate render fails has no version and a `problem`; it does not refuse the reload, for the reason under "Validation". This runs before promotion and outside the server lock.
2. A refused or rolled-back candidate drops the plan. Nothing is published and no notice is sent.
3. After acceptance, `ApplyManagedListeners` publishes the catalogue, raises the generation of each affected client and puts the `template.changed` entries in the audit queue in one critical section, then releases the lock. The plan holds these entries ready, with the account of the commit. No storage or rendering runs under the lock.
4. Outside the lock, each affected client that has a rendered version and no direct file is notified through `NotifyConfigChanged`, and its configuration alarm is refreshed. A client with a direct file gets no notice. The file is looked for at this point and not during preparation, and a direct write raises its own notice through `observeClientConfigWrite`, so a direct write that races the reload is not lost.
5. A reader takes the catalogue and the generation together, and stores a version in the cache only when the generation is unchanged after the read.
6. Notices are coalesced per device as today, and the version in a notice comes from the same resolver as the next fetch.

How an affected client is found, for each client of the active or of the candidate catalogue:

| Step | Rule |
|------|------|
| Compare the inputs | Group name, template name of the group, template source, labels, and each refusal on the way ("Refused entries") |
| Only one catalogue holds the client | Always affected, so a client that is removed and declared again keeps no old answer |
| Inputs equal | Not affected. It is neither rendered nor marked |
| An input differs | The answers of both sides are compared: the version, the `problem`, or nothing assigned. The client is affected when they differ. This compares what the resolver serves and not the templates, so a later rule that decides the served version, as in fleet-5, is compared too |
| Affected | Its generation rises, so no stored `problem` or version outlives its cause |
| Affected, with a version and no direct file | Also notified. A device whose refusal ended is offered its configuration in the session in which it waits |
| Affected, with no version | No notice. The hub shows the new `problem` at once, and the device's own report follows the rule "Changed reason" |

What needs no comparison of its own:

| Input | Why |
|-------|-----|
| The schema | One for the life of the process, so both sides have the same |
| The list bounds, the name rules, and a disagreement between server blocks | Each is a refusal of an entry, which is compared |
| The direct file | It is read when the device is served. Its write raises the generation and the notice of that client on its own |

### Adopt, revert and return to the template

| Act | Effect on a template device |
|-----|-----------------------------|
| Hold | The device keeps its local edit and uploads it, as today. The hub version shown beside it is the rendered version |
| Revert (`request fleet divergence name <device> revert`) | Pins the device hash and the rendered hash the operator saw. A template, label or group change that alters that device's bytes voids it, as a hub write does today |
| Adopt (`update fleet divergence name <device> adopt`) | `CommitConfigWithGuard` writes the held bytes as `client-<name>.conf`. That device alone now has a direct configuration. Its group, the template and every other member are unchanged. The next fetch answers current |
| After adopt | A later template change does not reach the device. `show fleet assignment` shows its group with source `direct` |
| Return to the template | Remove the direct configuration with the existing `ze data rm`, which needs the hub stopped because a running hub refuses to remove a client configuration (`docs/architecture/fleet-config.md`, "What's New vs. Reused"). The template serves the device at the next start |

Revert reads the catalogue while it holds the client file's writer lock and compares both operator-supplied hashes before it records the decision. If the catalogue changes afterwards, the fetch finds that the pinned hub hash is no longer the effective version and voids the decision, which is the existing check.

### Commands

| Registered command | Answer | Part served |
|--------------------|--------|-------------|
| `show fleet template` | One row per template: `name`, `groups` (the groups that name it), `devices` (visible devices it serves; a device with a direct configuration is not counted), `last-change`, `actor`. Key: `name`, the default selector | `Templates(ctx)`, at most 256 rows |
| `show fleet group` | One row per group: `name`, `template`, `devices` (visible members, including those with a direct configuration). Key: `name`, the default selector | Group lookup for targeting |
| `show fleet assignment` | One row per visible device: `name`, `group`, `template`, `source` (`direct`, `template` or `none`), `version`, `problem` (why there is no version). Key: `name`, the default selector | `Assignments(ctx)`, at most 4,096 rows, and `AssignmentOf(ctx, name)` |
| `show fleet device config \| limit name <device>` | One document: `name`, `version`, `source`, `text`. The key is required, as it is for `show fleet device`. `text` is the exact effective text, at most 1 MiB | `DeviceConfig(ctx, device)` |

`show fleet devices` and `show fleet device` gain one column, `problem`, empty for a device that has none. It holds the same text as `problem` in `show fleet assignment`.

`show fleet assignment` can gain a column without a change to the others: its rows are records with named fields, and fleet-5 adds the version a device waits for.

`last-change` and `actor` come from the newest fleet audit entry for that template. That entry names no device, so the existing audit rule shows it only to a caller who may see every device. When the caller may not read it, the trail holds none, or the reload carried no account, the field says `unavailable`.

Authorization:

1. Every command resolves the caller's devices with `ResolveFleetDeviceScope`. A hidden device adds no row and no count, and a query that names one gets the same refusal as an unknown name.
2. `show fleet device config` is registered `NotReadOnly`, and the handler also requires the `config set` permission for `client-<name>.conf`, the string the editor checks. A caller lacking either gets a refusal and no bytes. The text holds reversible secrets, so reading it needs the right to change it. The command itself changes nothing.
3. The `name` keys use the existing name kind, which offers no completion, so Tab reveals no hidden device.

The commands need a running hub, as `show fleet device` does. They are the same handlers on the CLI, SSH, REST, gRPC, MCP and the web command line.

### Who changed what a device was sent

This section owns AC-4 of `plan/post-release/features/spec-fleet-0-umbrella.md`: the audit trail records who changed a template, when, which template, which devices were sent the result, and what each device answered.

A published catalogue that changes a template adds one entry of type `template.changed` for each template that is new, has another text, or is removed. The entries of the devices then name the same text:

| Entry | Actor | What it names |
|-------|-------|---------------|
| `template.changed` | The account of the commit. `system` for a reload without one, such as a SIGHUP or an automatic revert | `template`, `text-hash` (absent for a removed template) and the count of affected devices |
| `config.push` | The hub, as today | Device and version, as today. For a device served from a template also `template` and `text-hash` |
| `config.fetch` that serves a configuration | The hub, as today | The same two fields |
| `config.ack`, `config.reject` | The hub, as today | Device and version, unchanged |

`template` and `text-hash` are metadata of the entry. `text-hash` is `fleet.VersionHash` of the template's source.

| Rule | Detail |
|------|--------|
| What the hash is of | The text the sent bytes were rendered from. The resolver answers the bytes, the template name and the hash together, from one catalogue. Nothing looks the template up a second time, so an entry never names a text that a later commit brought |
| A direct configuration | Neither field, also for a member of a group |
| A reader in front of the resolver | It answers the name and the hash of the text it served, or neither field. It never answers those of the present template for bytes that came from another text. This binds the released text and the admission records of fleet-5, and the NetBox provider |
| Order | The `template.changed` entry enters the audit queue inside the critical section that publishes the catalogue. Entering the queue never waits, writes nothing to storage and takes no lock of the server. So the entry stands before every push and fetch of the new text |
| No text | An entry holds names, hashes, versions and counts. It never holds template text, a rendered line, a label value or a secret |
| Visibility | The existing rule. A `template.changed` entry names no device, so only a caller who may see every device reads the account. A restricted caller still reads the pushes of his own devices |

How a reader finds the account of a push:

1. `show fleet audit | limit device edge-01` gives the push or the fetch, with `template`, `text-hash` and the version.
2. `show fleet audit | limit type template.changed` gives the newest earlier entry with the same template and hash. Its actor is the account that brought that text.
3. The answer of the device is the next `config.ack` or `config.reject` of that device with the same version.

One answer has no version. A device that cannot read its baseline or the configuration it runs applies nothing and answers a refusal without a version (`refuseUncompared` in `internal/component/managed/client.go`). It does not join by version. The reader finds it by device and order: it is the next `config.reject` of that device after the push or the fetch, with outcome `rejected` and an empty version.

A device that was away gets no push. Its fetch at the reconnect names the same fields, so it is found in the same way.

Two limits follow:

- The account is that of the text. A device can also be sent another configuration because its group, its label or the template of its group changed. The template text is then not new, and the account of that commit is in the `config-commit` entry of `show audit`.
- A text that was edited while the hub was stopped has no `template.changed` entry, because no reload published it. The reader then finds no earlier entry with that hash.

The size of the trail matters too. It keeps the newest 10,000 entries by default. A change that reaches about 4,000 devices writes about 12,000 entries: a push, a fetch and an answer for each device. Such a change can push out its own `template.changed` entry, and the account is then no longer in the trail. `set bus hub audit max-entries <number>` raises the limit, up to 100,000. The guide says so.

**The account of a commit.** No reload carries an account today. `sourceaccess.CommitOrigin` already reaches the reload from every surface where an operator commits, and it holds the surface and the addresses. It gains the account that logged in. The account is a parameter of `RemoteCommitOrigin`, so no network surface can leave it out without saying so. It comes from the authenticated session, as the addresses do, and never from a header or from the account that opened the editor session. `prepareManagedReload` takes no context today and gains one: it reads the account from the context of the reload and puts it in the plan with the surface. A reload by signal carries an origin without an account (`sighupReload` attaches `LocalCommitOrigin`), so the actor is `system` when the account is empty, and not only when the origin is missing. The upload of a whole configuration on the web loses its origin today: `applyCommittedContent` hands the daemon's commit the text alone, with no context. Package 17 carries it through. The editor of an SSH session copies the address and the network instance from the origin of that session one by one (`cmd/ze/hub/session_factory.go`), so it must take the account in the same way. `ToVerifyOrigin` fills a public plugin message, and the account does not go there. The lockout check does not read it.

### Audit and doctor

The existing `config.fetch` entries record what each device then took. Today only a successful fetch adds one. A fetch answered without a configuration because the template does not render adds one with the existing outcome `error`. It names the reason, the template and the missing label or refused leaf (AC-8). The device record holds the reason and the problem text last recorded. An entry is added only when one of them changes. A repeat adds none, after a reconnect or a hub restart too, and an error in between does not change that. The session stays open, so it adds no pair of connect and disconnect entries. `TestTemplateRenderUndefinedVar` checks the entry and that a repeat adds none.

A device that waits has a warning of its own, `doctor-managed-config-waiting`, on the device.

On the hub, doctor gains one error code for a device whose assigned template cannot be rendered. It names the device, the template and the missing label or refused leaf, with the fix. One device gives one row and stops no other check.

### Changed-wire census

The managed wire gains one status of the fetch answer, `no-config`, with its reason, its text and a label name. Notice, ACK, hold, report and chain messages, and every answer that carries a configuration, keep their fields and meaning. Ze is not released, so the hub and the devices change together, and no path serves an older client. A direct configuration keeps its bytes and its version across the upgrade.

| Answer | Change |
|--------|--------|
| The four reads under "Commands" | New |
| `show fleet device`, `last-fetch-result` | One new value, `no-config` |
| `ze_managed_config_fetch_total` | One new `result` value, `no-config` |
| `show fleet devices`, `show fleet device` | One new column, `problem`. The other columns keep their names and meaning |
| `show fleet divergence`, list and detail | No new field. A template-only client now has a served version and a diff. `unreadable` and `diff-unavailable` can also carry a render failure |
| Support bundle, `config` module | The same document, with more secrets masked |
| `ze config dump`, `show config running`, `ze config diff` | The same document. The secrets inside a template source are masked, and nothing else changes |

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Hub config to template check | Two located validators, which `ValidateCustomSections` runs at every entry point | [ ] |
| Refused template to the start report | Four closed blocks, reported by `cmd/ze/hub/service_not_started.go` | [ ] |
| Hub to a device with no configuration to receive | The `no-config` answer, read by the running client and by the first start | [ ] |
| Environment and command line to the configuration tree | `isOverridableSchemaNode` refuses the two lists; the secret question looks inside a list | [ ] |
| Hub config to catalogue | `ExtractHubConfig` answers the model; the catalogue is built from it with `YANGSchema()` | [ ] |
| Template source to a display | Every row of "Every surface that prints a template" | [ ] |
| Catalogue to managed service | The resolver is the service's `ConfigReader` and second base reader | [ ] |
| Reload to devices | The plan names affected clients; publication notifies them | [ ] |
| Resolver to commands and doctor | Divergence, doctor and the new reads call the resolver | [ ] |

### Integration Points
- `ManagedServerConfig.ReadConfig` and `ReadBaseVersion`, installed in `cmd/ze/hub/managed_server.go`
- `ManagedListenerPlan`, `ApplyManagedListeners` and `NotifyConfigChanged`
- `CommitOrigin`, from each surface that commits to `prepareManagedReload`
- `ResolveFleetDeviceScope` for every command
- fleet-ui-2's three registration slots, for package 11 only

### Architectural Verification
- [ ] No bypassed layers (every reader of the served bytes calls the resolver)
- [ ] No unintended coupling (devices without templates unaffected; `internal/component/managed/hub` imports no plugin server, as `no_server_import_test.go` requires)
- [ ] No duplicated functionality (one parser, one serializer, one reader)
- [ ] Zero-copy preserved where applicable

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis | If wrong | Validated by | Status |
|----|-----------|-------|----------|--------------|--------|
| A-1 | A `$9$` value keeps its text through parse and print, so a render gives the same bytes each time | `encodeSecrets` in `internal/component/config/secret_text.go` | A template with a secret changes version at each render | `TestTemplateRenderDeterministic` | unvalidated |
| A-2 | The hash chain folds the bytes served and needs no change for rendered bytes | `internal/component/managed/hub/managed_chain.go` | The resync alarm fires on template devices | `TestTemplateDiffBase` | unvalidated |
| A-3 | Every entry point that accepts a hub configuration already runs `ValidateCustomSections` on its tree, directly or through the validator it is given | `loadConfig` in `internal/component/config/loader.go`, `internal/component/config/cli/cmd_validate.go`, `internal/component/cli/validator.go`, `internal/component/cli/editor_commit.go`, `internal/component/cli/editor_commands.go` | One surface accepts a template that another refuses | `fleet-template-refused.ci`, `TestTemplateCheckEntryPoints` | unvalidated |
| A-4 | `YANGSchema()` answers the schema the full parse used, external plugin modules included | `parseTreeWithYANG` in `internal/component/config/loader.go`, and `YANGSchema` in `internal/component/config/yang_schema.go` | A template with a plugin's statement passes the commit and fails to render or to be masked | `TestTemplatePluginStatement` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A label value adds a statement to a device's configuration | `TestTemplateValueCannotAddStatement` fails | The value is placed inside one token after quoting is decoded |
| R-2 | A reader keeps reading `client-<name>.conf` and disagrees with the resolver | Fetch, divergence and doctor name different versions | The reader table under "Resolver and catalogue", and the "One reader" review check |
| R-3 | Preparing a reload is slow when one template serves 4,096 devices | The measurement package 7 records | Only clients whose inputs changed are rendered, outside the server lock |
| R-4 | A release that changes the schema or the serializer changes rendered versions once | Template devices fetch again after a hub upgrade | Each device takes one full replay; the documentation says so |
| R-5 | A new hub build refuses a statement of a template, and the devices of that template get no new configuration until it is corrected | The log and `ze doctor` name the template under `doctor-service-not-started` after the upgrade | `ze config validate` with the new build before the upgrade. The hub and every other service run, and the devices keep their active configuration |
| R-11 | An operator corrects a refused template in a confirmed commit that also changes access to the hub, loses access, and the automatic revert is refused | The confirm window stays open after its deadline | Advice in the published pages: a plain commit of its own for the template. Way out: `commit accept`, or a restart. Item 7 of `plan/release/fixes/spec-daemon-runtime-one-off-defects-4-hub-runtime.md` removes the cause |
| R-12 | A device keeps a `problem` whose cause is gone | The reload half of `TestTemplateRefusedAtStart` fails | The reload compares the refusals of each client, and not the texts alone |
| R-6 | A surface added later prints a template source without the mask | A secret leaf inside a source appears on it | The mask is in the walk every tree display uses; the surface table and its review check cover the rest |
| R-7 | A closed block is reported at start, but the catalogue serves its template, or the reverse | `TestTemplateRefusedAtStart` fails | Both call the same two check functions |
| R-8 | A later report of an override prints a value that holds a secret | `TestOverrideListValueHidden` fails | One question, asked of the schema node, decides for every report |
| R-9 | A device waits without a configuration and nobody sees it | The `problem` or the source `none` in `show fleet assignment` on the hub, and the warning on the device | Both reports name the fix |
| R-10 | A later change makes a session that fails early reset the backoff, and the device connects about once a second | `TestBackoffResetsOnAnsweredFetch` fails | One place resets it, where the first answer arrives |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|---|--------------|------|
| Config with template and group assignment | -> | Template stored, group linked | `test/managed/fleet-template-fetch.ci` |
| Device in group sends config-fetch | -> | Template rendered with device vars | `test/managed/fleet-template-fetch.ci` |
| Template source edited | -> | config-changed sent to group members | `test/managed/fleet-template-change.ci` |
| Template committed by a logged-in account | -> | The account in `CommitOrigin`, the `template.changed` entry, and the template and hash in each push and fetch entry | `test/managed/fleet-template-audit.ci` |
| Device with direct blob (no group) | -> | Blob returned as before | `test/managed/fleet-template-fetch.ci` |
| `update fleet divergence name <device> adopt` on a template device | -> | Direct override for one device | `test/managed/fleet-template-adopt.ci` |
| `show fleet template`, `show fleet group`, `show fleet assignment`, `show fleet device config` | -> | Command handlers | `test/managed/fleet-template-show.ci` |
| `ze config validate` with a malformed template | -> | The registered template check | `test/managed/fleet-template-refused.ci` |
| Hub start with a refused template | -> | Closed block, start report, and the `problem` of its devices | `test/managed/fleet-template-start.ci` |
| Restart, or `commit accept`, after a confirmed commit that corrects a refused template | -> | The notice at the confirmed commit; the start's closed block after the boot revert; the correction kept by the accept | `test/managed/fleet-template-confirm.ci` |
| Hub start with an environment variable that names the template list | -> | `isOverridableSchemaNode` and the hidden value | `test/managed/fleet-template-start.ci` |
| `ze start` and `ze` with an option that names the template list | -> | The refusal of `LookupCLIConfigFlag` | `test/managed/fleet-template-start.ci` |
| A running device whose template is refused, and one with nothing assigned, connect | -> | The branch of `handleRequest` and the client session that waits | `test/managed/fleet-template-wait.ci` |
| First start of a device whose template is refused | -> | The wait in `cmdStartManaged` | `test/managed/fleet-template-first-start.ci` |
| Web form that shows a template of several lines | -> | The multi-line field and the handlers behind it | `internal/component/web/secret_test.go` |
| `ze config dump`, `show config running` and the support bundle on a hub whose template holds a secret | -> | The template mask in each surface | `test/managed/fleet-template-mask.ci` |
| `show fleet devices` with one device whose label is missing | -> | `registrySnapshot` and the `problem` column | `test/managed/fleet-template-problem.ci` |
| A query and a Tab press by a caller who may see one of two devices | -> | `ResolveFleetDeviceScope` in each handler, and the name kind of each key | `internal/component/managed/cmd_templates_test.go` checks rows, counts, the unknown-name refusal and that completion offers neither name |
| Normal web build with fleet-ui-2's new part registry, sample build, and build without operational template registration | -> | The three real adapter registrations, sample alternatives and unavailable fallback | `internal/component/web/fleetui/templates/source_test.go` checks compiled configurations plus the actual callable parts. |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | YANG config with `bus { hub { template edge-default { source "..."; } } }` | Template parsed and stored |
| AC-2 | Template with `{{.DeviceName}}` and device "edge-01" fetches config | Config contains literal "edge-01" at substitution point |
| AC-3 | Template with `{{.Labels.site}}` and device label site=london | Config contains "london" at substitution point |
| AC-4 | Group "region-west" with template "edge-default" | Every member without a direct configuration receives its rendered template through config-fetch |
| AC-5 | Device not in any group, has direct config blob | Blob returned as before (no template rendering) |
| AC-6 | Device in group but also has direct config blob | Direct blob takes precedence over template |
| AC-7 | The hub commits a template edit with connected and offline group members, including one with a direct override | Connected members whose effective bytes changed receive `config-changed`. The offline member receives the new version on reconnect, subject to its existing local-edit hold. The override still serves its own bytes and receives no template-change notification. |
| AC-8 | Template with undefined variable (label not set on device) | The hub answers the config-fetch with "no configuration for you now", which identifies the missing variable, and records the rendering failure. The client keeps its active configuration. (Proposed on 2026-12-27, from the main session's decision that this is an answer and not an error. Before that date: "The hub returns an error on config-fetch identifying the missing variable and records the rendering failure. The client keeps its active configuration.") |
| AC-9 | `show fleet template` CLI (spelled `show fleet templates` before 2026-12-26; the singular follows the 2026-12-14 command ruling) | Lists all templates with usage count (how many groups/devices) |
| AC-10 | `show fleet group` CLI (spelled `show fleet groups` before 2026-12-26, same ruling) | Lists all groups with member count and assigned template |
| AC-11 | Two devices produce identical rendered bytes, or a template includes a device-specific value | Identical output yields the same version. A device name substitution that changes the bytes changes the version. |
| AC-12 | Two listener entries for the same client disagree on group; a reference names a missing template; or a malformed template is committed | Validate, commit and reload refuse the whole text, keep the previously promoted versions and emit no notice. At start the text is left untouched, and the hub and every other service start. Only the devices that use the refused template, the group that names a missing template, or the client whose group is missing or disagrees get no configuration from a template. Each has a `problem`, and the log and `ze doctor` report the refusal with its fix, under `doctor-service-not-started`. (Proposed on 2026-12-27, from the main session's decision that a router keeps its networking. Before that date: "Validate/reload/start refuse consistently, keep the previously promoted versions and emit no notice. At start the refused text is left untouched and the last configuration that ran is started") |
| AC-13 | An offline member with a held local edit gets a new template, direct override or group assignment | Registry and divergence diff report the new effective version. A stale pinned revert is refused. An authorized adopt writes the one device's direct override and leaves other members unchanged. Store-only and daemon answers agree. |
| AC-14 | A restricted caller inspects assignments, config, groups and templates through CLI or a fleet page | All command surfaces and three parts answer the same visible facts. Denied devices do not contribute to counts or expose bytes. A direct override changes effective usage while preserving the declared group. |
| AC-15 | A label value holds a quote, a brace, a semicolon or a whole statement | The value appears whole inside the one leaf that names the label. No other statement of the rendered configuration changes |
| AC-16 | The same template, group, labels and name are rendered twice, and again after a hub restart, with a `$9$` secret in the template | The bytes and the version are the same each time. A template with a clear secret, or a placeholder in a secret leaf, is refused with the leaf named and `ze secret encode` in the fix |
| AC-17 | A template device at the previous rendered version fetches after a template edit; another fetches after a hub restart | The first, whose version is the previous catalogue's render, gets a diff when `ComputeDiff` finds one worth sending, and the folds match on both sides. The second gets a full replay. Neither raises the resync alarm |
| AC-18 | A template device's held edit was adopted; its direct file is then removed with the hub stopped, and the hub starts | The device is served its template's rendered configuration again, under its unchanged group |
| AC-19 | A template names an unknown placeholder, puts a placeholder in a statement name, or holds a statement the hub's schema does not know | The commit is refused with the template, the line and the fix |
| AC-20 | An operator displays a hub configuration whose template source holds a `$9$` secret on a surface that masks secrets | The secret inside the source is masked and the rest of the source is readable. Committing the masked text back is refused |
| AC-21 | One device's template cannot be rendered, and the hub serves other devices | `show fleet devices`, `show fleet health`, `show fleet assignment`, `show fleet divergence` and doctor answer for every device. The one that fails has no hub version and a `problem` that names the template, the reason and the fix, and it is never `in-sync`. A reload that touches it still notifies the others. Its revert is refused with the problem, and its adopt works. That device stays connected and its health stays current (AC-27) |
| AC-22 | A template holds a `ze:ephemeral` leaf, a `ze:bcrypt` leaf with clear text or a placeholder, or a leaf that is itself a template source | Validate and commit refuse it, with the template, the line and the fix. No render ever drops a statement the template holds |
| AC-23 | A hub configuration with a secret in a template source, an interface with a `source` leaf, and a `ze:sensitive` leaf whose name the support list lacks, is printed by the support bundle, both JSON modes of `ze config dump`, the offline inspection route, `show config running` and `ze config diff` | Each surface prints what "Every surface that prints a template" states for its mode. The rest of the source and the interface's `source` leaf are readable. Every leaf masked today stays masked, and the support bundle also masks the leaf its list lacks |
| AC-24 | Only the hub's schema or build changes, and the hub restarts | Each device keeps its active configuration. One whose render is unchanged is answered as current; one whose render changed takes one full replay and raises no resync alarm. A template the new build refuses is named, and the start follows "Hub upgrade" |
| AC-25 | A template source with a secret is typed on a command line, or refused by validate, the CLI or the web | No refusal, history, accounting, audit, transcript or log line quotes the source. A line whose verb is misspelled keeps the limit "Records of a typed line" states |
| AC-26 | An environment variable or a command-line option replaces a list that holds a sensitive leaf, or names the template list or the group list | No log line, stored record, finding, doctor row or refusal prints the value. The template list and the group list keep what the configuration holds, and the report says to write the template or the group there. An option is refused before and after `start`, with `=` and with a separate value, for either list, for one entry and for a leaf of an entry. The refusal names the option and where to write the setting. An unknown option that only looks like one prints what "Overrides" states |
| AC-27 | A running device connects while its template is refused, or while it has no direct file and no template. It holds a local edit. Later the template is corrected, or one is assigned | It stays in one session, keeps its configuration, reports its health, and its edit can be adopted. Its log and its doctor say why it waits. For the refused template the fleet audit trail gains one entry for each reason and problem, and none for a repeat, a reconnect or a hub restart. With nothing assigned the trail gains none. The device is offered the configuration in the same session once the hub has one, subject to its local-edit hold |
| AC-28 | First start of a device whose template is refused, and of a device with nothing assigned | `ze start` says why it waits, stays in the session and writes no configuration. It starts with the configuration once the hub has one |
| AC-29 | A session ends before its first fetch is answered, again and again | The wait before each new connection doubles, up to 60 seconds. It resets after a session whose first fetch was answered |
| AC-30 | A template of several lines, and one of 64 KiB, is shown in a web form and submitted untouched, or edited | Untouched, the stored source keeps every byte. Edited, the stored source keeps the line breaks the operator typed |
| AC-31 | A hub started with a refused template. `commit confirmed` corrects it, and its window is still open. Then Ze is restarted; or, in a second run, the owner types `commit accept` | At the confirmed commit the report is cleared, and the devices that wait are offered their configuration in the same session. Restart: Ze runs the earlier text again, the hub and every other service start, the template is left out and reported as at the first start, and its devices have the same `problem` and keep the configuration they run. Accept: the correction stays, the window closes, and the next commit is accepted |
| AC-32 | A reload ends a device's refusal and leaves its template source, its group and its labels as they were: another entry is removed from a list past its bound, or only the later of two disagreeing server blocks is corrected | The device's `problem` goes, it is notified, and it is offered its configuration in the session in which it waits. A device with a direct file gets no notice. Where the reload only changes the reason, the hub shows the new `problem` at once and sends no notice |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestTemplatePlaceholderToken` | `internal/component/config/template_text_test.go` | A placeholder in a bare word and in a quoted string; ordinary parsing unchanged without the option | |
| `TestTemplatePlaceholderStatementNameRefused` | `internal/component/config/template_text_test.go` | AC-19 position and unknown names | |
| `TestTemplateValueCannotAddStatement` | `internal/component/config/template_text_test.go` | AC-15 | |
| `TestTemplateClearSecretRefused` | `internal/component/config/template_text_test.go` | AC-16 refusal | |
| `TestTemplateSourceMasked` | `internal/component/config/mask_template_test.go` | AC-20 | |
| `TestExtractHubTemplates` | `internal/component/config/loader_extract_template_test.go` | AC-1, leafrefs, bounds | |
| `TestFirstPassAcceptsHubTemplate` | `internal/component/config/loader_extract_template_test.go` | A template holding statements outside the plugin-only schema passes the first pass and is checked by the full parse | |
| `TestTemplateSourceMaskedByPath` | `internal/component/config/mask_template_test.go` | AC-20 for command echo, refusals and the commit guard | |
| `TestExtractHubGroupDisagreement` | `internal/component/config/loader_extract_template_test.go` | AC-12: the model check refuses a group disagreement, a missing template and a missing group, and names the block; a strict load refuses the text; `ExtractHubConfig` returns no error for them | |
| `TestTemplateStartKeepsHub` | `internal/component/config/loader_extract_template_test.go` | AC-12 at start: a refused source, a missing template, a missing group, a disagreement, a refused template name, a refused group name and an entry past a bound each leave out that block alone; the server block and the other clients stay | |
| `TestOverrideListValueHidden` | `internal/component/config/config_path_override_test.go` | AC-26: the log line, the record, the finding and its reason hide the value of a list, a nested list and a container that hold a secret | |
| `TestOverrideNoOverrideList` | `internal/component/config/config_path_override_test.go` | AC-26: the template and group lists are not changed, and the finding says where to write them | |
| `TestOverrideSchemaErrorIsLogged` | `internal/component/config/config_path_override_test.go` | AC-26: a linked schema that cannot be read is logged by the three entry points, and nothing is applied | |
| `TestCLIOverrideRefusalHidesValue` | `cmd/ze/cli_auto_flags_test.go` | AC-26: the refusal of an option names the option and not its value, for a list, a secret leaf and a value that starts with a dash | |
| `TestCrossLayerOverrideHidesSecretPath` | `internal/core/env/cli_layer_test.go` | AC-26: the record of an option that replaces an environment variable hides the value of a secret configuration path | |
| `TestTemplateRender` | `internal/component/managed/hub/managed_template_test.go` | Basic variable substitution (AC-2) | |
| `TestTemplateRenderLabels` | `internal/component/managed/hub/managed_template_test.go` | Label variable substitution (AC-3) | |
| `TestTemplateRenderUndefinedVar` | `internal/component/managed/hub/managed_template_test.go` | Graceful failure on missing variable (AC-8) | |
| `TestTemplateRenderDeterministic` | `internal/component/managed/hub/managed_template_test.go` | AC-11, AC-16 across two catalogues built from the same configuration | |
| `TestTemplateAwareConfigReader` | `internal/component/managed/hub/managed_template_test.go` | The reader returns rendered config for a group member (AC-4) | |
| `TestTemplateAwareConfigReaderDirectBlob` | `internal/component/managed/hub/managed_template_test.go` | A direct blob wins with and without a group assignment. A read error propagates even if a template is available. (AC-5, AC-6) | |
| `TestTemplateDiffBase` | `internal/component/managed/hub/managed_template_test.go` | AC-17, both cases, with the folds compared | |
| `TestTemplateChangeNotification` | `internal/component/managed/hub/managed_template_test.go` | Template edit notifies affected group members only (AC-7) | |
| `TestTemplateRejectedCandidateSilent` | `internal/component/managed/hub/managed_template_test.go` | A dropped plan publishes nothing and sends no notice (AC-12) | |
| `TestTemplateRefusedAtStart` | `internal/component/managed/hub/managed_template_test.go` | AC-12, AC-24: the catalogue gives a `problem` to exactly the devices the start report concerns; a direct configuration is still served; an accepted reload clears the problem and notifies. Reload half, AC-32: with source, group and labels equal, another template and another group are removed from a list past its bound, and the later of two disagreeing server blocks is corrected; the template a group names is replaced, or a missing one is added; a missing group is added; a client is removed and declared again; one with a direct file gets no notice; a changed reason gives the new `problem` and no notice; a client whose inputs are equal is neither rendered nor marked | |
| `TestTemplateReloadRace` | `internal/component/managed/hub/managed_template_test.go` | A fetch, a direct write and a publication at once never cache an old version | |
| `TestTemplateRevertVoided` | `internal/component/managed/cmd_divergence_template_test.go` | AC-13 stale revert refused and voided | |
| `TestTemplateAdoptOneDevice` | `internal/component/managed/cmd_divergence_template_test.go` | AC-13 adopt, other members unchanged | |
| `TestTemplateDivergenceStoreOnly` | `internal/component/managed/cmd_divergence_template_test.go` | AC-13 stopped hub and daemon answers agree | |
| `TestDoctorTemplateRenderFailure` | `internal/component/managed/doctor_template_test.go` | The doctor code names device, template and label | |
| `TestFleetTemplateRows`, `TestFleetGroupRows`, `TestFleetAssignmentRows` | `internal/component/managed/cmd_templates_test.go` | AC-9, AC-10, and AC-14 rows and counts for permit-all, per-name allow and deny | |
| `TestFleetDeviceConfigAuthorization` | `internal/component/managed/cmd_templates_test.go` | AC-14 raw text refused for read-only and for a caller with no `config set` | |
| `TestTemplateEphemeralRefused`, `TestTemplateBcryptRefused`, `TestTemplateNestedRefused` | `internal/component/config/template_text_test.go` | AC-22, each with the line and the fix | |
| `TestTemplatePluginStatement` | `internal/component/config/template_text_test.go` | A-4: a statement of a joined external module is checked, rendered and masked | |
| `TestTemplateMaskModes` | `internal/component/config/mask_template_test.go` | The three modes; a `$9$` word in a comment; every line kept; a source that cannot be read is hidden whole | |
| `TestTemplateMaskOtherSourceLeaf` | `internal/component/config/mask_template_test.go` | AC-23: the interface `source` leaf is readable, and `SecretKeys` and `SensitiveKeys` hold the same names as before | |
| `TestTemplateRefusalHidesSource` | `internal/component/config/mask_template_test.go` | AC-25: `leafSubject`, `DisplayMessageAtPath` and `DisplayCommand` never quote the source, and a misspelled verb gives the recorded result | |
| `TestTemplateChangedSecretReported` | `internal/component/config/mask_template_test.go` | `ChangedSecretPaths` reports two sources that differ only in a hidden secret | |
| `TestTemplateCheckEntryPoints` | `internal/component/cli/template_check_test.go` | A-3: the validator and each commit path refuse the same template; the recovery view still opens it | |
| `TestSanitizeTemplateSource`, `TestSanitizeKeepsNameMask` | `internal/component/support/sanitize_test.go` | AC-23: source masked, an unlisted sensitive leaf masked, all 14 names still masked | |
| `TestDumpTemplateSource` | `internal/component/config/cli/cmd_dump_test.go` | AC-23: default, strip and text form | |
| `TestInspectRouteTemplateSource` | `internal/component/config/cli/inspect_route_test.go` | AC-23: the route prints the daemon's document in both modes, and the offline answer is the same | |
| `TestRunningTemplateSource` | `internal/component/config/cli/running_rpc_test.go` | AC-23: whole view and the single value | |
| `TestDiffTemplateSource` | `internal/component/config/infra/diff_test.go` | AC-23: both sides masked; a change of a hidden secret alone is still an entry | |
| `TestGNMITemplateSource` | `internal/component/config/mask_template_test.go` | `SecretValueAtPath` and `EncodeSecrets` keep `$9$` and hide a clear secret and a hash; also in a tree where no leaf has the name of a sensitive leaf, so `encodeSecrets` returns early; the tree given is unchanged | |
| `TestTemplateSourcePrintedAsStored` | `internal/component/config/mask_template_test.go` | AC-20: `Serialize`, `SerializeSet` and `SerializeSetWithMeta` keep every byte of a source that holds a hash and a `$9$` value, with and without another sensitive leaf in the tree | |
| `TestWebTemplateSourceForm` | `internal/component/web/secret_test.go` | An untouched masked source keeps the stored one; an edited one that holds a placeholder is refused | |
| `TestRegistrySnapshotTemplateFailure` | `internal/component/managed/hub/managed_registry_versions_test.go` | AC-21: one problem, the other devices answered, the failure cached on its generation; a storage failure still refuses | |
| `TestTemplateNoticeOneFailure` | `internal/component/managed/hub/managed_template_test.go` | AC-21: the reload goes on, the others are notified, the failing one is logged | |
| `TestTemplateSchemaChange` | `internal/component/managed/hub/managed_template_test.go` | AC-24: two schemas, same and changed render, one full replay, no alarm | |
| `TestDeviceRowProblem` | `internal/component/managed/cmd_devices_test.go` | AC-21: `problem`, empty version, `config-state` | |
| `TestFleetHealthTemplateFailure` | `internal/component/managed/cmd_reports_test.go` | AC-21: every health row answered | |
| `TestDivergenceTemplateFailure` | `internal/component/managed/cmd_divergence_template_test.go` | AC-21: list, detail, refused revert and working adopt | |
| `TestConfigFetchNoConfigRoundTrip` | `pkg/fleet/envelope_test.go` | AC-8, AC-27: the status, the reason, the text and the label survive the wire, and an answer that carries a configuration has the same bytes as before | |
| `TestClientWaitsInSession` | `internal/component/managed/client_wait_test.go` | AC-27: one session for each reason, an unknown reason included; the active configuration stays, no acknowledgement is sent, reports and heartbeat run, and the next notice fetches, one that arrives before the answer included | |
| `TestClientWaitUploadsHeld` | `internal/component/managed/client_wait_test.go` | AC-27: the held edit is uploaded, and not a second time when the hub names it as held | |
| `TestClientWaitWarningOnce` | `internal/component/managed/client_wait_test.go` | AC-27: one log line and one warning for each reason; cleared by another answer and at the end of the session | |
| `TestClientWaitNoResync` | `internal/component/managed/client_wait_test.go` | AC-27: a chain mismatch while it waits starts no resync and records no drift | |
| `TestBackoffResetsOnAnsweredFetch` | `internal/component/managed/reconnect_test.go` | AC-29: each row of the backoff table | |
| `TestTemplateNoConfigAnswer` | `internal/component/managed/hub/managed_template_test.go` | AC-8, AC-27: the answer, the stored result and the metric for both reasons; a storage failure stays an error; one audit entry for each reason and problem, kept over an error and a restart, and none for `nothing-assigned` | |
| `TestTemplateEndsTheWait` | `internal/component/managed/hub/managed_template_test.go` | AC-27: a publication, a direct file and an adopt each notify a device that waits | |
| `TestTemplatePushAuditJoins` | `internal/component/managed/hub/managed_template_test.go` | AC-4 of the umbrella. One account changes the template of a group of two connected devices. Starting from the push entry of either device, the reader finds that account by template and hash, and the device's answer by version; one device applies and one refuses. The `template.changed` entry has a lower sequence number than both pushes. A third device was away: its fetch entry gives the same account. A device with a direct file has neither field. A second change by another account gives another hash, and the first push still leads to the first account. A template with a secret leaf: no entry holds any part of its text | |
| `TestManagedReloadCarriesAccount` | `cmd/ze/hub/managed_server_test.go` | The account and the surface of the commit reach the `template.changed` entry; a reload without an origin, and one whose origin has no account, such as a SIGHUP, give the actor `system` | |
| `TestRemoteCommitOriginAccount` | `internal/core/sourceaccess/commit_guard_test.go` | The account is kept over each `With` function, and the lockout verdict is the same with and without it | |
| `TestWebCommitOriginCarriesLocalAddr`, `TestSSHCommitOriginCarriesLocalAddr`, `TestRESTCommitOriginCarriesLocalAddr`, `TestGRPCCommitOriginCarriesLocalAddr`, `TestSurfaceCommitOriginPlumbing`, `TestExecuteCarriesLocalAddr`, `TestSessionEditorCommitCarriesLocalAddr`, `TestCommandCommitOriginCarriesLocalAddr` | the test files of web, SSH, REST, gRPC, gNMI, the API engine, the hub session and the store commands | Extended: each surface also passes the account that logged in | |
| `TestFirstStartWaits` | `cmd/ze/ze_core_start_bootstrap_test.go` | AC-28: both reasons, the root stored before the wait, a second connection, the stop signal, and nothing written | |
| `TestTemplateNameRule` | `internal/component/config/loader_extract_template_test.go` | AC-12: the name rule for templates and groups, at 1, 64 and 65 characters and for each refused character class | |
| `TestCompareAtTemplateLeaf` | `internal/component/cli/editor_mask_test.go` | AC-20: a compare at the leaf itself reports a changed hidden secret | |
| `TestLookupMarkedListRefused` | `internal/component/config/config_path_override_test.go` | AC-26: the list, an entry, a leaf of an entry and the `--no-` form are refused; an unmarked list and a look-alike are not | |
| `TestCLIOverrideMarkedList` | `cmd/ze/cli_auto_flags_test.go` | AC-26: before and after `start`, with `=` and with a separate value, and a look-alike. For a refused option in both value forms, `shouldDeferCrashlogForRootStart` still answers true for root, and `startConfigPath` never takes the value as a path | |
| `TestWebTemplateMultiLine` | `internal/component/web/secret_test.go` | AC-30: the detail panel, the configuration view and the add form; CRLF, a first empty line and 64 KiB | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `fleet-template-fetch` | `test/managed/fleet-template-fetch.ci` | Device in group gets rendered config; direct blob device gets blob; a restart gives the same version | |
| `fleet-template-change` | `test/managed/fleet-template-change.ci` | Template edit triggers config-changed, device re-fetches | |
| `fleet-template-audit` | `test/managed/fleet-template-audit.ci` | A logged-in operator changes the template of a group of two devices. `show fleet audit` leads from the push of one device to the operator's account, and shows what each device answered (AC-4 of the umbrella) | |
| `fleet-template-refused` | `test/managed/fleet-template-refused.ci` | Validate and commit refuse a malformed template and a group disagreement; served versions stay | |
| `fleet-template-adopt` | `test/managed/fleet-template-adopt.ci` | A held edit on a template device is adopted; removing the direct file returns it to the template (AC-13, AC-18) | |
| `fleet-template-show` | `test/managed/fleet-template-show.ci` | The four reads, their default selector and the refusal of raw text to a read-only user | |
| `fleet-template-mask` | `test/managed/fleet-template-mask.ci` | An operator dumps, shows the running configuration of, and bundles a hub whose template holds a secret: the secret is hidden, the rest is readable (AC-20, AC-23) | |
| `fleet-template-problem` | `test/managed/fleet-template-problem.ci` | One device lacks a label: the device list and doctor name it and its fix, and the other device still fetches (AC-8, AC-21) | |
| `fleet-template-start` | `test/managed/fleet-template-start.ci` | A hub starts with one refused template and one good one, and an environment variable that names the template list: the hub runs, the good template serves its device, the other device has a `problem`, the log and doctor name the refused template, and no output holds the value of the variable. A start with an option that names the list is refused in each form, and no output holds its value (AC-12, AC-26) | |
| `fleet-template-wait` | `test/managed/fleet-template-wait.ci` | A device with a local edit connects while its template is refused: one session, health reported, the warning on the device, one audit entry. Its edit is adopted. A second device has nothing assigned, waits the same way, and gets its configuration when a template is assigned (AC-8, AC-27) | |
| `fleet-template-first-start` | `test/managed/fleet-template-first-start.ci` | `ze start` on a new device whose template is refused says why it waits, and starts once the template is corrected (AC-28) | |
| `fleet-template-confirm` | `test/managed/fleet-template-confirm.ci` | A hub starts with a refused template, and `commit confirmed` corrects it with a window long enough for the test. The device that waits gets its configuration at that commit. First run: a restart inside the window brings back the earlier text, the report and the `problem`, and the device keeps what it runs. Second run: `commit accept` keeps the correction and closes the window (AC-31). The test says nothing about the deadline or `commit abort`, which item 7 of `plan/release/fixes/spec-daemon-runtime-one-off-defects-4-hub-runtime.md` changes | |

## Files to Modify
- `internal/component/config/tokenizer.go` and `internal/component/config/parser.go` -- the placeholder option, off for every existing caller
- `internal/component/config/yang/coreyang/ze-extensions.yang`, `internal/component/config/schema.go` and `internal/component/config/yang_schema.go` -- the `ze:config-template` extension and its flag on the leaf, and the `ze:no-override` extension and its flag on the list
- `internal/component/config/config_path_override.go` -- refuse the marked lists, and hide the value and the reason for a node that holds a secret at any depth (package 13)
- `internal/core/env/cli_layer.go` and `cmd/ze/ze_core_dispatch.go` -- the option's secret mark reaches the record, and a refusal names the option without its value (package 13)
- `internal/component/config/register_bus.go` -- register the source check (package 12) and the model check (package 4)
- `internal/component/managed/register.go` -- register the four closed blocks (package 4)
- `pkg/fleet/envelope.go` and `pkg/fleet/envelope_test.go` -- the `no-config` status of a fetch answer, with its reason, its text and the label name (package 14)
- `internal/component/managed/client.go` -- the session goes on after that answer, and the backoff resets at the first answered fetch (package 14)
- `internal/component/managed/handler.go` and `internal/component/managed/register_doctor_codes.go` -- raise, clear and declare the warning `doctor-managed-config-waiting` (package 14)
- `internal/component/managed/reconnect_test.go` -- each row of the backoff table (package 14)
- `cmd/ze/ze_core_start.go` and `cmd/ze/ze_core_start_bootstrap_test.go` -- a first start that waits (package 15), and the refusal of an option after `start` (package 13)
- `internal/component/cli/editor_mask.go` and `internal/component/cli/editor_mask_test.go` -- a compare at the template leaf itself reports a changed secret (package 2)
- `internal/component/web/field_input.go`, `internal/component/web/fragment.go`, `internal/component/web/handler_config_leaf.go`, `internal/component/web/config_leaf_input.templ` and `internal/component/web/component_add_form_overlay.templ` -- the multi-line field and the larger body bound (package 16)
- `internal/component/config/mask.go`, `internal/component/config/leaf_value.go` and `internal/component/config/secret_text.go` -- the template mask in the walk, by path, in refusals, in the changed-secret report, in the gNMI form (a pass of its own in `EncodeSecrets`, after the early exit of `encodeSecrets`) and in the commit guard (a function beside `RejectMaskedSecretLeaves`, which no load calls, so `loader.go` does not change for it)
- `internal/component/config/serialize.go` and `internal/component/config/serialize_set.go` -- the three printers call the step without the template mask (package 2)
- `cmd/ze/ze_core_start_drop.go` -- a refused option is stepped over, so the crash directory is still created after the privilege drop (package 13)
- `internal/component/config/cli/cmd_validate.go`, `internal/component/cli/validator.go`, `internal/component/cli/editor_commit.go` and `internal/component/cli/editor_commands.go` -- ask the guard for template sources too
- `internal/component/support/support.go` and `internal/component/support/sanitize.go` -- mask by the schema first, then by name
- `internal/component/config/cli/cmd_dump.go`, `internal/component/config/cli/running_rpc.go` and `internal/component/config/infra/diff.go` -- mask a template source in each mode. `internal/component/config/cli/inspect_route.go` needs no change, and its test is extended
- `internal/component/web/secret.go`, `internal/component/web/editor.go` and `internal/component/web/handler_config_form.go` -- a masked source that comes back untouched, compared after the form's own trim and with its line endings as LF, and one that was edited (package 16)
- `internal/component/web/handler_config_entry.go` -- the add form refuses a source that holds a display placeholder before it creates the entry (package 16)
- `internal/component/support/sanitize_test.go`, `internal/component/config/cli/cmd_dump_test.go`, `internal/component/config/cli/inspect_route_test.go`, `internal/component/config/cli/running_rpc_test.go`, `internal/component/config/infra/diff_test.go`, `internal/component/web/secret_test.go`, `internal/component/managed/cmd_devices_test.go`, `internal/component/managed/cmd_reports_test.go`, `internal/component/managed/hub/managed_registry_versions_test.go`, `internal/component/config/config_path_override_test.go`, `cmd/ze/cli_auto_flags_test.go` and `internal/core/env/cli_layer_test.go` -- the tests named under "Unit Tests"
- `internal/component/config/loader_extract.go` and `internal/component/plugin/types.go` -- read templates, groups and per-client assignments without refusing them, and the model check as a function of its own. The signature of `ExtractHubConfig` stays
- `internal/component/plugin/yang/ze-plugin-conf.yang` -- template and group lists and the client group leaf
- `internal/component/managed/hub/managed.go` and `internal/component/managed/hub/managed_chain.go` -- read the resolver, and ask it for a diff base
- `internal/component/managed/hub/managed_apply.go` and `internal/component/managed/hub/managed_serve.go` -- carry the catalogue in the plan, publish it, notify affected clients (package 7). `handleRequest` in the second one answers `no-config` in a branch of its own (package 5)
- `internal/component/managed/hub/managed_registry_versions.go` and `internal/component/managed/hub/managed_registry.go` -- cache effective versions for devices with no direct file, carry the problem of a device that cannot be rendered, and store the result `no-config` with its reason and problem text
- `internal/component/managed/cmd_devices.go` -- the `problem` column
- `internal/component/managed/hub/audit.go` and `internal/component/managed/hub/doctor_codes.go` -- the audit type and the doctor code
- `internal/component/managed/hub/managed.go` and `internal/component/managed/hub/managed_serve.go` also name the template and its hash: in the `config.fetch` entry (package 5) and in the `config.push` entry of `pushConfigChanged` (package 7)
- `cmd/ze/hub/managed_server.go` and `cmd/ze/hub/main_reload.go` -- install the resolver, prepare and publish the catalogue, and hand the account of the commit to the plan
- `cmd/ze/hub/managed_server_test.go` -- `TestManagedReloadCarriesAccount` (package 7)
- `internal/core/sourceaccess/commit_guard.go` and `internal/core/sourceaccess/commit_guard_test.go` -- the account in `CommitOrigin`, a parameter of `RemoteCommitOrigin` (package 17)
- `cmd/ze/hub/session_factory.go`, `cmd/ze/hub/config_upload.go`, `internal/component/gnmi/set.go`, `internal/component/config/storage/cli/data_rpc.go`, `internal/component/config/cli/artifact_restore.go`, `internal/component/web/handler_config_transfer.go`, `internal/component/web/editor_commit_window.go`, `internal/component/web/cli_terminal.go`, `internal/component/cli/model.go`, `internal/component/ssh/ssh.go`, `internal/component/api/rest/server.go`, `internal/component/api/grpc/server.go` and `internal/component/api/engine.go` -- every caller of `RemoteCommitOrigin` passes the account it authenticated, and an empty one where it has no session. The tests that call it, and the per-surface tests named under "Unit Tests", change with them (package 17)
- `cmd/ze/hub/confirm_window_test.go` -- `TestRevertToRefusedTemplate`, added here only when item 7 of `plan/release/fixes/spec-daemon-runtime-one-off-defects-4-hub-runtime.md` is done before package 7 ("A confirmed commit that corrects it")
- `internal/component/managed/cmd_divergence.go`, `internal/component/managed/cmd_divergence_show.go` and `internal/component/managed/doctor.go` -- read effective bytes
- `internal/component/managed/register.go`, `internal/component/managed/limit_keys.go` and `internal/component/managed/yang/ze-managed-cmd.yang` -- the four reads
- `docs/architecture/config/tokenizer.md` -- the token list gains the placeholder option (package 1)
- `docs/architecture/config/yang-config-design.md` -- its extension table says it holds every extension, so it gains `ze:config-template` and `ze:no-override` (package 1)
- `docs/architecture/config/environment.md` -- the two lists no override can replace, and what a report of an override hides (package 13)
- `docs/architecture/config/syntax.md` -- template, group and the client's `group` leaf, beside "Managed device labels" (package 4)
- `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` -- the template mask, by path and in the commit guard (package 2); the map-shaped surfaces that also ask the schema for a template source (package 3)
- `docs/guide/gnmi.md` -- "Sensitive values" covers a secret inside a template source (package 2)
- `docs/architecture/diagnostics/production-diagnostics.md` and `docs/guide/health-checks.md` -- the support bundle masks by the schema and then by name (package 3)
- `docs/architecture/fleet-config.md` -- the YANG table (package 4); the resolver, the template source, a failed `config.fetch` entry and a template refused at start, with the limit of a confirmed commit that corrects it, the way out, and the four points item 7 must meet while it is open (package 5); diff bases, a device that cannot be rendered and a hub upgrade (package 6); publication, notices, the measured figure, and in "Fleet audit trail" `template.changed`, the template and hash of a push and a fetch, and how a reader finds the account (package 7); adopt, revert and return (package 8)
- `docs/guide/fleet-config.md` -- the row that says Ze builds no configuration from a template, how to write and assign one, and the `config.fetch` row (package 5); how to correct a template that a start refused: in a plain commit of its own, never with a change of hub access, because Ze cannot revert that commit, and `commit accept` or a restart as the way out (package 5); the `problem` column and the check before a hub upgrade (package 6); the audit event count and table (package 7); the hold and the troubleshooting table (package 8); "Inspect the Fleet" (package 9)
- `docs/guide/audit.md` -- the `config.fetch` row covers a failed render (package 5); the `template.changed` row, the two fields of the `config.push` and `config.fetch` rows, and the three steps from a push to its account, with the two limits (package 7); an answer without a version is the next `config.reject` of that device (package 7); the trail keeps 10,000 entries by default, a template change that reaches about 4,000 devices writes about 12,000 and can push out its own `template.changed` entry, and `set bus hub audit max-entries <number>` raises the limit, up to 100,000 (package 7)
- `docs/features/fleet-management.md` -- the count and list of audit event types (package 7); a bullet for templates and groups (package 10)
- `docs/architecture/doctor-and-health-checks.md` -- the table of what a start leaves out gains the template, the group, the template of a group and the group of a client (package 4); the managed checks table and the counts above it gain the template check (package 8)
- `docs/architecture/api/commands.md` -- the device list has a `problem` column (package 6); the divergence paragraphs read effective bytes (package 8); the count and table of "Managed Config RPCs" gain the four reads (package 9)
- `docs/guide/command-reference.md` -- the dump modes on a template source (package 3); the `problem` column (package 6); adopt on a template device (package 8); the four reads (package 9)
- `docs/guide/command-catalogue.md` -- regenerated for the four reads, never edited by hand (package 9)
- `docs/architecture/fleet-config.md` also changes for the answer without a configuration: the config-fetch row and its fields, "Reconnect" and the hold paragraph that says the backoff starts at each login (package 14); "First Boot" and "Startup Matrix" (package 15); the metric (package 5)
- `docs/guide/fleet-config.md` also changes for it: the troubleshooting table and "When the Hub Is Down" (packages 14 and 15)
- `docs/guide/monitoring.md` and `docs/plugin-development/metrics.md` -- the `no-config` result of the fetch counter (package 5)
- `docs/architecture/doctor-and-health-checks.md` also gains the client code `doctor-managed-config-waiting` (package 14)
- `docs/architecture/web-components.md` -- the file list gains the multi-line field (package 16)
- `features/fleet-management.md` -- the feature entry and its real-path tests (package 10)

## Files to Create
- `internal/component/config/template_text.go` -- parse a template for checking, render it with values, mask its secrets in the three modes
- `internal/component/config/template_text_test.go`, `internal/component/config/mask_template_test.go`, `internal/component/config/loader_extract_template_test.go`, `internal/component/cli/template_check_test.go` -- unit tests
- `test/managed/fleet-template-mask.ci`, `test/managed/fleet-template-problem.ci`, `test/managed/fleet-template-start.ci` -- functional tests
- `internal/component/managed/hub/managed_template.go` -- catalogue and resolver
- `internal/component/managed/hub/managed_template_test.go` -- unit tests
- `internal/component/managed/cmd_templates.go` -- handlers of the four reads
- `internal/component/managed/cmd_templates_test.go`, `internal/component/managed/cmd_divergence_template_test.go`, `internal/component/managed/doctor_template_test.go` -- unit tests
- `internal/component/web/fleetui/templates/register.go`, `internal/component/web/fleetui/templates/source.go` and `cmd/ze/hub/register_fleet_ui_templates.go` -- implement and link the three operational parts under fleet web tags
- `internal/component/web/fleetui/templates/source_test.go` -- dispatch the correct command per part, check bounds, scope and unavailable states
- `test/managed/fleet-template-fetch.ci`, `test/managed/fleet-template-change.ci`, `test/managed/fleet-template-audit.ci`, `test/managed/fleet-template-refused.ci`, `test/managed/fleet-template-adopt.ci`, `test/managed/fleet-template-show.ci`, `test/managed/fleet-template-wait.ci`, `test/managed/fleet-template-first-start.ci`, `test/managed/fleet-template-confirm.ci` -- functional tests
- `internal/component/managed/first_wait.go` -- the session of a first start that waits (package 15)
- `internal/component/managed/client_wait_test.go` -- unit tests of a client that waits (package 14)
- `internal/component/web/input_config_text.templ` -- the multi-line field (package 16)

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema | Yes | `internal/component/plugin/yang/ze-plugin-conf.yang`, `internal/component/managed/yang/ze-managed-cmd.yang`, `internal/component/config/yang/coreyang/ze-extensions.yang` |
| YANG validation constraints | Yes | Leafrefs and the mandatory source. The two checks judge the list bounds and the source length, for the reason "Model" gives |
| Custom validation | Yes | The source check and the model check, two located validators in `internal/component/config/register_bus.go` |
| CLI commands | Yes | The four reads under "Commands" |
| CLI grammar | Yes | Singular subjects, chosen with `limit name <name>` |
| Editor autocomplete | Yes | Leafrefs in the configuration. The `name` keys of the reads offer none, so Tab reveals no hidden device |
| Functional test | Yes | The twelve `test/managed/fleet-template-*.ci` files |
| Pipe completeness | Yes | The reads register as the existing fleet commands do |
| Env var registration | N-A | No leaf is under `environment/`. The variables derived from the paths of the template and group lists are refused, as "Overrides" states |
| Doctor check for runtime dependencies | N-A | No new file path, socket, service or binary |
| Doctor code per problem class | Yes | Two codes: an error on the hub for a template that does not render, and the warning `doctor-managed-config-waiting` on a device that waits. A template or a reference refused at start is reported under the existing `doctor-service-not-started`, and a refused override under the existing `doctor-env-non-overridable` |
| Prometheus metrics | Yes | `ze_managed_config_fetch_total` gains the `result` value `no-config` |
| BGP family surface | N-A | No BGP family is touched |

### Documentation Update Checklist
| Question | Applies? | File to update |
|----------|----------|----------------|
| Feature scope changed | Yes | `features/fleet-management.md`, `docs/features/fleet-management.md` |
| Config syntax changed | Yes | `docs/architecture/config/syntax.md`, `docs/architecture/config/yang-config-design.md`, `docs/architecture/config/tokenizer.md`. Not `docs/guide/configuration.md`: its "Hub Configuration" section shows the listener and client blocks and sends the reader to `docs/guide/fleet-config.md` for the rest, so it stays true |
| CLI command added | Yes | `docs/guide/command-reference.md`, `docs/guide/command-catalogue.md` |
| API or RPC added | Yes | `docs/architecture/api/commands.md` |
| User guide page | Yes | `docs/guide/fleet-config.md`, `docs/guide/audit.md`, `docs/guide/gnmi.md`, `docs/guide/health-checks.md` (the support archive only; the managed doctor codes are listed in the troubleshooting table of `docs/guide/fleet-config.md`) |
| Internal architecture changed | Yes | `docs/architecture/fleet-config.md`, `docs/architecture/config/environment.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/ssh/fixit-bcrypt-hash-credential.md`, `docs/architecture/diagnostics/production-diagnostics.md`, `docs/architecture/web-components.md` |
| Plugin, plugin SDK, RFC, route metadata | No | None of them changes |
| Wire format changed | Yes | The managed fetch answer gains a status: `docs/architecture/fleet-config.md` |
| Prometheus counters changed | Yes | `docs/guide/monitoring.md`, `docs/plugin-development/metrics.md`, for the new `result` value |
| Test infrastructure changed | No | The new tests use the existing managed suite |
| Source anchors on changed files | Yes | Run `./le spec citation anchors spec plan/post-release/features/spec-fleet-2-config-templates.md` in package 10 |

## Design presentation

### What changes

An operator writes one configuration template on the hub, assigns it to a group, and puts devices in the group. Each device receives the template with its own name, group and labels filled in. A device that has its own configuration on the hub keeps it. Changing the template reaches every device that uses it: connected devices are told at once, and the others fetch it when they connect.

Four new reads show templates, groups, which source serves each device, and the exact text a device receives. The last one needs the right to edit that device's configuration, because the text holds reversible secrets.

A template may only hold statements the hub itself knows. Secrets in it are written in the `$9$` form that `ze secret encode` prints. Every display that hides secrets hides these too, and shows the rest of the template. The support bundle is one of them, and it also starts to hide sensitive settings its fixed list of names had missed.

When one device cannot be given its text, for example because a label is missing, that device alone has a problem. `show fleet devices` lists it with the reason and the fix, and all other devices go on. That device stays connected, keeps its configuration and reports its health. Its own doctor says that it waits, and why. A device to which nothing is assigned waits in the same way. A new device with nothing to run waits in `ze start` until the hub has a configuration for it.

After a hub upgrade, a template can hold a statement the new version no longer accepts. The hub and all its services still start. Only that template stops serving: its devices keep the configuration they run, and `ze doctor` names the template, the line and the fix. Every commit is refused until the template is corrected. `ze config validate` with the new version shows this before the upgrade.

Correct such a template in a commit of its own, not together with a change of access to the hub: today Ze cannot undo that commit by itself, and the operator must accept it or restart Ze. That defect exists for every setting a start leaves out, and item 7 of the hub runtime spec owns its repair.

Templates and groups are written in the configuration only. An environment variable or a command-line option that names them is refused. Ze also stops printing the value of any such override that can hold a secret.

### Before and after

Before, a hub with 100 edge routers holds 100 files, and a change to a shared setting is 100 edits.

After, the operator writes on the hub:

| Written | Meaning |
|---------|---------|
| `template edge-default { source "...{{.DeviceName}}...{{.Labels.site}}..."; }` | One text for all edge routers |
| `group region-west { template edge-default; }` | The group uses it |
| `client edge-01 { group region-west; ... }` | The device joins the group |

`show fleet assignment` then answers:

| name | group | template | source | version | problem |
|------|-------|----------|--------|---------|---------|
| edge-01 | region-west | edge-default | template | 4be1c09a77d2f310 | |
| edge-02 | region-west | edge-default | direct | 90aa3e5c1b6d4478 | |
| edge-03 | region-west | edge-default | none | | label site is not set on edge-03 |

If edge-01 was edited locally in an emergency, it holds that edit, as today. Reverting sends it back to the template. Adopting keeps the edit as edge-01's own configuration, and edge-01 stops following the template while the rest of the group is unaffected. To make it follow the template again, the operator stops the hub and removes edge-01's own configuration.

### Alternatives set aside

| Alternative | Why not |
|-------------|---------|
| Go `text/template` on the text, as the first version of this spec said | `ai/rules/config.md` forbids building configuration by editing text, and Q-10 of the NetBox umbrella replaced it with tree composition. A label value holding a quote or a semicolon could also add statements to a device's configuration |
| Rendering on the device | Each device would need the hub's template language and the values of its labels |
| Answering the fetch with an error, as the first draft said | The device would leave the session and connect again about once a second, fill the audit trail in about 85 minutes and report no health |
| Writing the rendered text into each device's own file | The copies would become permanent overrides, and the hub could no longer tell a deliberate override from a copy |
| Storing past renders so every older version has a diff base | The full replay already covers those devices; it would store up to 4,096 texts per change |
| Encoding clear secrets with a fixed salt | It would add a second encoding rule for one feature; refusing a clear secret needs none |
| Starting the last configuration that ran when a template is refused | The whole router would go back to earlier settings, or not start at all, because of a text only other devices use |
| Checking and serving a template that an environment variable or an option supplies | It needs a second check, extraction and report at start, and the template's secrets show in a process listing |

### Documents departed from

None.

### Choices for Thomas

No question is open. Twelve calls were made in this design without asking him, and each can be changed before package 1 starts:

| Call | Effect |
|------|--------|
| A refused template at start is left out alone, and the hub starts | Its devices keep what they run. Until the template is corrected, commits are refused. This replaces the start half of AC-12, which ran the earlier configuration |
| Templates and groups cannot be set from the environment or the command line | The operator writes them in the configuration. Every other list can still be overridden |
| A template cannot hold a clear password leaf that Ze stores as a hash | The operator writes the hash. The alternative loses the statement without a word |
| A template cannot hold another template | A device that is itself a hub with templates keeps its own configuration |
| A device that cannot be rendered is listed with its problem | The alternative is that one missing label stops `show fleet devices` for the whole estate |
| Returning an adopted device to its template needs the hub stopped | It uses `ze data rm` as it is today. An online command would be new work |
| A template holds only statements the hub's own build knows | A hub built without a feature cannot template that feature for its devices |
| A secret in a template is written in `$9$` form, never clear and never from a label | Clear text is refused at commit |
| Tab offers no device, group or template name | The existing name kind enumerates nothing. The first draft of this spec added a caller-aware completer |
| A device with no configuration to receive stays connected and waits | It gets an answer with the reason instead of an error, with nothing assigned too. This replaces the error of AC-8 |
| A first start with no configuration to receive waits | Today `ze start` ends with an error, and the operator or systemd must start it again |
| Template and group names take letters, digits, `.`, `_` and `-`, at most 64 characters | No name needs quoting in a command or a record |

The singular command names follow the 2026-12-14 ruling, and rendering follows Q-10 of the NetBox umbrella.

## Implementation Steps

### Work packages

Each package is one agent run of at most about 60 tool calls. Package 11 waits for fleet-ui-2. Every other package needs nothing from it and can start now. Package 12 runs after package 2, package 13 after package 1, package 16 after package 12, and all three before package 4. Package 14 needs nothing and runs before package 5. Package 15 runs after package 14 and before package 7. Package 17 needs nothing and runs before package 7.

| # | Package | Owns | Tests | Needs |
|---|---------|------|-------|-------|
| 1 | Placeholders in the config parser: tokenizer and parser option, the two extensions and their flags, and in `template_text.go` the template check with its secret, hash, ephemeral and nesting rules | AC-15, AC-16 (refusal), AC-19 (check), AC-22 (check) | `template_text_test.go` | nothing |
| 2 | Mask and guard in the config package: the template mask with its three modes, the walk, the paths, refusals, the changed-secret report with the editor's compare at the leaf, the gNMI form, the printers that keep the source as stored, and the guard | AC-20, AC-25 | `mask_template_test.go`, `editor_mask_test.go` | 1 |
| 3 | Mask on the other surfaces: support bundle, dump, offline inspection, running and diff. A test schema supplies the marked leaf | AC-23 (each surface's function) | `sanitize_test.go`, `cmd_dump_test.go`, `inspect_route_test.go`, `running_rpc_test.go`, `diff_test.go` | 2 |
| 13 | Overrides: the refusal of the marked lists in the environment and in the option lookup with its three callers, before and after `start`, and the hidden value in every report | AC-26 (each report's function; a test schema supplies the marked list) | `config_path_override_test.go`, `cli_auto_flags_test.go`, `cli_layer_test.go` | 1; independent of 2, 3 and 12 |
| 12 | What an operator submits: the source check registered as a located validator, seen at every entry point that accepts a configuration | AC-19 and AC-22 (entry points) | `template_check_test.go` | 2; independent of 3 |
| 16 | A template in a web form: the multi-line field, the body bound, the comparison with the masked source, and a masked source that was edited | AC-20 and AC-25 (web), AC-30 | web `secret_test.go` | 12; independent of 3 |
| 14 | The answer without a configuration in `pkg/fleet`, and the running client: session, upload, warning, chain and backoff | AC-27 (client), AC-29 | `envelope_test.go`, `client_wait_test.go`, `reconnect_test.go` | nothing |
| 15 | First start that waits | AC-28 (against a test hub) | `ze_core_start_bootstrap_test.go` | 14 |
| 17 | The account of a commit reaches the reload: `CommitOrigin`, its constructor and every caller | AC-4 of the umbrella (who) | `TestRemoteCommitOriginAccount` and the eight per-surface tests | nothing |
| 4 | Model and validation: YANG lists and leaf, `HubConfig` types, extraction, the model check with the name rule, and the four closed blocks with their start report | AC-1, AC-12 (validate and commit verdict, the hub starts), AC-19 and AC-22 (commit refusal), AC-23 (real configuration) | `loader_extract_template_test.go`, `fleet-template-refused.ci`, `fleet-template-mask.ci` | 3, 12, 13 and 16 |
| 5 | Catalogue and resolver: refused entries kept with their refusal, render, precedence, start wiring, fetch, the problem of a device whose template a start refused, the template name and text hash in the resolver's answer and in the fetch entry, and the hub half of the answer without a configuration with its record, metric and audit entry | AC-2, AC-3, AC-4, AC-5, AC-6, AC-8, AC-12 (devices at start), AC-16 (render), AC-26 (real hub), AC-27 (hub) | render, reader, determinism, no-config and refused-at-start tests, `fleet-template-fetch.ci`, `fleet-template-start.ci` (hub, log, doctor and fetch, option forms) | 4 and 14 |
| 6 | Versions: cache, diff bases, a device that cannot be rendered in the registry and the device reads, and a hub upgrade | AC-11, AC-17, AC-21 (device and health reads), AC-24 | diff-base, schema-change, registry, device-row and health tests, `fleet-template-problem.ci` and `fleet-template-start.ci` (device list) | 5 |
| 7 | Reload and notices: catalogue in the plan, affected clients with the comparison of refusals, publication, the notice that ends a wait, alarm refresh, the `template.changed` entry with its account, and the template and hash in the push entry | AC-7, AC-12 (reload, and the reload that clears a start's refusal), AC-21 (notices), AC-27 (one session, both reasons), AC-28 (real hub), AC-31, AC-32, and AC-4 of the umbrella | `TestTemplatePushAuditJoins`, `TestManagedReloadCarriesAccount`, `fleet-template-audit.ci`, notification, one-failure, rejected-candidate and race tests, `TestTemplateEndsTheWait` (publication and direct file), the reload half of `TestTemplateRefusedAtStart`, `fleet-template-change.ci`, `fleet-template-wait.ci`, `fleet-template-first-start.ci`, `fleet-template-confirm.ci`, and `TestRevertToRefusedTemplate` when item 7 of the hub runtime spec is done | 6, 15 and 17 |
| 8 | Divergence and doctor: show, revert, adopt, stopped hub, doctor code | AC-13, AC-18, AC-21 (divergence and doctor), AC-27 (adopt) | `cmd_divergence_template_test.go`, `doctor_template_test.go`, `TestTemplateEndsTheWait` (adopt), `fleet-template-adopt.ci`, `fleet-template-problem.ci` (doctor), `fleet-template-wait.ci` (adopt) | 7 |
| 9 | Commands: the four reads, keys, authorization | AC-9, AC-10, AC-14 (commands), AC-21 (assignment) | `cmd_templates_test.go`, `fleet-template-show.ci` | 7; independent of 8 |
| 10 | Documentation that needs the whole feature: the feature entry, the templates bullet of `docs/features/fleet-management.md`, and a check that the pages of packages 1 to 9 and 12 to 17 agree with each other and the code | the feature entry covers every AC above | none | 8 and 9 |
| 11 | Web parts: register `AssignmentPart`, `DeviceConfigPart` and `TemplatePart` over the commands of package 9 | AC-14 (web parts) | `source_test.go` | 9, and the part slots of fleet-ui-2 |

The masks come before the model on purpose: no build ever accepts a template that a display would print with its secrets.

### State of the packages on 2027-01-02

Read from the commits and from which planned tests exist.

| Package | State |
|---------|-------|
| 1 | Landed: `c3f0076f49`, `9bff46dce6`, `8f2de7c638` |
| 2 | Landed: `782ca421aa`, `9bff46dce6`, `8f2de7c638`. No test is named `TestTemplateRefusalHidesSource`: find the test that covers AC-25, or write it |
| 3 | Support bundle and the structured diff landed: `396e18a4bd`, `8f2de7c638`. The dump, the offline inspection, the running configuration and the text diff are written and NOT committed, see below |
| 12 | The validator landed: `8f2de7c638`. Two of its test files and its page text are written and NOT committed, see below |
| 13 | Landed: `9bff46dce6`, with its tests |
| 14 | Landed: `b174b9942c` |
| 15 | `TestFirstStartWaits` is committed, and `9bff46dce6` hardened the first start. Check AC-28 against the code before calling it landed |
| 16, 17 | Not started |
| 4 to 11 | Not started. No YANG list holds a template or a group yet, so an operator can use nothing of this spec today |

**Uncommitted work of packages 3 and 12**, written 2026-12-28 by a session that has ended. It is in the shared checkout and nowhere else:

- `internal/component/config/cli/cmd_diff.go`, `cmd_dump.go`, `running_rpc.go`, `running_rpc_test.go` (modified)
- `internal/component/config/cli/template_mask_test.go`, `internal/component/config/cli/cmd_validate_template_test.go`, `internal/component/cli/template_check_test.go` (untracked)
- `docs/architecture/config/tokenizer.md` (modified)

Their tests, and the existing tests of `show config running`, passed on 2027-01-02.

**Next step:** read those eight files and commit them. Then packages 16 and 17, which are independent of each other, then package 4.

The package that makes a page wrong corrects it in the same change (`ai/rules/documentation.md`). "Files to Modify" names the package beside each page. Each such edit is one section or one table, and counts in that package's 60 calls.

Order inside a package: write its tests, see them fail, implement, see them pass. Package 5 begins with `fleet-template-fetch.ci`, so the real fetch path is wired before the details. Package 7 measures preparation for 4,096 members of one 64 KiB template and records the figure in `docs/architecture/fleet-config.md`; no figure exists today.

The spec closes only when package 11 is done.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | All AC-N have implementation |
| Correctness | Version hash computed from rendered output, not template source |
| One reader | No code outside the resolver reads `client-<name>.conf` to learn what the hub serves |
| Naming | YANG template/group uses kebab-case |
| Data flow | Config-fetch -> direct file or group lookup -> template render -> response |
| Rule: exact-or-reject | Missing template variable rejects, does not silently substitute empty |
| One text, one hash | The template and hash of an audit entry come from the catalogue the sent bytes were rendered from, and nothing reads the present template to fill them |
| Locking | No rendering and no storage read under the managed server's lock |
| One failure, one device | Every loop and read over devices goes on after a render failure, as the table under "One device that cannot be rendered" states |
| Every surface | Each row of "Every surface that prints a template" was observed, and `SecretKeys` and `SensitiveKeys` hold the names they held before |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Template injection | A value stays inside its token; only the three placeholder names exist; nothing is executed |
| Input validation | Template source at most 64 KiB and fully rendered configuration at most 1 MiB. Values come from the validated name, group and labels. |
| Resource exhaustion | Bounds on templates, groups, source and output are checked before allocation. Only clients whose inputs changed are rendered at a reload |
| Secrets | No secret in a refusal, a log, an audit entry, a masked display of the source or a report of an override. An audit entry holds no template text at all |
| Account | The account of a commit comes from the authenticated session, never from a header, and no access decision reads it from `CommitOrigin` |
| Authorization | Rows, counts, refusals and completion reveal no hidden device; raw text needs both permissions |

## Review Gate

<!-- BLOCKING (ai/rules/planning.md Review Gate). Filled by /ze-implement's /ze-review gate: -->
<!-- the final review before closure, run AFTER the inline critical/security/doc reviews, over the complete diff. -->
<!-- Every BLOCKER and ISSUE (severity > NOTE) must be fixed, then re-run /ze-review. -->
<!-- Loop until the review returns 0 BLOCKER/0 ISSUE (only NOTEs, or nothing). Paste the final clean run. -->
<!-- NOTE-only findings do not block — record them and proceed. -->

### Run 1 (initial)
| # | Severity | Finding | Location | Action |
|---|----------|---------|----------|--------|
|   | BLOCKER / ISSUE / NOTE | [what /ze-review reported] | file:line | fixed in <commit/line> / deferred (id) / acknowledged |

### Fixes applied
- [short bullet per BLOCKER/ISSUE, naming the file and change]

### Run 2+ (re-runs until clean)
<!-- Add a new block per re-run. Final run MUST show zero BLOCKER/ISSUE. -->
| # | Severity | Finding | Location | Action |
|---|----------|---------|----------|--------|

### Final status
- [ ] `/ze-review` re-run shows 0 BLOCKER, 0 ISSUE
- [ ] All NOTEs recorded above (or explicitly "none")

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-32 all demonstrated
- [ ] Wiring Test table complete
- [ ] Scoped managed, command and web tests pass in the main checkout: `./le test functional managed`, and `./le test unit` for the config, managed, managed hub, web, fleet web, `internal/component/cli`, `internal/component/support`, `internal/core/env`, `pkg/fleet` and `cmd/ze` packages
- [ ] Feature code integrated (`internal/*`, `cmd/*`)

### Design
- [ ] No premature abstraction
- [ ] No speculative features
- [ ] Single responsibility per component

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
