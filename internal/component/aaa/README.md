# AAA (internal/component/aaa)

Owns Ze's pluggable Authentication, Authorization, and Accounting (AAA) interface layer and priority-ordered backend registry (`Default`), shared login-service authorization checks, plugin command authorization seams, reserved internal identities, shared HTTP session storage, and AAA doctor checks. Does not implement concrete backends (`internal/component/authz`, `internal/component/tacacs`, `internal/component/radius`), which self-register via `init()` and are blank-imported once through `all`.

## Primary design document (read first)

- `docs/architecture/aaa-tacacs.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag contracts |
| `ai/doors/access-security.md` | AAA priority order, reject-vs-unreachable chain semantics, reload behavior, and security traps |
| `ai/digests/aaa-auth.md` | End-to-end login flow from listeners through the AAA chain to RBAC |
| `docs/architecture/api/architecture.md` | Per-transport identity and credential handling across REST, gRPC, and gNMI |
| `docs/architecture/api/commands.md` | Command registry and YANG RPC conventions for `show aaa` handlers |
| `docs/architecture/web-interface.md` | Web and looking-glass HTTP session cookie and `return_to` sanitization contracts |
| `docs/architecture/doctor-and-health-checks.md` | Doctor check and diagnostic code registration conventions |
| `docs/guide/authentication.md` | Operator-facing authentication configuration and login-service rules |
| `docs/guide/authorization.md` | Operator-facing RBAC profile and command authorization model |
| `ai/patterns/registration.md` | Self-registration and blank-import composition-root pattern |
| `ai/rules/plugins.md` | Feature-gate and self-containment obligations for optional backends |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Core AAA interfaces (`Authenticator`, `Authorizer`, `Accountant`), priority-ordered backend registry, chain evaluation, login-service checks, plugin command profile seam, reserved identities, and doctor checks |
| `all` | Hand-written composition root blank-importing `authz` and gated RADIUS/TACACS+ backends into `aaa.Default` |
| `cmd` | Engine-side RPC handler for `show aaa` accounting inspection |
| `httpsession` | Shared HTTP session store and `return_to` / `HX-Current-URL` sanitizer used by the web UI and looking glass |
