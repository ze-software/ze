# TACACS+ (internal/component/tacacs)

Owns Ze's RFC 8907 TACACS+ client and compile-out-able (`ze_tacacs`) AAA backend: packet framing and body obfuscation, TCP server failover, the check that tells whether a server that is down answers again (`server_down.go`), authentication (`Authenticator`), per-command authorization (`Authorizer`), START/STOP command accounting (`Accountant`), server-reachability doctor checks, and the offline `ze tacacs` probe CLI. Does not own the AAA backend chain, the up and down state of the servers, or local RBAC/bcrypt fallback (`internal/component/aaa`, `internal/component/authz`).

## Primary design document (read first)

- `docs/architecture/aaa-tacacs.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and compile-tag boundary contracts |
| `standards/rfc/short/rfc8907.md` | Normative RFC 8907 TACACS+ wire format and MUST/MUST NOT requirements |
| `docs/architecture/plugin/feature-gates.md` | Compile-out rules for the `ze_tacacs` feature gate |
| `docs/architecture/doctor-and-health-checks.md` | Reachability doctor check and diagnostic code registration |
| `docs/guide/tacacs.md` | Operator TACACS+ configuration and CLI probe documentation |
| `docs/guide/authentication.md` | Login authentication flow across SSH, web, REST, and gRPC |
| `ai/digests/aaa-auth.md` | End-to-end AAA bundle assembly and login flow |
| `ai/patterns/registration.md` | AAA backend and doctor check registration patterns |
| `ai/rules/rfc-compliance.md` | RFC quoting, wire diagrams, and discrimination rules |

## Packages here

- `.` (`internal/component/tacacs`) -- RFC 8907 packet codec, TCP failover client, authen/author/acct protocol handlers, AAA backend adapters, YANG config extraction, panic guard, and reachability doctor check
- `cli` -- Offline `ze tacacs` subcommand for probing configured TACACS+ server reachability
- `yang` -- Compiled `ze-tacacs-conf.yang` schema registration
