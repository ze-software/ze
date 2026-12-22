# Ze Binary (cmd/ze)

Owns the main `ze` binary entry point, build-tag flavor wiring (`ze_core`, `ze_setup`, `ze_distro`, `ze_appliance`, `ze_le`), daemon hub lifecycle coordinator (`hub`), pre-start preparation seam (`startprep`), install and uninstall dispatchers, and local CLI command helpers. Does not own component or plugin implementations (`internal/component/`, `internal/plugins/`), developer tooling (`internal/le/`, which normal `ze` builds never link), or target appliance binaries (`cmd/ze-installer`, `cmd/ze-serial-shell`, `cmd/ze-docker-host`).

## Primary design document (read first)

- `docs/architecture/hub-architecture.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide contracts: process boundary, public `pkg/` API, compile tags, and registration |
| `docs/architecture/plugin-manager-wiring.md` | Two-phase plugin process spawn and protocol handshake wiring inside the hub |
| `docs/architecture/plugin/feature-gates.md` | `ze_<feature>` compile-out tags and build-tag composition rules |
| `docs/architecture/module-tiers.md` | Compile-out rules and tier dependency boundaries |
| `docs/architecture/api/commands.md` | Unified command registry, local vs daemon dispatch, and pipe grammar |
| `docs/architecture/cli/plugin-modes.md` | Action-first dispatch for `ze install`, `ze uninstall`, and plugin CLI modes |
| `docs/architecture/appliance/kernel-profiles.md` | Start-step driver-loading seam (`startprep`) on appliance devices |
| `docs/architecture/system-architecture.md` | Overall daemon, hub, and SSH command-channel architecture |
| `ai/digests/hub-engine.md` | Hub startup, service wiring, reload, and shutdown flow |
| `ai/patterns/registration.md` | Compile-time `init()` registration pattern across build-tag variants |
| `ai/rules/cli.md` | CLI command grammar, flags, exit codes, and structured output rules |
| `ai/rules/plugins.md` | Feature gates, plugin ownership, and command registration rules |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Main `ze` entry point, build-tag flavor wiring, top-level verb dispatch, health revert, and help formatting |
| `hub` | Daemon hub coordinator wiring config storage, AAA, API surfaces (REST, gRPC, gNMI, MCP, SSH, web), plugin manager, and live reload |
| `install` | Action-first dispatcher for `ze install` (host state, systemd service, and remote provisioning; it places no binary) |
| `cmd/ze/internal/cmdutil` | Shared CLI verb tree-walking, local handler lookup, validation, flag extraction, and help utilities |
| `cmd/ze/internal/helpfmt` | Compatibility shim re-exporting `internal/core/helpfmt` for `cmd/ze` callers |
| `cmd/ze/internal/ssh/client` | Compatibility shim re-exporting `internal/component/cli/sshclient` for `cmd/ze` callers |
| `cmd/ze/internal/suggest` | Compatibility shim re-exporting `internal/core/suggest` for `cmd/ze` callers |
| `startprep` | Registry of pre-startup steps executed by `ze start` before opening config storage or enumerating interfaces |
| `uninstall` | Action-first dispatcher for `ze uninstall` (binary and systemd service removal) |
