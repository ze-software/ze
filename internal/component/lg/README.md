# Looking Glass (`internal/component/lg`)

Owns Ze's Looking Glass HTTP/HTTPS server: server-rendered HTML peer/route views and topology/next-hop/trace graphs (`.templ` components), the read-only birdwatcher-compatible JSON API (`/api/looking-glass/`), RFC 8522 route lookup API, explicit `auth-mode` (`open`/`secret`/`user`) and per-user RBAC enforcement, `"looking-glass"` login service registration, AS-name resolution via the dispatcher, metrics, and doctor checks. Does not own the main configuration web UI (`internal/component/web/`) or the hub listener startup and auth-reload refusal checks (`cmd/ze/hub/`).

## Primary design document (read first)

- `docs/architecture/web-interface.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, `.templ` markup, and compile-tag contracts |
| `ai/doors/api-surfaces.md` | External HTTP surface contracts, auth/TLS rules, and `ze_lg` feature gate |
| `docs/architecture/api/birdwatcher-compat.md` | Normative specification for `/api/looking-glass/*` JSON endpoints and `snake_case` schema |
| `docs/architecture/pki/tls-listeners.md` | TLS rules for `open` vs `secret`/`user` modes and RFC 8522 endpoints |
| `docs/architecture/web-components.md` | Shared `.templ` rendering conventions and UI asset rules |
| `docs/architecture/doctor-and-health-checks.md` | Looking glass TLS and readiness doctor check conventions |
| `standards/rfc/short/rfc8522.md` | Normative RFC 8522 BGP looking-glass requirements |
| `ai/digests/web.md` | Web and looking-glass server rendering and auth flow |
| `ai/patterns/web-endpoint.md` | Pattern for adding HTTP routes and `.templ` views |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Looking glass HTTP server, auth/RBAC middleware, HTML `.templ` views, birdwatcher and RFC 8522 JSON handlers, topology/trace/next-hop graph builders, AS-name lookup, metrics, login service registration, and doctor checks |
| `yang` | Embeds and registers the looking-glass configuration YANG schema module |
