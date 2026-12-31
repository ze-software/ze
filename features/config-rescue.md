# Config Rescue (Earlier Configuration at Start)

## Meta

| Field | Value |
|-------|-------|
| Name | Config Rescue |
| Kind | daemon |
| Subsystem | config-cli |
| Scope | complete |
| Level | experimental |
| Components | cmd/ze/ze_core_start_recovery.go, cmd/ze/hub/rescue.go, cmd/ze/hub/rescue_report.go, cmd/ze/hub/register_config_rescue.go, internal/component/config/storage/recovery.go, internal/component/config/confirm/confirm.go |
| Real-path tests | test/ui/config-rescue-refused-value.ci, test/plugin/config-rescue-refuses-commits.ci, test/ui/config-rescue-correct-and-reload.ci, test/ui/config-rescue-stored-rollback.ci, test/ui/config-rescue-no-earlier-version.ci, test/reload/config-rescue-policy-route-group.ci, test/plugin/config-rescue-external-plugin.ci |
| Docs | docs/architecture/hub-architecture.md, docs/guide/configuration.md, docs/guide/operations.md |
| Doc review | 2026-12-31: Read the three pages against the new handling of a refused pushed file. hub-architecture.md describes it; configuration.md and operations.md speak of a stored configuration or an explicit file, and stay right. Level is experimental under the first-release ruling. |
| Defect review | 2026-12-24: no open spec or journal row found |
| Extra criteria | supported: a refused configuration at start runs the earlier version = test/ui/config-rescue-refused-value.ci; supported: commits are refused meanwhile = test/plugin/config-rescue-refuses-commits.ci; supported: a corrected file and a reload end the rescue = test/ui/config-rescue-correct-and-reload.ci; supported: a stored rollback ends the rescue = test/ui/config-rescue-stored-rollback.ci |

## Description

When `ze start` refuses the text of its configuration, it executes itself once
in place and runs the last configuration version that ran on this router (the
`recovery` pointer), leaving the refused text untouched. The terminal, one
error log line under `doctor-config-rescue`, `ze show doctor`, and each SSH CLI
login report the running version timestamp, the refused setting (and line when
the parser refused it), that no change made after that version is in force, and
the command to fix it, without printing any refused value. Configuration changes
are refused until a corrected configuration is accepted by reload, stored
import, rollback, restore, or hub push.

A pushed file in the boot inbox of an appliance is different, because the stored
configuration was not refused. When the boot refuses the text of that file, Ze
executes itself once as an ordinary start. It runs the stored configuration, keeps
the file as `/perm/ze/config-pushed.conf.refused` and accepts configuration changes.
The error log line and `ze show doctor` carry `doctor-config-push-not-applied`, and
not `doctor-config-rescue`. <!-- source: cmd/ze/ze_core_start_recovery.go -- execAfterRefusedTry --> <!-- source: cmd/ze/pushed_inbox.go -- pushedInbox.settleEarlierTry --> <!-- source: cmd/ze/hub/rescue.go -- BuildRescueMark, newRescueGate --> <!-- source: cmd/ze/hub/rescue_report.go -- buildRescueReport, checkConfigRescue --> <!-- source: cmd/ze/ze_core_start_recovery.go -- execRescueOrReport -->
