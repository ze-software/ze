# BGP Command Plugins (`internal/component/bgp/plugins/cmd`)

Owns the in-daemon BGP command handler packages: on-demand route announcement, recent-UPDATE cache operations, named route commit transactions, event monitoring, peer lifecycle and introspection, policy chain inspection and dry-run testing, raw message injection, RIB command forwarding, and route update parsing. Does not own the central command dispatcher (`internal/component/plugin/dispatch/`) or BGP reactor session state (`internal/component/bgp/reactor/`).

## Primary design document (read first)

`docs/architecture/api/commands.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and boundary contracts |
| `docs/architecture/bgp/README.md` | BGP engine architecture, reactor, policy chain, and wire path |
| `docs/architecture/bgp/on-demand-origination.md` | Tracked on-demand route announcement and withdrawal (`internal/component/bgp/plugins/cmd/announce`) |
| `docs/architecture/bgp/peeringdb-prefix-update.md` | PeeringDB max-prefix refresh workflow (`internal/component/bgp/plugins/cmd/peer`) |
| `docs/architecture/bgp/replay-cursor.md` | Replay cursor control and batching (`internal/component/bgp/plugins/cmd/update`) |
| `docs/architecture/api/update-syntax.md` | Route announcement text and attribute syntax (`internal/component/bgp/plugins/cmd/update`, `internal/component/bgp/plugins/cmd/raw`) |
| `docs/architecture/api/process-protocol.md` | Plugin RPC framing and command forwarding |
| `docs/architecture/cli/command-verbs.md` | Verb-first command taxonomy and reset verbs |
| `docs/architecture/cli/output-and-pipes.md` | Structured output, `limit` keys, and pipe rendering |
| `docs/architecture/doctor-and-health-checks.md` | Doctor checks and diagnostic codes owned by command packages |
| `docs/architecture/plugin/plugin-system.md` | Registration-based command and YANG discovery |
| `ai/rules/cli.md` | CLI grammar, flags, exit codes, and agent-facing output contracts |

## Packages here

- `.` — Parent directory grouping the in-daemon BGP command sub-packages (contains no direct Go files).
- `announce` — On-demand BGP route origination (`announce`/`withdraw`) command handlers, blackhole agreement checks, and doctor codes.
- `announce/yang` — Embedded compiled YANG schema for BGP announce commands.
- `cache` — BGP recent-UPDATE cache operation command handlers.
- `cache/yang` — Embedded compiled YANG schema for BGP cache commands.
- `commit` — Named BGP route commit transaction command handlers and open-transaction doctor checks.
- `commit/yang` — Embedded compiled YANG schema for BGP commit commands.
- `monitor` — BGP live event monitoring command handlers, formatting, and value-kind validators.
- `monitor/yang` — Embedded compiled YANG schema for BGP monitor commands.
- `peer` — BGP peer lifecycle, admin, introspection, summary, reset, PeeringDB max-prefix update, and fleet-sample command handlers.
- `peer/yang` — Embedded compiled YANG schema for BGP peer commands.
- `policy` — Policy chain inspection and dry-run evaluation (`show policy chain`, `show policy test`) command handlers.
- `policy/yang` — Embedded compiled YANG schema for BGP policy inspection commands.
- `raw` — Raw BGP wire message injection command handlers.
- `raw/yang` — Embedded compiled YANG schema for BGP raw injection commands.
- `rib` — Registers the `bgp` protocol provider on `show rib` (`request bgp rib provider-query`, forwarding to `bgp-rib`'s hidden `request bgp rib query-routes` and `bgp-adj-rib-in`'s hidden queries), its answer declarations, and CLI proxies for RIB clear/inject/withdraw/fastpath/fleet-source commands.
- `rib/yang` — Embedded compiled YANG schema for BGP RIB commands.
- `update` — BGP text and wire UPDATE announcement/withdrawal parsing, replay cursor control, and recovery command handlers.
- `update/yang` — Embedded compiled YANG schema for BGP update commands.
