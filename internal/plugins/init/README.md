# Init Bootstrap Plugin (`internal/plugins/init`)

Owns the `ze init` root CLI command, the `install.RegisterBootstrap` hook, and the `seedinit.Register` child runner that initialize a live Ze config store (interactive, `--automatic`, `--managed`, or `--from <source>` import) or build an appliance seed artifact (`--seed`). Does not own the underlying config storage backends or atomic store publication primitives (`internal/component/config/storage/`).

## Primary design document (read first)

- `docs/architecture/storage-backends.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and external operator contracts |
| `ai/doors/system-plugins.md` | System-plugin tier boundaries and registration rules |
| `docs/architecture/fleet-config.md` | Managed (fleet) bootstrap flags (`--managed`, `--hub-ca`, `--hub-trust-first-use`) |
| `docs/architecture/cli/plugin-modes.md` | Setup-mode root commands and offline CLI behavior |
| `docs/features/interfaces.md` | Automatic interface detection and loopback listener selection during `--automatic` init |
| `docs/guide/ze-install.md` | Operator bootstrap and appliance seed workflow |
| `ai/rules/cli.md` | Flag inventory (`RegisterCommandFlags`), exit codes, and error formatting |
| `ai/rules/user-facing-errors.md` | Plain-English bootstrap failure messages and recovery commands |

## Packages here

- `.` -- `ze init` root command (`main.go`), noninteractive `--automatic` bootstrap (`automatic.go`), `--seed` child builder (`seed.go`), and command/flag/bootstrap hook registration (`register.go`).
