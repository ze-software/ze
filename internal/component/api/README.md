# API Engine and Transports (internal/component/api)

Owns the shared command-execution and config-session engine (`APIEngine`) and the REST (`/api/v1/...`, OpenAPI) and gRPC (`ZeService`, `ZeConfigService`) transports that adapt external API calls onto Ze's single command dispatcher and YANG config editor. Does not own command implementations, authorization policy evaluation (`internal/component/authz`), or other external surfaces (`web`, `lg`, `gnmi`, `mcp`, `telemetry`).

## Primary design document (read first)

- `docs/architecture/api/architecture.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Public API stability, single command registry, and compile-tag rules |
| `ai/doors/api-surfaces.md` | Thin-adapter boundaries, REST/gRPC contracts, TLS/auth requirements, and traps |
| `ai/digests/api-ipc.md` | Traced request flow across REST, gRPC, `APIEngine`, and the dispatcher |
| `docs/architecture/api/commands.md` | Command metadata, argument matching, pipe chains, and answer shapes |
| `docs/architecture/api/json-format.md` | Kebab-case JSON keys and response envelopes |
| `docs/architecture/pki/tls-listeners.md` | TLS listener and certificate chain requirements |
| `docs/architecture/plugin/feature-gates.md` | Compile-out rules for `ze_rest` and `ze_grpc` |
| `docs/guide/api.md` | Operator-facing REST and gRPC endpoint, auth, and config-session reference |
| `ai/rules/cli.md` | Structured response and grammar rules shared across all surfaces |
| `ai/rules/user-facing-errors.md` | Error format owed on REST and gRPC responses |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Shared `APIEngine`, structured invocation builder, request/response types, config-session orchestration, config auth helpers, and OpenAPI schema generation |
| `grpc` | Gated (`ze_grpc`) gRPC transport server, protobuf conversions, login-service registration, and doctor checks |
| `grpc/yang` | Compiled YANG configuration module (`ze-grpc-conf.yang`) for the gRPC listener |
| `rest` | Gated (`ze_rest`) REST HTTP server, per-request authentication, JSON conversions, embedded Swagger UI assets, and login-service registration |
| `rest/yang` | Compiled YANG configuration module (`ze-rest-conf.yang`) for the REST listener |
| `yang` | Shared API YANG configuration module registration |
