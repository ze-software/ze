# Chaos MCP Server

`./le chaos run` includes an MCP (Model Context Protocol) server that lets AI assistants
query chaos test state, detect problems, and control the chaos scheduler.

## Starting

```bash
./le chaos run --mcp :8001 --mcp-token mcp-secret-token --web :8000 --peers 4 --routes 1000
```

The `--mcp` flag starts an HTTP MCP server on the given address. The `--web`
flag is required because the MCP server reads from the web dashboard's shared
state.

Every request needs the bearer token, on loopback too. Set it with
`--mcp-token`, or with `ze.chaos.mcp.token` in the environment to keep it out of
the process arguments. With neither, the run makes a random token and prints it
on stderr with the header to send:

```
le chaos run | MCP token: <token> (send it as Authorization: Bearer <token>)
```
<!-- source: internal/chaos/orchestrator/cli.go -- resolveMCPToken -->

Use `--ai-help` to print the tool definitions as JSON (for configuring AI
clients):

```bash
./le chaos run --ai-help
```

## Ze MCP Injection

The `--ze-mcp` option starts a separate MCP listener in the Ze daemon.
For example, this run exposes Ze commands on the loopback address at port 9718.

```bash
./le chaos run --ze-mcp 9718 --mcp-token mcp-secret-token
```
<!-- source: internal/chaos/orchestrator/cli.go -- ze-mcp -->

The scenario generator adds this listener to the Ze configuration, with the
token of the run as its secret. One token serves both `--mcp` and `--ze-mcp`.

```ze
environment {
    mcp {
        enabled true;
        auth-mode secret;
        secret "mcp-secret-token";
        server main {
            ip 127.0.0.1;
            port 9718;
        }
    }
}
```
<!-- source: internal/chaos/scenario/config.go -- GenerateConfig -->

## Tools

### chaos_status

Full snapshot of the chaos test state: peer counts, route counts, convergence
statistics (min/avg/max/p50/p90/p99 with histogram), per-family convergence,
throughput, scheduler `control` state (`status`, `paused`, `rate`), and
property results.

### chaos_problems

Filtered list of actionable issues. Returns an empty JSON array when healthy.
Problem types: missing-routes, peer-stuck-down, route-plateau, slow-convergence,
dropped-events, property-violation.

### chaos_peers

Per-peer detail. Omit the `peer` argument for a summary of all peers. Provide
a peer index for full detail including recent chaos history (last 5 actions).

### chaos_scenario

Static scenario metadata: seed, peer count.

### chaos_control

Control chaos scheduling and trigger synchronous faults in both fork and
`--in-process` modes. Actions: `pause`, `resume`, `trigger`, `rate`, `stop`.
For `trigger`, pass `chaos-action` (any registered action name), optional
`peer` (single index) or `peers` (index list, mutually exclusive with `peer`),
and optional `params` (string map of action parameters such as `count`,
`cycles`, `interval`, `drift`, `delay`, `duration`, `family`, `iface`, `addr`).
The call waits for the scheduler's verdict and returns JSON naming `dispatched`,
`blocked` (with reasons), and `dropped` peers; a trigger that reaches zero peers
or targets an unknown action or out-of-range peer fails with an MCP tool error.
<!-- source: internal/chaos/mcp/tools.go -- Provider.toolControl, chaosTools -->
<!-- source: internal/chaos/orchestrator/scheduler.go -- newControlDispatcher -->
<!-- source: internal/chaos/inprocess/chaos.go -- DispatchManualTrigger -->

### chaos_execute

Escape hatch for arbitrary orchestrator commands. Prefer the specific tools
when possible.

## Watchdog

The Watchdog is a report consumer that prints structured `PROBLEM:` lines to
stderr for real-time anomaly detection. It runs regardless of whether the MCP
server is enabled.

### Stateful anomalies (tracked over time)

| Anomaly | Detection |
|---------|-----------|
| Peer not reconnecting | No Established within 30s after Disconnected |
| Route count plateau | recv < sent AND no change for 10s |
| Route regression | recv decreased without chaos withdrawal |
| Convergence stall | No EOR within 2x warmup after Established |

### Instant anomalies (single event)

| Anomaly | Trigger |
|---------|---------|
| Error | EventError |
| Dropped events | EventDroppedEvents |
| Property violation | Property transitions pass to fail |

All problems are rate-limited: the same (anomaly-type, peer-index) pair prints
at most once per 10 seconds.

## Protocol

The chaos MCP server speaks JSON-RPC 2.0 over the MCP 2026-07-28 Streamable
HTTP transport at the `/mcp` endpoint. This server uses the same implementation
as the ze daemon's MCP server: `NewStreamable` with the chaos `ToolProvider`.
<!-- source: internal/chaos/orchestrator/run.go -- NewStreamable(Provider) mount -->

The transport is stateless, so every request stands alone: no handshake, no
session id to thread. Provider mode changes only which tools the server offers.
Provider mode does not change how the server validates a request. A chaos
request therefore carries the same standard headers and the same
`params._meta` block as any other MCP request.
<!-- source: internal/component/mcp/streamable.go -- StreamableConfig.Provider, handlePOST -->

The server uses `auth-mode secret` with the token of the run, so a request
without it is answered HTTP 401. This request matches the first example on this
page.
<!-- source: internal/component/mcp/bearer.go -- bearerAuthenticator.Authenticate -->

```bash
curl -s http://127.0.0.1:8001/mcp \
  -H 'Authorization: Bearer mcp-secret-token' \
  -H 'Content-Type: application/json' \
  -H 'MCP-Protocol-Version: 2026-07-28' \
  -H 'Mcp-Method: tools/call' \
  -H 'Mcp-Name: chaos_status' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{
        "name":"chaos_status","arguments":{},
        "_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28",
                 "io.modelcontextprotocol/clientCapabilities":{}}}}'
```
