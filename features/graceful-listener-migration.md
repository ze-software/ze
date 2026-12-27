# Graceful Listener Migration

## Meta

| Field | Value |
|-------|-------|
| Name | Graceful Listener Migration |
| Kind | daemon |
| Subsystem | daemon |
| Scope | complete |
| Level | experimental |
| Components | cmd/ze/hub/listener_migrate.go |
| Real-path tests | test/reload/listener-migration-web-lg-mcp.ci |
| Docs | docs/architecture/web-interface.md, docs/guide/config-reload.md |
| Doc review | 2026-12-27: `buildChanges` handles web, looking glass, MCP, REST, gRPC, SSH, gNMI, and Prometheus across named network instances. `detectConflicts` sequences address handovers, and `rollbackAppliedListeners` restores listeners moved or closed before a failure. |
| Defect review | 2026-12-03: `spec-login-identity-for-looking-glass-and-gnmi` landed the looking-glass reload exposure guard (`checkLGTransport`, `checkLGAuthReload`) and removed LG from `checkServiceExposure` in `listener_migrate.go` so `auth-mode open` migrates cleanly while credential modes enforce non-loopback TLS; no open defect remains. |
| Extra criteria | supported: a functional test moving the web and LG and MCP listeners on reload = test/reload/listener-migration-web-lg-mcp.ci; supported: a user page = docs/guide/config-reload.md |

## Description

Hot reload of listener endpoints (web, LG, REST, gRPC, MCP, SSH, gNMI, Prometheus), including listeners in named network instances. Ze binds a new address before closing the old listener and keeps serving accepted connections. Disabling a service (`enabled false`), deleting its block, or removing a `server` entry closes the removed listeners live and keeps the server alive so re-enabling or rollback reopens them. A handover between services can have a brief gap.
