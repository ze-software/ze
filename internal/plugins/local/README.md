# Local Install Plugin (internal/plugins/local)

Implements the local `ze install` and `ze uninstall` CLI subcommands that install, replace, list versions of, and remove native Ze binaries and scaffold their local configuration directory on a host. Does not own network/PXE provisioning (`internal/plugins/provision/`) or appliance disk imaging (`internal/appliance/`).

## Primary design document (read first)

`docs/architecture/cli/plugin-modes.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and CLI command surface contracts |
| `ai/doors/system-plugins.md` | System-plugin tier placement and boundaries |
| `docs/architecture/command-ownership.md` | Local CLI subcommand ownership and removal-test rules |
| `docs/architecture/appliance/release-build.md` | Version layout and release binary metadata read during install/replace |
| `docs/guide/ze-install.md` | Operator installation and uninstallation workflow documented for users |
| `ai/rules/cli.md` | CLI grammar, exit codes, and output conventions |
| `ai/rules/user-facing-errors.md` | Operator error message structure (what, why, exact fix) |

## Packages here

- `.` -- Local `ze install` and `ze uninstall` CLI entry points, native binary installation/replacement, version management, and root command registration.
