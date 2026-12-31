# Local Audit Trail

## Meta

| Field | Value |
|-------|-------|
| Name | Local Audit Trail |
| Page | docs/guide/audit.md |
| Kind | daemon |
| Subsystem | mgmt-security |
| Scope | complete |
| Level | experimental |
| Components | internal/core/audit, cmd/ze/hub/audit.go |
| Real-path tests | test/plugin/audit-config-commit.ci, test/plugin/audit-auth-fail.ci, test/plugin/audit-persistence.ci |
| Docs | docs/guide/audit.md |
| Doc review | 2026-12-31: The action constants of `internal/core/audit` and the packages that record entries give the actions and surfaces listed here, and `defaultAuditPath` keeps no file for a stdin config. |
| Defect review | 2026-10-07: no journal row or immediate spec names internal/core/audit or cmd/ze/hub/audit.go |
| Extra criteria | supported: an auth-fail row per non-SSH surface (REST, gRPC, MCP, web) in show audit = test/plugin/audit-auth-fail-api-surfaces.ci |

## Description

Structured local audit log for config changes, daemon reload, key changes, interactive sessions, and failed authentication across SSH, web, REST, gRPC, gNMI, MCP, looking glass, CLI, and system surfaces. `show audit` filters by action, actor, surface, time range, and count. Disk-backed JSON-lines storage is used when Ze starts from a config file; stdin configs use memory-only storage.
