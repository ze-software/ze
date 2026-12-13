# Traffic Control Commands (`internal/plugins/traffic-cmd`)

Owns the YANG command schema (`ze-traffic-cmd.yang`) for `show traffic control` (`ze-traffic:show-traffic`), container-merging onto the shared `show traffic` namespace. Does not implement the `show traffic control` RPC handler or formatting (`internal/component/traffic/cmd/`) or eBPF traffic accounting (`internal/plugins/trafficusage/`).

## Primary design document (read first)

- `docs/architecture/traffic/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, YANG schema, and single command registry contracts |
| `ai/doors/system-plugins.md` | Command-only plugin shape, ownership boundaries, and command-contract gates |
| `docs/architecture/command-ownership.md` | Ownership split between command YANG schemas and component handlers |
| `docs/architecture/api/commands.md` | Command registry, YANG RPC contracts, and `\| limit name` narrowing |
| `internal/component/traffic/README.md` | Companion component implementing the `show traffic control` handler and formatters |
| `ai/patterns/cli-command.md` | Layout and registration pattern for CLI commands |
| `ai/rules/plugins.md` | Plugin self-containment and command ownership obligations |

## Packages here

- `yang` -- Embeds and registers the compiled `ze-traffic-cmd` YANG command schema module.
