# VPP (internal/component/vpp)

Owns Ze's compile-out-able (`ze_vpp`) VPP dataplane supervisor and runtime integration: YANG `vpp` configuration extraction, `startup.conf` generation, host CPU isolation and hugepage inventory checks, DPDK NIC driver binding, managed VPP process lifecycle and peer lease tracking, GoVPP binary-API and stats-segment connections, packet trace helpers, and `ze doctor` readiness checks. Does not implement VPP interface, FIB, firewall, or traffic-control backends (`internal/plugins/{iface,fib,firewall,traffic}/vpp`).

## Primary design document (read first)

- `docs/architecture/vpp-host-tuning.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and compile-tag boundary contracts |
| `docs/research/vpp-deployment-reference.md` | VPP process supervision, GoVPP sockets, DPDK binding, and startup.conf details |
| `docs/architecture/vpp-direct-start.md` | How VPP starts straight from the bytes in the ze binary: memory files, the loader, the files in `/run/ze-vpp`, the check after the start, limits and measurements |
| `docs/architecture/plugin/feature-gates.md` | Compile-out rules for the `ze_vpp` feature gate |
| `docs/architecture/doctor-and-health-checks.md` | Hugepage, CPU isolation, DPDK, and runtime-stats doctor checks |
| `docs/architecture/diagnostics/production-diagnostics.md` | VPP packet trace capture and diagnostic conventions |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | VPP FIB route ownership model used by VPP backends |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | VPP firewall verifier and startup ordering expectations |
| `docs/architecture/traffic/fw-7-traffic-vpp.md` | VPP traffic-control backend contract |
| `docs/guide/vpp.md` | Operator VPP configuration, managed startup, and troubleshooting guide |
| `ai/digests/vpp-dataplane.md` | End-to-end VPP supervision and backend wiring digest |
| `ai/rules/platform-linux.md` | Linux-only sysfs/DPDK code and QEMU integration test markers |

## Packages here

- `.` (`internal/component/vpp`) -- VPP settings and `startup.conf` emitter, host CPU/hugepage inventory, DPDK binder, where VPP comes from and the start command (`bundle.go`, `startcommand.go`, `memorystart.go`), the check of what VPP loaded (`modulecheck.go`), managed process and peer-lease supervisor, GoVPP API/stats connections, runtime telemetry, packet trace, doctor checks, and the fail-closed `vpp` `ReloadConformance` fixture (`register_reload_conformance.go`, `ConformanceEmulatorStarter`, `TestVPPConformanceHotReloadStatsInPlace`)
- `incarnation` -- `Tracker`, which tells a VPP backend whether the connected VPP is the process its remembered indexes came from
- `yang` -- Compiled `ze-vpp-conf.yang` schema registration
