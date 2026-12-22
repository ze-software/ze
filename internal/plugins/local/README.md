# Local Install Plugin (internal/plugins/local)

Implements the local `ze install` and `ze uninstall` CLI subcommands that prepare a host for a Ze a release archive already placed: they create its state, set up its service, list its versions, verify a release archive, and check and prepare a removal. They install and replace no binary: the launcher (`internal/core/installlayout/launcher.sh`) extracts archives and deletes versions. Does not own network/PXE provisioning (`internal/plugins/provision/`) or appliance disk imaging (`internal/appliance/`).

## Primary design document (read first)

`docs/architecture/cli/plugin-modes.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and CLI command surface contracts |
| `docs/architecture/command-ownership.md` | Local CLI subcommand ownership and removal-test rules |
| `docs/architecture/appliance/release-build.md` | Version layout, and what the launcher and the program owe each other |
| `docs/guide/ze-install.md` | Operator installation and uninstallation workflow documented for users |
| `ai/rules/cli.md` | CLI grammar, exit codes, and output conventions |
| `ai/rules/user-facing-errors.md` | Operator error message structure (what, why, exact fix) |

## Packages here

- `.` -- Local `ze install` and `ze uninstall` CLI entry points: state and service setup, version listing, removal checks, release archive verification, and root command registration.
