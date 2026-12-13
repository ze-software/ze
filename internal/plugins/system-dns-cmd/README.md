# System DNS Command Plugin (`internal/plugins/system-dns-cmd`)

Owns the `show system dns` command handler (`cmd`) and its YANG command schema (`ze-system-dns-cmd`), displaying learned upstream DNS resolver records and every `dns-source` consumer's active server selection from the daemon's resolver registry. Does not own DNS server selection logic (`internal/component/config/system`), shared DNS source types (`internal/core/dnssource`), or the LAN recursive forwarder (`internal/plugins/dnsresolver`).

## Primary design document (read first)

- `docs/architecture/dns/lan-resolver.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and single command registry contracts |
| `ai/doors/system-plugins.md` | Command-only plugin shape, ownership boundaries, and command-contract gates |
| `docs/features/dns-resolver.md` | Learned resolver sources, `dns-source` selection, and `show system dns` contract |
| `docs/architecture/dns/README.md` | Index of DNS services architecture documents |
| `docs/architecture/api/commands.md` | Builtin RPC registration, column ordering, and answer shapes |
| `docs/architecture/command-ownership.md` | Command self-containment and removal-test rules |
| `ai/digests/dns-services.md` | End-to-end DNS services and resolver selection flow |
| `ai/patterns/cli-command.md` | Registration pattern for daemon `show` commands |

## Packages here

- `cmd` -- Registers and implements the `show system dns` RPC handler and display metadata over the daemon's resolver registry.
- `yang` -- Embeds and registers the compiled `ze-system-dns-cmd` YANG command schema module.
