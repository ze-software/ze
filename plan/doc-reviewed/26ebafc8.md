# Reviewed claims: session 26ebafc8

Each row records a docs claim a reader compared with a change that preserves
behavior. The rules and the check that reads this table are in
`docs/contributing/documentation-testing.md`.

| Doc | Source | Symbol | Commit | Reason |
|-----|--------|--------|--------|--------|
| `docs/contributing/running-commands.md` | `internal/le/rfc/scope.go` | `admitScope` | `99cb3d5d85` | the change refuses a value still in angle brackets; the page's claim is that a refused owner request keeps its operands and session identity, which the change does not touch |
| `docs/features/interfaces.md` | `internal/component/vpp/startupconf.go` | `GenerateStartupConf` | `e80ad957df` | the change enables `tap_plugin.so` when LCP is on; the page's claims are about which MTU a linux-cp tap takes and what `lcp sync` does, and both still hold |
| `docs/guide/monitoring.md` | `cmd/ze/hub/ssh_monitor_session.go` | `sshLiveViewAdmission` | `459780edc5` | the change adds an admission for the AI views; the dashboard, `monitor ping` and `monitor traceroute` are still authorized as typed and accounted from open to close, as the page says |
| `features/installation.md` | `internal/install/disk/run.go` | `runHTTP` | `dd32ddcc44` | the change names the partition with a constant whose value is the same 4; what the page says of growth at install and of its warning still holds |
| `docs/architecture/appliance/kernel-profiles.md` | `internal/component/iface/config_apply.go` | `applyConfigPass` | `627efbc392` | the change records and restores a device's original MAC; an `ethernet` entry whose device is absent is still skipped until the next commit |
| `docs/guide/appliance.md` | `internal/component/iface/config_apply.go` | `applyConfigPass` | `627efbc392` | the change records and restores a device's original MAC; a late interface still gets its configuration at the next commit only |
| `docs/guide/netlab.md` | `internal/component/iface/config_apply.go` | `applyConfigPass` | `627efbc392` | the change writes a MAC only where Ze recorded one or a configured one was removed; an empty block still manages no address and clears the same IPv6 settings |
| `docs/guide/pppoe.md` | `internal/component/iface/config_apply.go` | `applyConfigPass` | `627efbc392` | the change can write a MAC when a configured one is removed; the page's claim is about the addresses and MTU of an entry with no unit, which it does not touch |
| `docs/architecture/config/transaction-protocol.md` | `internal/component/iface/register.go` | `runEngine` | `627efbc392` | the change installs the plugin's state handle at start; how long the interface operation journals live is not touched |
| `docs/architecture/l2tp/cpe-1-pppoe-client.md` | `internal/component/iface/register.go` | `runEngine` | `627efbc392` | the change installs the plugin's state handle at start; the PPPoE client parsing, reconciliation and registry the page describes are not touched |
| `docs/architecture/plugin/plugin-system.md` | `internal/component/iface/register.go` | `runEngine` | `627efbc392` | the change installs the plugin's state handle after the handshake; interface Configure still applies on the kernel before BGP starts, and VPP still settles later |
| `docs/guide/health-checks.md` | `internal/component/iface/register.go` | `runEngine` | `627efbc392` | the change installs the plugin's state handle at start; a backend that fails to close is still reported as the row says |
| `docs/guide/redistribution.md` | `internal/component/iface/register.go` | `runEngine` | `627efbc392` | the change installs the plugin's state handle at start; the replay request `connected` sends is still answered the same way |
| `features/interfaces.md` | `internal/component/iface/config_bond_apply.go` | `releaseRemovedAggregatorMembers` | `627efbc392` | the function now also answers which bond members it released; removed members are still released before any member is added |
| `features/interfaces.md` | `internal/component/iface/config_bond_apply.go` | `enslaveBondMembers` | `627efbc392` | the change records a member's original MAC before it joins; the order and the reload handling the page describes are unchanged |
| `docs/contributing/documentation-testing.md` | `internal/le/doc/wiring/allowlist.go` | `wiringAllowlist` | `517e17d892` | the change adds one reviewed entry; the page says an entry of the reviewed allowlist is exempt and lists none of them |
| `docs/guide/appliance.md` | `internal/install/disk/run.go` | `runHTTP` | `dd32ddcc44` | the change names the partition with a constant whose value is the same 4; a failed growth step still logs `doctor-storage-not-grown` and finishes the install |
| `docs/guide/appliance.md` | `internal/install/disk/run.go` | `growISOPerm` | `dd32ddcc44` | the change names the partition with a constant whose value is the same 4; the installer still extends partition 4 and mounts `/perm` only to resize it |
