# Configuration

## Meta

| Field | Value |
|-------|-------|
| Name | Configuration |
| Page | docs/features/configuration.md |
| Kind | daemon |
| Subsystem | config-cli |
| Scope | partial |
| Scope gaps | full YANG conformance for bits, identityref, instance-identifier, leafref, deviation, if-feature and submodules remains tracked in plan/post-release/features/spec-config-yang-*.md |
| Level | experimental |
| Components | internal/component/config |
| Real-path tests | test/reload/commit-transactional.ci, test/reload/commit-verify-reject.ci, test/reload/config-reload-invalid-validator.ci, test/parse/config-startup-refuses-invalid-validator.ci, test/parse/config-secret-roundtrip.ci, test/editor/session/draft-delete-changed-asks.et, test/editor/session/draft-delete-colleague-edit.et, test/editor/session/draft-discard-force.et, test/editor/session/draft-rename-colleague-edit.et, test/editor/session/draft-replay-delete-rename-save-twice.et, test/editor/session/draft-replay-discard-saved.et, test/editor/session/draft-replay-forced-commit.et, test/editor/session/draft-replay-rename-delete-set.et, test/editor/session/draft-replay-resume.et, test/editor/session/draft-replay-set-save-delete-rename.et, test/editor/session/draft-unreadable-cleared.et, test/web/discard-asks.wb, test/plugin/commit-monitored-crash.ci, test/plugin/commit-monitored-kept.ci, test/plugin/commit-monitored-long-command.ci, test/plugin/commit-monitored-new-login-blocked.ci, test/plugin/commit-monitored-operator-settings.ci, test/plugin/commit-monitored-other-session.ci, test/plugin/commit-monitored-quit.ci, test/plugin/commit-monitored-refused.ci, test/plugin/commit-monitored-risk.ci, test/plugin/commit-monitored-route-loss.ci, test/plugin/commit-monitored-settings.ci, test/plugin/commit-monitored-ze-ssh.ci, test/web/commit-monitored-refused.wb |
| Docs | docs/features/configuration.md |
| Doc review | 2026-12-31: The insert, discard, supplied, rename and rollback producers named here exist, the API packages have no request that moves an entry, and the required and suggested peer fields of the configuration page match `ze-bgp-conf.yang`. |
| Defect review | 2026-10-07: open: spec-config-leaf-consumption-gate.md, and the plan/post-release/features/spec-config-yang-*.md set |

## Description

YANG-modeled config with prefix limits, update groups, session resilience, duplicate list-key rejection, side-effect-free in-process plugin verifiers for static/API/CLI validation, live non-mutating `commit verify` with `VerifyOrigin` / `SessionRoute` and plugin `"risk"` warning gates, and transactional commits using active/candidate/rollback pointers.

Several operators can edit one configuration at the same time. Changes that they
save go into a shared draft, which Ze builds again from the committed configuration
at each save, so saving repeatedly is safe. A commit or a discard that would undo a
colleague's change asks first, and lists the change. The colleague is told of what a
confirmed one took.
<!-- source: internal/component/cli/editor_draft_rebuild.go -- rebuildDraft -->
<!-- source: internal/component/cli/editor_discard_question.go -- askDiscard -->

In the terminal and web editors, `insert` moves a list entry before or after another
entry of its list. A session keeps the move as a pending change until the commit. The
REST, gRPC and gNMI interfaces have no request that moves an entry.
<!-- source: internal/component/cli/model_commands_insert.go -- Model.cmdInsertEntry -->
<!-- source: internal/component/cli/editor_commands.go -- Editor.InsertListEntry -->

Two commits protect an operator who works on a remote router. `commit confirmed <seconds>`
rolls the change back unless the operator types `commit accept` in time.
`commit monitored <seconds>` watches the connection instead: Ze rolls the change back when
the SSH session of the operator no longer answers, or when a new login does not work, and keeps it when both
held until the end of the period. It needs a client of Ze (`ze cli`, `ze config edit <name>`
or `ze ssh`), so another SSH client, such as OpenSSH, and the web editor are refused. The
client logs in a second time, which a one-time password does not allow. The period must be
longer than the heartbeat interval times the loss limit, which is 3 seconds by default.
[Commit Monitored](../docs/guide/config-editor.md#commit-monitored) has the details.
<!-- source: internal/component/config/confirm/confirm.go -- Window.Confirmed -->
<!-- source: internal/component/config/confirm/monitored.go -- Window.Monitored -->
<!-- source: internal/component/ssh/heartbeat_admit.go -- monitoredSession.Admit, refusePeriod -->

Read-only commands under `show config supplied` inspect bounded caller-held
bytes through the same dump, validation, formatting, graph and comparison
producers as file inputs. They do not stage or publish configuration.

The same registered surface provides current-format conversion, diagnostic
repair plans and masked, unexpanded source-subtree display. File counterparts
confine daemon-host paths; supplied forms receive caller bytes. Environment
validation uses the registered type and recorded-range authority shared with
doctor, while list/history adapters share their inventory producers.
<!-- source: internal/component/config/cli/config_supplied_tools.go -- suppliedMigrate, suppliedFixPlan, sourceBytesAnswer -->
<!-- source: internal/component/config/cli/config_environment.go -- environmentValidationAnswer -->
<!-- source: internal/component/config/cli/config_inventory.go -- configListRows, configHistoryRows -->

Detached set, activation, deactivation and complete replacement return text
through shared Editor operations without publishing into the live candidate.
Change statements and assigned values stay inside the masked input envelope;
replacement is checked by the shared transition validator, whose advisories
remain visible in serialized and preview results. Local file tools
choose their own file/stdout publication after the same editing operation.
<!-- source: internal/component/config/cli/config_detached.go -- detachedMutationAnswer, applyConfigSet, applyConfigActivation, detachedReplaceAnswer -->
<!-- source: internal/component/config/cli/config_supplied.go -- suppliedHandler -->
<!-- source: internal/component/config/cli/register.go -- registerSuppliedCommands -->

Pending validation selects the saved draft through one local/daemon reader and
confines the actual draft path on remote calls. History declares its file
selector and shares the same revision rows with the local adapter.
<!-- source: internal/component/config/cli/config_validation_source.go -- readValidationSource -->
<!-- source: internal/component/config/cli/config_data.go -- dataHistory, dataValidate -->

Stored configuration rename preserves its complete version, pointer and saved
editor family. The local adapter shares the storage transaction and sends a
busy store's operation through its owning daemon, with a matching-name
acknowledgment. The daemon refuses active running and managed-client identities.
<!-- source: internal/component/config/storage/rename_config.go -- RenameConfig -->
<!-- source: internal/component/config/storage/cli/data_rpc_rename.go -- handleDataConfigRename -->
<!-- source: internal/component/config/cli/config_rename_daemon.go -- renameConfigThroughDaemon -->

Stored rollback selects the existing history order and publishes a new active
version through the storage owner, retaining the previous active version.
The local adapter routes busy stores to their owning daemon and requires a
complete matching acknowledgment. The running source uses normal stage/reload
publication. Loose files retain direct offline restoration.
<!-- source: internal/component/config/storage/rollback_config.go -- RollbackConfig -->
<!-- source: internal/component/config/storage/cli/data_rpc_rollback.go -- handleDataConfigRollback, rollbackDaemonConfig -->
<!-- source: internal/component/config/cli/cmd_rollback.go -- cmdRollbackThrough, rollbackStoredConfig -->
<!-- source: internal/component/config/cli/config_rollback_daemon.go -- rollbackConfigThroughDaemon -->
