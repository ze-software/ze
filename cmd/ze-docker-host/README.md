# Docker Host Guest Binary (cmd/ze-docker-host)

Owns the Linux target binary (`ze-docker-host`) that gokrazy starts inside Ze's docker-host VM image to boot and supervise the guest and, when invoked through a `systemctl` symlink, run the Lima/Colima shim. Does not own the docker-host supervision and shim implementation (`internal/appliance/dockerhost/`) or the gokrazy image configuration (`deploy/appliance/docker-host/`).

## Primary design document (read first)

- `docs/architecture/appliance/docker-host.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide boundaries and host-vs-target binary rules |
| `docs/architecture/appliance/README.md` | Index of appliance image, kernel, and build architecture documents |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Gokrazy build tooling pins and cross-compilation constraints |
| `ai/rules/platform-linux.md` | Linux-only target binary and cross-compilation rules |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Linux `main` entry point dispatching `systemctl` shim invocations and guest supervision to `internal/appliance/dockerhost` |
