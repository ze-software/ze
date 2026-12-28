# Systemd Service Management Plugin (`internal/plugins/systemd`)

Owns `ze install systemd` and `ze uninstall systemd`: generating, verifying, installing, enabling, disabling, and removing the Ze systemd service unit (`ze.service`) and single-source VPP dataplane unit setup (`ze-vpp@.service`, root-owned DPDK card helper `vppcard.sh` / `BuildVPPCardHelper`, polkit authorization rule, `tmpfiles.d`, and `/dev/vhost-net` udev ACL fragment), native binary ownership and trust checks, card return (`returnRecordedVPPCards`), and the systemd service readiness doctor check. Does not own the top-level `ze install` / `ze uninstall` dispatcher (`cmd/ze/install/`, `cmd/ze/uninstall/`) or the daemon's own signal/drain handler (`cmd/ze/hub/`).

## Primary design document (read first)

- `docs/architecture/cli/plugin-modes.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, CLI surface, and user-facing error contracts |
| `docs/architecture/appliance/release-build.md` | Installed binary layout, permissions, and trust assumptions for Linux deployments |
| `docs/architecture/behavior/signals.md` | Graceful drain and stop signal contract between systemd units and the daemon |
| `docs/architecture/doctor-and-health-checks.md` | Doctor check registration and diagnostic codes |
| `docs/guide/ze-install.md` | Operator installation and systemd unit setup workflow |
| `docs/guide/operations.md` | Operational lifecycle, reload, and drain behavior under systemd |
| `ai/rules/platform-linux.md` | Linux-only ownership checks and non-Linux stub conventions |
| `ai/rules/cli.md` | CLI flags, exit codes, and operator-facing error text |

## Packages here

- `.` -- `ze install systemd` and `ze uninstall systemd` handlers, unit file generation, native service ownership/trust verification, Linux/non-Linux helpers, and doctor check registration.
