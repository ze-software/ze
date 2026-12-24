# Connected Routes (internal/plugins/connected)

Owns the `connected` system plugin that tracks interface address-added/removed events, publishes directly connected interface prefixes into the Loc-RIB of their route table (or via forked route-install RPC), and emits `connected:route-change` batches of each network instance, every entry with its route table, for cross-protocol redistribution (`events`), answers `show rib connected` as the `connected` protocol provider of `show rib`, together with its configuration and hidden-command YANG schemas (`yang`). Does not own the interface netlink monitor (`internal/component/iface`), the Loc-RIB store (`internal/core/rib/locrib`), or the redistribution orchestrator (`internal/plugins/redistribute`).

## Primary design document (read first)

- `docs/architecture/rib/unified-locrib.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and EventBus contracts |
| `ai/digests/rib.md` | End-to-end flow from route producers through Loc-RIB to sysrib and FIB |
| `docs/architecture/forked-route-install.md` | Route-install RPC path used when `connected` runs as a forked subprocess |
| `docs/architecture/iface/netlink-monitor.md` | Interface address-added/removed and replay event contracts |
| `docs/architecture/plugin/plugin-system.md` | Plugin registration, startup ordering, and process-boundary guarantees |
| `docs/guide/redistribution.md` | Operator-facing connected route import and redistribution semantics |
| `ai/rules/plugins.md` | Plugin self-containment and process-boundary obligations |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Connected route observer, Loc-RIB / forked route-install publication, interface address replay handling, the `show rib connected` provider, and plugin registration |
| `events` | Leaf redistribute producer identity (`ProtocolID`), OS-installed declaration, and typed `connected:route-change` EventBus handle |
| `yang` | Embeds and registers the `ze-connected-conf` configuration and `ze-connected-cmd` hidden-command YANG schema modules |
