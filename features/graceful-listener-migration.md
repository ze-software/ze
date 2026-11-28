# Graceful Listener Migration

## Meta

| Field | Value |
|-------|-------|
| Name | Graceful Listener Migration |
| Kind | daemon |
| Scope | complete |
| Level | experimental |
| Components | cmd/ze/hub/listener_migrate.go |
| Real-path tests | test/reload/listener-migration-web-lg-mcp.ci |
| Docs | docs/architecture/web-interface.md, docs/guide/config-reload.md |
| Doc review | 2026-11-28: `buildChanges` handles web, looking glass, MCP, REST, gRPC and SSH. `detectConflicts` sequences address handovers, and `rollbackAppliedListeners` restores listeners moved before a failure. |
| Defect review | 2026-11-28: P0 plan/release/fixes/spec-login-identity-for-looking-glass-and-gnmi.md remains open. It changes the looking-glass reload exposure guard in listener_migrate.go to account for the configured login identity. |
| Extra criteria | supported: a functional test moving the web and LG and MCP listeners on reload = test/reload/listener-migration-web-lg-mcp.ci; supported: a user page = docs/guide/config-reload.md |

## Description

Hot reload of listener endpoints (web, LG, REST, gRPC, MCP, SSH). Ze binds a new address before closing the old listener and keeps serving accepted connections. A handover between services can have a brief gap.
