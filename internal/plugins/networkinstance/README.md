# Network Instance Plugin (`internal/plugins/networkinstance`)

Owns the `network-instance` system plugin: the YANG schemas for `network { instance <name> { ... } }` and `show network instance`, the config check that judges them, the `ze:reference "network-instance"` source, the declaration that a named instance needs the kernel or VPP data plane, and the command handler, which lists the interfaces of each instance: those of `default` from the config, those of a named instance from the kernel or VPP (`showOnVPP`). A second config check (`listener_address.go`) judges each listener entry in the instance it names: it refuses an address that only another instance holds, a loopback address in a named instance, and a named instance on VPP missing LCP/fib-kernel prerequisites. The names, tables, live removal/table-change diffing (`RemovedOrTableChangedInstances` in `internal/core/networkinstance/config.go`), and checks themselves are in `internal/core/networkinstance`, which other packages import. That package also holds the registry of features that cannot use an interface of a named instance. This plugin creates no device, table or rule: the interface component does, and this plugin depends on it. Pre-teardown scoped drain, listener closure, and protocol/FIB retirements run from `cmd/ze/hub` and `internal/component/plugin/server` ahead of Zone 2 `iface` teardown. The config check accepts a correct named instance on Linux, and refuses it on another system as its last step.

## Primary design document (read first)

- `docs/architecture/cli/command-namespacing.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and YANG config transaction contracts |
| `docs/architecture/plugin/plugin-system.md` | Plugin registration fields and startup stages |
| `docs/architecture/config/yang-config-design.md` | YANG constraints, references, and where a validator runs |
| `docs/architecture/api/commands.md` | Command shapes, `\| limit` keys, and default selectors |
| `ai/patterns/plugin.md` | Plugin registration and file layout pattern |

## Packages here

- `.` -- `network-instance` plugin registration, config tree validator, reference source, and `show network instance`.
- `yang` -- Embeds and registers `ze-network-instance-conf` and `ze-network-instance-cmd`. The `network-instance-name` type, which names the reference source of this plugin, is in `internal/component/config/yang/coreyang/ze-types.yang`.
