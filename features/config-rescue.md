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
| Doc review | 2026-12-24: Initial feature declaration for starting from the last accepted configuration that ran on the router when startup refuses the current configuration text. Level is experimental under the first-release ruling. |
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
import, rollback, restore, or hub push. <!-- source: cmd/ze/hub/rescue.go -- BuildRescueMark, newRescueGate --> <!-- source: cmd/ze/hub/rescue_report.go -- buildRescueReport, checkConfigRescue --> <!-- source: cmd/ze/ze_core_start_recovery.go -- execRescueOrReport -->
