# Password Hash Plugin (internal/plugins/passwd)

Implements the local `ze passwd` CLI subcommand, reading plaintext from an interactive terminal prompt or piped stdin, checking it against `config.PasswordWeakness`, and printing a `bcrypt.DefaultCost` hash suitable for `system.authentication.user.password`. Does not own user authentication, SSH password verification, or config secret masking (`internal/component/authz/`, `internal/component/ssh/`, `internal/component/config/`).

## Primary design document (read first)

`docs/architecture/ssh/fixit-bcrypt-hash-credential.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and CLI command surface contracts |
| `ai/doors/system-plugins.md` | System-plugin tier placement and boundaries |
| `docs/architecture/command-ownership.md` | Local CLI subcommand ownership and self-containment |
| `docs/architecture/aaa-tacacs.md` | Broader authentication architecture alongside local users |
| `docs/guide/authentication.md` | Operator authentication workflow and `ze passwd` examples |
| `ai/rules/cli.md` | CLI flags, exit codes, and stdin/TTY handling conventions |
| `ai/rules/user-facing-errors.md` | Operator error and warning message rules |

## Packages here

- `.` -- `ze passwd` CLI subcommand entry point, interactive/piped password reader, weakness warning, bcrypt hashing, and root command registration.
