# Backup and restore

## Meta

| Field | Value |
|-------|-------|
| Name | Backup and restore |
| Page | docs/guide/command-reference.md#ze-data |
| Kind | daemon |
| Subsystem | config-cli |
| Scope | complete |
| Level | experimental |
| Components | internal/component/config/storage/cli, internal/component/config/storage/backup.go, internal/plugins/init, internal/component/web/backup_workspace.go, internal/component/config/storage/artifact_workspace.go |
| Real-path tests | test/plugin/data-backup.ci, test/plugin/data-backup-live.ci, test/plugin/data-backup-refused-live.ci, test/plugin/data-restore-config.ci, test/plugin/data-restore-config-live.ci, test/plugin/data-restore-config-filter-inputs-offline.ci, test/plugin/data-restore-config-filter-inputs-live.ci, test/plugin/data-restore-full.ci, test/plugin/data-restore-full-refused-live.ci, test/plugin/data-restore-full-resume.ci, test/managed/data-restore-client-live.ci, test/plugin/data-rm-live.ci, test/plugin/data-rm-refused-live.ci, test/plugin/data-write-live.ci, test/plugin/data-import-existing.ci, test/plugin/data-import-live.ci, test/plugin/config-import-live.ci, test/plugin/data-repair-live.ci, test/plugin/data-check-live.ci, test/plugin/data-authz-read-only.ci, test/plugin/ddos-flowspec-removed-section-orphan-cleared.ci |
| Docs | docs/guide/command-reference.md, docs/guide/web-interface.md, docs/guide/config-editor.md |
| Doc review | 2026-12-31: the changes to the three guides and to the data commands since the last review keep the backup and restore behavior described here, and the handlers named below exist. Earlier, 2026-12-28: The command reference and editor guide follow `ReadSelectedRestoreSource` and `restoreSelectedConfigFromSource` through local restore and managed-client refusal. The web guide distinguishes editing an uploaded backup from applying a configuration to a running daemon. |
| Defect review | 2026-11-28: the 2026-10-08 identity-default-hides-a-mapping row is fixed: init resolves the active name with resolve.DefaultConfig after storing the instance name. `spec-fixit-selector-narrows-through-a-pipe` moved `show data cat` to `show data cat \| limit key <key>`. |

## Description

`ze data backup <file> [spare <n>]` copies every key of the live store to one new 0600 blob artifact under the write lock, so a commit is in the backup whole or not at all. `ze data restore <file> config [name <source-name>]` commits one config from a verified artifact as a new version of this device's config and leaves credentials, identity and history unchanged. `ze data restore <file> full` replaces the whole tree, moves the previous tree to `database.replaced-<stamp>`, and records a durable intent, so an interrupted restore is refused by every opener until the same command finishes it. While a daemon owns the store, `request data backup path <file>` writes a backup and `request data restore path <file> config` activates a config after a successful reload. A local full restore asks the owning daemon to stage the artifact. Its receipt confirms acceptance; recovery runs after clean daemon shutdown. `ze init --from <path-or-url> [--sha256 <hex>]` creates a store from a blob, with the digest checked before a key is written. `ze config edit --backup <artifact>` edits a config inside a backup with no daemon. A damaged store is checked and salvaged while ze runs: `ze data check` and `ze data repair --output <path>` on the host, and `show data check` and `request data repair path <file>` through the daemon, which writes the salvage on its host with its writes held for the walk; installing the salvage needs ze stopped. The store is maintained while ze runs, beside backup and restore: `ze data rm`, `ze data write` and `ze data import` on the host send their work to the daemon (`delete data key`, `update data key`, `update data config`), which removes or writes runtime state and imports a config as a new version, through the reload for its own config. Offline, `ze data import` of a config the store holds commits a new active version and keeps the previous one as rollback. <!-- source: internal/component/config/storage/cli/data_rpc_config.go -- handleDataConfigUpdate --> <!-- source: internal/component/config/storage/cli/main.go -- importConfigs, importConfigsThroughDaemon --> <!-- source: internal/component/config/storage/cli/data_rpc_repair.go -- handleDataRepair --> <!-- source: internal/component/config/storage/cli/storage_data.go -- dataCheck --> <!-- source: internal/component/config/storage/cli/cmd_backup.go -- cmdBackup --> <!-- source: internal/component/config/storage/cli/cmd_restore.go -- cmdRestore --> <!-- source: internal/component/config/storage/cli/data_rpc.go -- handleDataBackup, handleDataRestore --> <!-- source: internal/plugins/init/main.go -- runImport -->

A configuration restore includes the saved IRR prefix lists and firewall DNS
answers referenced by the selected configuration. The destination can use those
inputs while the authorities are unavailable. Ze refuses before the destination
changes if a required record is missing or invalid.
<!-- source: internal/component/config/storage/restore.go -- ReadRestoreSourceWithInputs -->
<!-- source: internal/component/config/storage/restore_publication.go -- RestoreSelectedConfig -->

On a running daemon, a backup path or a private artifact token supplies the same
selection. Ze holds affected BGP route evaluations while the firewall switches
its rules and sets. A config-only restore still uses the normal reload.
Managed delivery carries only configuration text, so a hub refuses a restore
for a named client that requires saved filter inputs.
<!-- source: internal/component/config/storage/cli/data_rpc.go -- restoreSelectedConfigFromSource -->
<!-- source: cmd/ze/hub/filter_restore.go -- cutover, settleCore -->
<!-- source: internal/component/config/cli/artifact_restore.go -- artifactRestoreConfig -->

The authenticated [offline backup workspace](../docs/guide/web-interface.md#offline-backup-workspace)
accepts a `.zefs` upload and lists its configurations. Open a committed
configuration, edit its native text, validate and review the changes, then save
and download the complete artifact. The workspace preserves other
configurations, credentials and saved pending records. Its changes remain
inside the uploaded copy, independent of the live configuration.
<!-- source: internal/component/web/backup_workspace.go -- HandleBackupWorkspace -->
<!-- source: internal/component/web/backup_transfer.go -- upload, download -->
<!-- source: internal/component/config/storage/artifact_workspace.go -- PublishArtifactConfig -->
