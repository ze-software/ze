# Traceroute (internal/component/traceroute)

Owns Ze's in-daemon ICMP traceroute and batch probe-round commands (`show traceroute`, `monitor traceroute`, `resolve traceroute`, `show probe-round`), running per-hop TTL/hop-limit discovery over raw ICMP sockets with quoted-header reply matching and Don't Fragment path-MTU reporting. Does not own the shared ICMP socket constructor or error-queue parser (`internal/core/probe`) or echo-only ping commands (`internal/component/ping`).

## Primary design document (read first)

- `docs/architecture/diagnostics/active-probes.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and single-command-registry contracts |
| `ai/doors/forwarding.md` | Dataplane diagnostics boundaries and Linux socket rules |
| `docs/architecture/resolve.md` | Target hostname resolution and source-address family binding |
| `docs/architecture/api/commands.md` | Command registry, streaming handlers, and JSON answer shapes |
| `docs/architecture/diagnostics/path-mtu.md` | Shared Don't Fragment probing and next-hop MTU reporting conventions |
| `docs/guide/command-reference.md` | Operator command syntax for traceroute and probe-round verbs |
| `ai/patterns/cli-command.md` | Command registration and YANG RPC handler pattern |
| `ai/rules/cli.md` | CLI grammar, error formatting, and output contract rules |

## Packages here

- `cmd` -- Per-hop ICMP traceroute engine, streaming session, live `monitor traceroute`, `resolve traceroute`, `show probe-round` batch prober, and offline refusal handler
- `yang` -- Compiled `ze-traceroute-cmd.yang` command schema registration
