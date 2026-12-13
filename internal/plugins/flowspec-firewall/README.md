# FlowSpec Firewall Bridge Plugin (`internal/plugins/flowspec-firewall`)

Owns the `flowspec-firewall` plugin that subscribes to selected BGP FlowSpec routes on the EventBus, translates FlowSpec NLRI components and traffic-filtering extended communities into abstract `firewall.Table` rules and chains, and registers its reserved firewall tables with `internal/component/firewall`. Does not own BGP FlowSpec wire parsing (`internal/core/bgp/nlri/`) or dataplane nftables/VPP lowering (`internal/plugins/firewall/`).

## Primary design document (read first)

- `docs/architecture/firewall/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag contracts |
| `ai/doors/system-plugins.md` | System-plugin tier boundaries and EventBus envelope traps |
| `ai/doors/forwarding.md` | Multi-owner firewall table registry rules and dataplane boundaries |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Reserved table ownership (`register_tables.go`) and atomic reconcile rules |
| `docs/architecture/wire/nlri-flowspec.md` | BGP FlowSpec NLRI components, numeric operator ranges, and extended-community actions |
| `docs/guide/flowspec-protected-router.md` | Operator workflow and protected-router FlowSpec-to-firewall behavior |
| `ai/digests/firewall.md` | End-to-end firewall table registration and lowering flow |
| `ai/rules/plugins.md` | Pure declarations, EventBus replay requests, and process-boundary rules |

## Packages here

- `.` -- FlowSpec-to-firewall bridge plugin (`flowspec-firewall`): EventBus replay and selected-route consumer, numeric-range and transport/rule-chain translator, state tracking, reserved firewall table registration, and metrics.
