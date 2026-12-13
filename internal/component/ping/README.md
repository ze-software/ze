# ICMP Ping Diagnostics (internal/component/ping)

Owns Ze's in-daemon ICMP ping command surface (`show ping`, `monitor ping`, and `resolve ping`), continuous streaming ping sessions, offline formatting, and its YANG command schema (`ze-ping`). Does not own low-level ICMP socket construction, Don't Fragment socket options, or error-queue draining (`internal/core/probe`), nor traceroute (`internal/component/traceroute`).

## Primary design document (read first)

- `docs/architecture/diagnostics/active-probes.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, command-surface, and process-boundary contracts |
| `ai/doors/forwarding.md` | Dataplane diagnostics boundaries and Linux socket expectations |
| `docs/architecture/api/commands.md` | Local, builtin, and streaming command registration and answer shapes |
| `docs/architecture/resolve.md` | Hostname and DNS resolution behavior used by `resolve ping` |
| `docs/architecture/diagnostics/production-diagnostics.md` | Active probes within Ze's in-daemon production diagnostic suite |
| `ai/patterns/cli-command.md` | Structural template for command handlers and YANG command schemas |
| `ai/rules/cli.md` | CLI grammar, structured data answers, and error reporting rules |

## Packages here

- `cmd` -- `show ping`, `monitor ping`, and `resolve ping` handlers, streaming session loop, and offline formatting
- `yang` -- Embedded and registered YANG command schema for the ping component
