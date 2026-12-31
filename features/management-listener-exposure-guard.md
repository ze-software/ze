# Management Listener Exposure Guard

## Meta

| Field | Value |
|-------|-------|
| Name | Management Listener Exposure Guard |
| Kind | daemon |
| Subsystem | mgmt-security |
| Scope | complete |
| Level | experimental |
| Components | cmd/ze/hub/mgmt_guard.go |
| Real-path tests | test/plugin/mgmt-guard-loopback-allowed.ci, test/plugin/mgmt-guard-gnmi-token-allowed.ci, test/plugin/mgmt-guard-gnmi-nonloopback-refused.ci, test/plugin/mgmt-guard-mcp-env-nonloopback-refused.ci, test/plugin/mgmt-guard-web-insecure-env-refused.ci, test/reload/mgmt-guard-reload-refuses-nonloopback.ci, test/reload/mgmt-guard-reload-refuses-unauth.ci |
| Docs | docs/guide/authentication.md, docs/guide/api.md |
| Doc review | 2026-12-31: `filterMgmtListener`, `Exposure.Plan` and `mcpListenerAuthenticated` match the description, web alone sets `openOnLoopback`, and the REST server refuses an address off loopback. Earlier, 2026-11-28: `filterMgmtListener` partitions allowed and refused endpoints. The authentication and API guides document the per-service startup report and the continued availability of other listeners. |
| Defect review | 2026-10-07: plan/journal/ipv6-address-built-by-concatenation.md (2026-08-10) IPv6 loopback ::1 classified non-loopback, unfixed |
| Extra criteria | supported: an insecure web listener on ::1 boots without a login, and no other management listener does = test/plugin/mgmt-guard-ipv6-loopback-allowed.ci |

## Description

One boot-time, fail-closed check refuses to start a management service that has no credential to check, on loopback too. It covers MCP, gNMI, and the API server (REST and gRPC). The insecure web listener is the exception: it may serve loopback without a login, and is refused off loopback. The check judges resolved endpoints before they bind. Ze leaves refused endpoints down, reports them under `doctor-service-not-started` and continues serving allowed listeners. Fail-closed on classification too: a wildcard (`0.0.0.0`, `::`), an empty host, and any DNS name including `localhost` all count as non-loopback, so remote reachability cannot be smuggled past it through a name. An unauthenticated surface that declares no resolved address is refused rather than passed by iterating zero times, which is the empty-set trap that once let an insecure web server reach `0.0.0.0:3443`. The refusal names the service, the address, and the fix, and never prints a token. For MCP the guard mirrors the server's own precedence: an explicit `auth-mode` wins, and a secret without one selects `secret`. MCP and gNMI also require TLS off loopback: a non-loopback MCP or gNMI listener without both TLS files configured is refused even when it authenticates, with the `set environment mcp tls` or `set environment gnmi tls` command that fixes it. The gRPC server also requires TLS off loopback, and the REST server listens on loopback only. <!-- source: internal/component/config/loader_extract.go -- MCPExposure, GNMIExposure --> <!-- source: cmd/ze/hub/mgmt_guard.go -- mcpMgmtListener, mgmtListenerFor --> <!-- source: internal/core/network/exposure.go -- Exposure --> <!-- source: cmd/ze/hub/mgmt_guard.go -- filterMgmtListener, mcpAuthModeAuthenticates --> <!-- source: cmd/ze/hub/main.go -- the four declaration sites and the call -->
