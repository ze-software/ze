# Serial Console Shell Wrapper (cmd/ze-serial-shell)

Owns the gokrazy target binary (`ze-serial-shell`) that prepares the serial console environment and launches the `ze` CLI as the appliance serial login shell. Does not own the CLI editor or session implementation (`internal/component/cli/`) or appliance image packaging (`internal/appliance/`, `deploy/appliance/`).

## Primary design document (read first)

- `docs/architecture/appliance-serial-login.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide boundaries and host-vs-target binary rules |
| `docs/architecture/appliance/README.md` | Index of appliance architecture documents |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Gokrazy package and `_gokrazy` build integration conventions |
| `ai/rules/platform-linux.md` | Linux-only appliance target binary rules |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Target `main` entry point wrapping `ze` as the gokrazy serial console login shell (with `_gokrazy/` packaging metadata) |
