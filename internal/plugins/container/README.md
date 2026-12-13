# OCI Container Runtime (internal/plugins/container)

Owns Ze's OCI container runtime plugin (`ze_container` feature gate): container supervision, overlay rootfs, init role, and sibling seams (`.`), digest-addressed OCI image fetching and storage (`imagestore`), pull-only OCI registry client (`registry`), per-network bridges and outbound NAT/port publishing (`network`), Linux seccomp-BPF syscall filters (`seccomp`), and configuration/command YANG modules (`yang`). Does not own generic interface or firewall dataplane backends (`internal/component/iface`, `internal/plugins/firewall`).

## Primary design document (read first)

- `docs/architecture/container/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag contracts |
| `ai/doors/system-plugins.md` | Edge-tier plugin placement, feature gates, and verification gates |
| `docs/architecture/container/runtime.md` | Supervisor lifecycle, overlay rootfs, init role, seccomp, and sibling seams |
| `docs/architecture/container/image-store.md` | OCI image fetch worker, digest store layout, layer application, and publication |
| `docs/architecture/container/network.md` | Per-network bridges, namespace links, port publishing, and firewall tables |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Firewall table reservation and shutdown cleanup for container networking |
| `docs/architecture/doctor-and-health-checks.md` | Container runtime, kernel capability, and image-store doctor checks |
| `docs/architecture/api/commands.md` | Container listing and image command answer shapes and dispatch |
| `docs/architecture/plugin/feature-gates.md` | `ze_container` compile-out boundary and dependency rules |
| `ai/rules/plugins.md` | Plugin self-containment, declaration, and process-boundary obligations |
| `ai/rules/platform-linux.md` | Linux-only build tags for container namespaces, mounts, and seccomp |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Container supervisor, config verification, overlay rootfs, init role, output capture, sibling seams, image/list commands, and doctor checks |
| `imagestore` | Digest-addressed OCI image store, fetch queue, layer extraction, atomic publication, and state-store bindings |
| `network` | Container bridge networks, veth namespace attachment, IP addressing, port publishing, and NAT/firewall table translation |
| `registry` | Pull-only OCI registry HTTP client handling references, manifests, digest-verified blobs, and token authentication |
| `seccomp` | Architecture-specific Linux syscall tables (`x86_64`, `aarch64`) and seccomp-BPF filter loading |
| `yang` | Embeds and registers the container configuration and command YANG schema modules |
