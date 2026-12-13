# Gokrazy Management Proxy (`internal/component/gokrazy`)

Owns the reverse proxy handler mounted on Ze's web server at `/gokrazy/` that forwards authorized requests to the gokrazy management Unix socket (`/run/gokrazy-http.sock`), enforcing a per-page authorization gate mapped to Ze commands, refusing unsupported handlers (`/divert`, `/uploadtemp/`, `/poweroff`), injecting gokrazy Basic Auth only on forwarded requests, and rewriting HTML/JS paths and CSP headers. Does not own appliance image building, installation, or OTA push (`internal/appliance/`), nor the web server auth middleware that supplies the caller identity (`internal/component/web/`).

## Primary design document (read first)

- `docs/architecture/appliance/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and component-boundary contracts |
| `ai/doors/appliance.md` | Appliance subsystem boundaries, gokrazy runtime assumptions, and verification gates |
| `docs/guide/appliance.md` | Operator contract for the `/gokrazy/` management UI proxy and gated pages |
| `docs/guide/authorization.md` | Authorization profiles and Ze commands that grant access to forwarded gokrazy pages |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Pinned gokrazy runtime layout and handler assumptions |
| `docs/architecture/web-interface.md` | Web server mount point, auth middleware, and CSP interaction |
| `ai/rules/user-facing-errors.md` | Operator error structure (`opererr.New`) returned by refused proxy requests |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Reverse proxy handler (`Handler`), HTML/JS path and CSP rewriter, and per-page authorization gate (`gate.go`) for `/gokrazy/` |
