# Chaos MCP

## Meta

| Field | Value |
|-------|-------|
| Name | Chaos MCP |
| Page | docs/guide/mcp/chaos.md |
| Kind | dev-tool |
| Subsystem | evidence |
| Scope | complete |
| Level | supported |
| Components | internal/chaos/mcp, internal/chaos/watchdog |
| Real-path tests | test/chaos-web/mcp-control.ci, test/chaos-web/mcp-problems.ci, test/chaos-web/mcp-resources-served.ci, test/chaos-web/mcp-status.ci |
| Docs | docs/guide/mcp/chaos.md |
| Doc review | 2026-11-28: The six entries in mcp/tools.go match the chaos guide, `toolStatus` includes `StatsByFamily`, and the watchdog records the listed PROBLEM lines. |
| Defect review | 2026-10-07: no journal row or immediate spec names internal/chaos/mcp |

## Description

AI-queryable chaos test state via MCP: 6 tools (status, problems, peers, scenario, control, execute), Watchdog anomaly detector with structured PROBLEM lines, per-family convergence tracking. Every request needs a bearer token, on loopback too: the one `--mcp-token` or `ze.chaos.mcp.token` gives, or a random one the run prints at start <!-- source: internal/chaos/mcp/tools.go -- chaos MCP tools --> <!-- source: internal/chaos/orchestrator/cli.go -- resolveMCPToken --> <!-- source: internal/chaos/watchdog/watchdog.go -- Watchdog consumer -->
