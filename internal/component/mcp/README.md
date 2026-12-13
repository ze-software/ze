# MCP Server (`internal/component/mcp`)

Owns Ze's Model Context Protocol (MCP) server surface (`ze_mcp`): Streamable HTTP transport (`2026-07-28`), JSON-RPC 2.0 request dispatch, dynamic tool generation from Ze's command registry plus handcrafted tools (`ze_execute`, `ze_reference`), per-request authentication (secret-list, OAuth/JWT/JWKS, RFC 9728 metadata, `"mcp"` login service registration, audit recording), MCP resources (`ui://`, `ze://triage`), form-mode elicitation and multi-round-trip requests, async tasks, cacheability hints, MCP Apps UI extension (`ui`), and doctor checks. Does not own the underlying command registry or dispatcher (`internal/component/command/`) or the hub listener mount (`cmd/ze/hub/service_mcp.go`).

## Primary design document (read first)

- `docs/architecture/mcp/overview.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide single command registry invariant (tools derive from the registry, never hand-added) |
| `ai/doors/api-surfaces.md` | External API surface rules, auth/TLS boundaries, and `ze_mcp` feature gate |
| `ai/digests/mcp.md` | Step-by-step MCP Streamable HTTP dispatch, auth, and tool generation flow |
| `docs/architecture/mcp/README.md` | Index of MCP architecture documentation |
| `docs/architecture/api/commands.md` | Command registry, `WriteInvocation`, and `AnswerSurface` rules driving MCP tool schemas |
| `docs/guide/mcp/overview.md` | Operator configuration, auth modes, and MCP client integration |
| `docs/guide/mcp/elicitation.md` | Form-mode elicitation and multi-round-trip request behavior |
| `docs/guide/mcp/tasks.md` | Server-directed async task lifecycle and polling contracts |
| `standards/rfc/short/rfc9728.md` | OAuth Protected Resource Metadata endpoint requirements |
| `ai/patterns/registration.md` | Login service and doctor check registration patterns |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Streamable HTTP server, JSON-RPC 2.0 dispatch, dynamic command-registry tool generator, auth/OAuth/JWT/JWKS, audit logging, resources, caching hints, elicitation/MRTR, async tasks, MCP Apps gate, login service registration, and doctor checks |
| `ui` | Embedded MCP Apps UI asset bundles (`embed.FS`) served via `ui://` resources |
| `yang` | Embeds and registers the MCP server configuration YANG schema module |
