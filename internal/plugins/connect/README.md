# SSH Credential Management CLI (internal/plugins/connect)

Owns the `ze connect` CLI root (`add`, `list`, `remove`, `default`) for storing and selecting SSH target credentials and defaults used by `ze cli` and remote operational commands. Does not implement the SSH client transport (`internal/component/cli/sshclient`) or the daemon SSH server (`internal/component/ssh`).

## Primary design document (read first)

- `docs/architecture/ssh/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and command-surface contracts |
| `ai/doors/commands-cli.md` | CLI root registration, error messages, and interactive input rules |
| `ai/doors/system-plugins.md` | Edge-tier plugin placement and CLI root conventions |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Local-only credential storage and bcrypt hash masking rules |
| `docs/architecture/system-architecture.md` | Hub and CLI credential workflow overview |
| `docs/architecture/zefs-format.md` | `zefs` file container format used to persist stored targets |
| `docs/guide/operations.md` | Operator-facing remote SSH connection workflows |
| `ai/rules/cli.md` | CLI grammar, exit codes, and non-TTY behavior |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | `ze connect` root command (`add`, `list`, `remove`, `default`) managing saved SSH target credentials |
