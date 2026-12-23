# Policy Routing Plugin (internal/plugins/policyroute)

Implements policy-based routing (`policy { route <name> }`) by lowering policies into a single `ze_pr` nftables prerouting table for packet marking and programming corresponding Linux `ip rule` and auto-allocated routing tables (`internal/core/iprule`). Reads `policy` group definitions (`address-group`, `port-group`, `interface-group`, `mark-group`, `mac-group`) via `ConfigReads` to lower `@<name>` references into shared `pg*_` kernel sets in `ze_pr`, and `interface` and `network` for the addresses a next hop waits for and the members of network instances; does not own the shared firewall model or nftables backend (`internal/component/firewall/`, `internal/plugins/firewall/`).

## Primary design document (read first)

`docs/architecture/policyroute/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag (`ze_policyroute`) contracts |
| `docs/architecture/policyroute/policy-routing.md` | Detailed `ze_pr` table construction, `policy` group lowering, mark/table allocation, and `ip rule` diffing |
| `docs/architecture/policyroute/netlink-int-field-truncation.md` | Linux netlink `int` field truncation boundary for `uint32` table/rule values |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Multi-owner `ze_` table registration and shutdown flush rules |
| `docs/architecture/doctor-and-health-checks.md` | Policy-routing doctor checks and diagnostic codes |
| `docs/architecture/api/commands.md` | `show policy-route` command registration and answer shapes |
| `docs/guide/policy-routing.md` | Operator configuration and CLI reference for policy routing |
| `ai/rules/platform-linux.md` | Linux-only rtnetlink rules and non-Linux stubs |

## Packages here

- `.` -- Policy-routing plugin registration, config parsing/model, `policy` group resolution, fwmark/auto-table allocator, nftables `ze_pr` translation, `ip rule` diff/apply with its undo, the network instance and member of a policy, the arrival rule and the guards of members, the hold that drops the packets of an interface while it is out of its network instance, the two operations of a commit that moves such an interface, the worker that repairs next-hop routes, fills the guards and finishes an install or a stop that is not settled, the boot effect that removes what an earlier process left, doctor checks, and `show` handlers.
- `yang` -- Embedded compiled YANG command (`ze-policyroute-cmd.yang`) and configuration (`ze-policyroute-conf.yang`) schemas for policy routing.
