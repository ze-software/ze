# SSH Server (internal/component/ssh)

Owns Ze's embedded SSH server (`ze_ssh` feature gate): listener lifecycle, with each listener in the network instance its entry names, public-key and password authentication against the shared AAA bundle, interactive CLI and config-editor sessions, `exec` channel command dispatch with pipe rendering, registered SSH subsystems, login warnings and panic containment, doctor checks, and YANG configuration schema. Does not own the CLI editor model (`internal/component/cli`) or the daemon command dispatcher (`internal/component/plugin/server`).

## Primary design document (read first)

- `docs/architecture/ssh/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, command-surface, and compile-tag contracts |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Local-only hash-as-token restriction and credential masking contract |
| `docs/architecture/aaa-tacacs.md` | Shared AAA login bundle, login-service checks, and audit accounting |
| `docs/architecture/api/commands.md` | Shared dispatcher, pipe chain execution, and answer shapes |
| `docs/architecture/api/ipc_protocol.md` | Width-framed answer grammar for command responses |
| `docs/architecture/appliance/remote-operations.md` | Registered SSH subsystem ownership |
| `docs/architecture/system-architecture.md` | Hub wiring of the SSH listener and readiness checks |
| `docs/architecture/bfd.md`, "A listener follows the VRF device of its instance" | How a listener in a named network instance opens, waits and opens again |
| `docs/architecture/iface/management.md`, "A socket is named by its instance and its address" | `vrfnet.Endpoint`, which names each listener |
| `docs/architecture/doctor-and-health-checks.md` | Doctor check registration and diagnostic codes |
| `docs/guide/operations.md` | Operational SSH session behavior and panic containment |
| `ai/digests/cli-editor.md` | Traced SSH session, editor model, keystroke, dispatch, and commit flow |
| `ai/patterns/registration.md` | Login-service and doctor check registration patterns |

## Packages here

- `.` (`internal/component/ssh`) -- SSH listener lifecycle, public-key/password auth, interactive and `exec` sessions, subsystem registry, login warnings, panic guard, and doctor checks
- `yang` -- Embedded and registered SSH configuration YANG module
