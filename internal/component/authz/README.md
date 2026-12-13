# Authorization (internal/component/authz)

Owns local password and SSH public-key authentication (`LocalAuthenticator`), RBAC profile-based command authorization (`Store`, built-in `admin` and `read-only` profiles, `run` and `edit` rule evaluation), the `authz-profile` YANG reference source, login-service profile checks, and the `ze-authz-conf` YANG schema. Does not own the pluggable AAA registry (`internal/component/aaa`) or remote TACACS+/RADIUS protocol clients (`internal/component/tacacs`, `internal/component/radius`).

## Primary design document (read first)

- `docs/architecture/aaa-tacacs.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and single-schema contracts |
| `ai/doors/access-security.md` | Local backend priority (200), live credential revocation, and RBAC boundaries |
| `ai/digests/aaa-auth.md` | End-to-end login and command authorization flow across all management surfaces |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Credential hashing and password-masking rules |
| `docs/architecture/api/architecture.md` | How REST, gRPC, and other listeners bind authenticated profiles and enforce authorization |
| `docs/architecture/doctor-and-health-checks.md` | Diagnostic code registration for authorization doctor findings |
| `docs/guide/authentication.md` | Operator-facing local user and authentication configuration |
| `docs/guide/authorization.md` | Built-in `admin`/`read-only` profiles and rule-matching semantics |
| `docs/guide/operator-access-rbac.md` | Operator RBAC model and cross-surface credential revocation |
| `ai/rules/config.md` | YANG schema and `ze:reference` validation rules |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Local credential authenticator, RBAC profile `Store` and rule matcher, built-in profiles, `authz-profile` YANG reference source, login-profile helpers, AAA backend registration, and doctor codes |
| `yang` | Compiled YANG module (`ze-authz-conf.yang`) augmenting `/system` with `authentication` and `authorization` |
