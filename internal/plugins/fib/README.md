# FIB Writer Plugins (`internal/plugins/fib`)

Owns the dataplane FIB writer plugins that subscribe to `(system-rib, best-change)` and `(mpls-fib, entry)` events and program forwarding state: Linux netlink (`kernel`), VPP GoVPP (`vpp`, behind `ze_vpp`), in-memory no-dataplane holder (`dummy`), and P4Runtime stub (`p4`). Does not own route selection, recursive next-hop resolution, or the system RIB (`internal/core/rib/`, `internal/component/sysrib/`).

## Primary design document (read first)

- `docs/architecture/fib/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag contracts |
| `docs/architecture/fib/fib-depth-4-srv6.md` | SRv6 ingress encapsulation programming across kernel and VPP FIB writers |
| `docs/architecture/fib/README.md`, "One stale sweep for each network instance" | When `fib-kernel` and `fib-vpp` remove the routes of a previous run |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | Route ownership tagging and stale route sweeping in `fib-vpp` |
| `docs/architecture/forked-route-install.md` | Route delivery across process boundaries and `ProgramsFIB` / `NoDataPlaneChoice` contracts |
| `docs/architecture/mpls/mpls-kernel.md` | AF_MPLS transit swap/pop programming, kernel limits, and MPLS testing traps |
| `docs/architecture/doctor-and-health-checks.md` | Kernel capability registration and FIB doctor diagnostic codes |
| `docs/architecture/api/process-protocol.md` | EventBus topics and cross-process plugin RPC contracts |
| `ai/digests/fib-programming.md` | End-to-end FIB installation and reconciliation flow |
| `ai/digests/vpp-dataplane.md` | GoVPP binary API lifecycle and VPP FIB wiring |
| `ai/rules/platform-linux.md` | Linux netlink code, `!linux` stubs, and QEMU integration test rules |

## Packages here

- `dummy` -- `fib-dummy` plugin (`NoDataPlaneChoice`): holds selected unicast routes in memory without programming a dataplane, refuses addressed MPLS label batches, and serves `show fib dummy` and doctor checks.
- `dummy/yang` -- Embedded compiled YANG configuration and command schemas (`ze-fib-dummy-conf.yang`, `ze-fib-dummy-cmd.yang`).
- `kernel` -- `fib-kernel` plugin: programs Linux IPv4/IPv6 routes, SRv6 encap, and AF_MPLS entries via netlink, monitors external kernel route changes, runs drift/recovery/retry loops, sweeps the stale routes of each network instance when `stalesweep` says so, answers which routes the kernel still holds (`HoldsForwardingState`), and serves `show fib kernel` and doctor/kernelcap checks. Runs inside the daemon only (`RunsInProcessOnly`).
- `kernel/events` -- Leaf event namespace and topic constants (`fib:external-change`) published by `fib-kernel`.
- `kernel/yang` -- Embedded compiled YANG configuration and command schemas (`ze-fib-conf.yang`, `ze-fib-kernel-cmd.yang`).
- `p4` -- `fib-p4` plugin: P4Runtime FIB writer skeleton and noop backend abstraction with `show fib p4`.
- `p4/yang` -- Embedded compiled YANG configuration and command schemas (`ze-fib-p4-conf.yang`, `ze-fib-p4-cmd.yang`).
- `stalesweep` -- No plugin: the schedule `kernel` and `vpp` share. It says when the routes a previous run left go, for each network instance, from BGP's selection events and the system RIB's answers to a replay. It holds nothing of a data plane.
- `vpp` -- `fib-vpp` plugin (`ze_vpp`-gated): programs VPP IP, MPLS, and SRv6 forwarding tables via GoVPP, sweeps the stale routes of each network instance when `stalesweep` says so, serves `show fib vpp` and doctor checks, and registers its `ReloadConformance` fixture (`register_reload_conformance.go`, `TestFibVPPConformanceTableIDPendingThenRestart`). Runs inside the daemon only (`RunsInProcessOnly`).
- `vpp/yang` -- Embedded compiled YANG configuration and command schemas (`ze-fib-vpp-conf.yang`, `ze-fib-vpp-cmd.yang`).
