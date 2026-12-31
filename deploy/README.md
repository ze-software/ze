# Deployment Assets and Kernel Profiles (deploy)

Owns Ze's deployment, appliance packaging, container, kernel build, and lab assets: gokrazy appliance configs (`appliance/`), Dockerfiles and compose configs (`deploy/docker/`), sample system config (`deploy/etc/`), GitHub notifier systemd units (`github-notifier/`), kernel builder CLI and installer/runtime kernel profiles and patches (`kernel/`), the pin of the VPP that Linux release downloads carry (`release/`, written by `./le build release vpp-pin`), and netlab/containerlab device templates (`netlab/`). Does not own the appliance Go builder libraries (`internal/appliance/`) or target binaries (`cmd/ze-installer`, `cmd/ze-serial-shell`, `cmd/ze-docker-host`).

## Primary design document (read first)

- `docs/architecture/appliance/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide boundaries and host-vs-target artifact separation |
| `docs/architecture/appliance/kernel-profiles.md` | Installer and runtime kernel config fragments, `.require` assertions, and patch series |
| `docs/architecture/appliance/builder.md` | Appliance image build pipeline consuming `deploy/appliance/` and `deploy/kernel/` |
| `docs/architecture/appliance/docker-host.md` | Docker-host gokrazy appliance image configuration |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Gokrazy build pins and extra-files packaging |
| `docs/architecture/appliance/installer-initrd.md` | Installer kernel and initrd pairing |
| `deploy/kernel/installer/README.md` | Installer kernel profiles for QEMU and real hardware |
| `deploy/netlab/README.md` | Netlab device templates and parser validation tests |
| `ai/rules/platform-linux.md` | Linux kernel bump, patch, and initrd rules |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `kernel/builder` | Standalone `ze-kernel-builder` Go CLI invoking `internal/appliance/kernelbuilder` to build appliance kernels in Docker |
| `appliance` | Gokrazy appliance definitions (`ze/`, `docker-host/`) with `config.json` and default `ze.conf`, and the hardware model files (`models/`, format in `models/README.md`) (non-Go) |
| `docker` | Production, runtime, and lab Dockerfiles, compose setup, and lab image tag tests |
| `etc` | Default `/etc/ze/ze.conf` configuration template (non-Go) |
| `github-notifier` | Systemd service, timer, and guard scripts for GitHub notification delivery (non-Go) |
| `kernel/installer` | Installer kernel `.config` and `.require` profiles (`qemu`, `hardware`, `hardware-kms`) (non-Go) |
| `kernel/runtime` | Runtime appliance kernel `.config`, `.require`, and Linux kernel patch series (non-Go) |
| `netlab` | Netlab/containerlab device templates, topologies, and golden configs (non-Go) |
