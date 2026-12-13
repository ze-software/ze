# ExaBGP Wrapper Plugin (`internal/plugins/exabgp`)

Owns the `ze exabgp` CLI subcommand, the `ze exabgp plugin` bus-endpoint and standalone stdin/stdout script wrapper, the `bridgerun` script process runtime, and the migration command/RPC wiring. Does not own the pure-Go ExaBGP command/event translator or config migration parser (`internal/exabgp/`).

## Primary design document (read first)

`docs/architecture/exabgp-bridge.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `docs/architecture/config/exabgp-syntax.md` | ExaBGP configuration syntax parsed during `ze exabgp migrate` |
| `docs/exabgp/exabgp-migration.md` | Migration workflow, generated bus endpoints, and `rib { to disable; from enable; }` mapping |
| `docs/exabgp/exabgp-differences.md` | Documented behavioral differences between ExaBGP 4.2/5.0/6.0 and Ze |
| `docs/features/exabgp-compatibility.md` | Supported ExaBGP API compatibility surface and functional coverage |
| `docs/architecture/api/process-protocol.md` | External bus endpoint TLS handshake, Stage 1 declaration, and `base64` batch delivery |
| `ai/doors/system-plugins.md` | System-plugin tier boundaries, external-process contracts, traps, and gates |
| `ai/META-DECISIONS-SITUATIONAL.md` | Standing ExaBGP compatibility rulings ("ExaBGP compatibility" section) |
| `ai/rules/plugins.md` | Pure declarations (`sdk.RunOrDeclare`), process boundaries, and RPC reuse |
| `ai/patterns/plugin.md` | Plugin registration and file layout pattern |

## Packages here

- `.` — `ze exabgp` CLI entry point (`plugin` SDK/TLS and standalone stdin/stdout wrapper, `migrate` config/env command, and migration RPC handlers).
- `bridgerun` — Script process runtime (`Fleet`, `Script`, per-script bounded delivery queues, prioritized control/shutdown replies, base64 hot-path rendering, and bus capability scoping).
- `yang` — Embedded compiled YANG command schema (`ZeExabgpMigrationCmd`) for the ExaBGP migration RPCs.
